// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
)

// Backup API (tasks 20.4–20.8). Listing needs read on the guest, creating a backup
// operate, restoring and deleting admin, browsing and downloading files console (they
// expose the guest's data).

func (s *Service) registerBackups(mux *http.ServeMux, base string) {
	g := base + "/{cluster}/guests/{type}/{vmid}/backups"
	mux.HandleFunc("GET "+g, s.handleBackups)
	mux.HandleFunc("POST "+g, s.handleCreateBackup)
	mux.HandleFunc("DELETE "+g, s.handleDeleteBackup)
	mux.HandleFunc("POST "+g+"/restore", s.handleRestoreBackup)
	mux.HandleFunc("GET "+g+"/files", s.handleBackupFiles)
	mux.HandleFunc("GET "+g+"/download", s.handleBackupDownload)
	mux.HandleFunc("GET "+g+"/archive", s.handleBackupArchive)
}

// pbsType is the storage type of a Proxmox Backup Server; only its backups can be
// browsed.
const pbsType = "pbs"

// BackupStorage is a storage that holds backups.
type BackupStorage struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Browsable is true for a Proxmox Backup Server: its backups' files can be listed
	// and downloaded.
	Browsable bool  `json:"browsable"`
	Avail     int64 `json:"avail"`
	Total     int64 `json:"total"`
}

// Backup is a backup of a guest.
type Backup struct {
	Volume    string    `json:"volume"`
	Storage   string    `json:"storage"`
	Time      time.Time `json:"time"`
	Size      int64     `json:"size"`
	Format    string    `json:"format"`
	Notes     string    `json:"notes"`
	Protected bool      `json:"protected"`
	// Verification is the state of the last verification on a Proxmox Backup Server
	// ("ok", "failed"); empty if not verified.
	Verification string `json:"verification,omitempty"`
	Browsable    bool   `json:"browsable"`
}

// StorageError is a storage whose backups could not be listed.
type StorageError struct {
	Storage string `json:"storage"`
	Message string `json:"message"`
}

// BackupList is the response of GET .../backups.
type BackupList struct {
	Storages []BackupStorage `json:"storages"`
	Backups  []Backup        `json:"backups"`
	Errors   []StorageError  `json:"errors"`
}

func toBackup(v BackupVolume, st BackupStorage) Backup {
	b := Backup{Volume: v.VolID, Storage: st.Name, Size: v.Size, Format: v.Format, Notes: strings.TrimSpace(v.Notes),
		Protected: v.Protected != 0, Browsable: st.Browsable, Time: time.Unix(v.CTime, 0).UTC()}
	if v.Verification != nil {
		b.Verification = v.Verification.State
	}
	return b
}

// backupStorages returns the backup storages of the guest's node.
func backupStorages(ctx context.Context, c *Cluster, node string) ([]BackupStorage, error) {
	ns, err := c.BackupStorages(ctx, node)
	if err != nil {
		return nil, err
	}
	out := make([]BackupStorage, 0, len(ns))
	for _, x := range ns {
		out = append(out, BackupStorage{Name: x.Storage, Type: x.Type, Browsable: x.Type == pbsType, Avail: x.Avail, Total: x.Total})
	}
	return out, nil
}

func (s *Service) handleBackups(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionRead)
	if !ok {
		return
	}
	ctx := r.Context()
	storages, err := backupStorages(ctx, c, res.Node)
	if err != nil {
		upstreamError(w, r, err)
		return
	}
	out := BackupList{Storages: storages, Backups: []Backup{}, Errors: []StorageError{}}
	for _, st := range storages {
		vs, err := c.Backups(ctx, res.Node, st.Name, res.VMID)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			s.log.Warn().Err(err).Str("storage", st.Name).Msg("backups not listed")
			out.Errors = append(out.Errors, StorageError{Storage: st.Name, Message: err.Error()})
			continue
		}
		for _, v := range vs {
			out.Backups = append(out.Backups, toBackup(v, st))
		}
	}
	slices.SortStableFunc(out.Backups, func(a, b Backup) int { return b.Time.Compare(a.Time) })
	httpx.WriteJSON(w, http.StatusOK, out)
}

// findBackup returns a backup of the guest on one of its backup storages; otherwise it
// writes 404. Volume IDs from requests are only used after this check.
func (s *Service) findBackup(w http.ResponseWriter, r *http.Request, c *Cluster, res Resource, volid string) (Backup, bool) {
	storage := BackupStorageOf(volid)
	if storage == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "volume: not a backup")
		return Backup{}, false
	}
	storages, err := backupStorages(r.Context(), c, res.Node)
	if err != nil {
		upstreamError(w, r, err)
		return Backup{}, false
	}
	i := slices.IndexFunc(storages, func(x BackupStorage) bool { return x.Name == storage })
	if i >= 0 {
		vs, err := c.Backups(r.Context(), res.Node, storage, res.VMID)
		if err != nil {
			upstreamError(w, r, err)
			return Backup{}, false
		}
		if j := slices.IndexFunc(vs, func(v BackupVolume) bool { return v.VolID == volid }); j >= 0 {
			return toBackup(vs[j], storages[i]), true
		}
	}
	httpx.WriteError(w, http.StatusNotFound, "not_found", "no such backup of this guest")
	return Backup{}, false
}

// BackupRequest is the body of POST .../backups.
type BackupRequest struct {
	Storage string `json:"storage"`
	// Mode is snapshot (default), suspend or stop.
	Mode      string `json:"mode"`
	Notes     string `json:"notes"`
	Protected bool   `json:"protected"`
}

// maxBackupNotes limits the notes of a backup.
const maxBackupNotes = 1024

// notesTemplate escapes notes for vzdump's notes-template: one line, with "\n" and "\\"
// escaped. Variables ({{guestname}}, ...) are left to Proxmox.
func notesTemplate(notes string) string {
	r := strings.NewReplacer(`\`, `\\`, "\r\n", `\n`, "\n", `\n`)
	return r.Replace(notes)
}

// notesVariables are the variables of vzdump's notes-template.
var notesVariables = []string{"{{cluster}}", "{{guestname}}", "{{node}}", "{{vmid}}"}

// validNotes reports whether notes can be used as notes-template: valid UTF-8, no
// control characters except line breaks, and "{{" only in the known variables.
func validNotes(notes string) bool {
	if len(notes) > maxBackupNotes || !utf8.ValidString(notes) || hasControl(strings.NewReplacer("\r\n", "", "\n", "").Replace(notes)) {
		return false
	}
	rest := notes
	for _, v := range notesVariables {
		rest = strings.ReplaceAll(rest, v, "")
	}
	return !strings.Contains(rest, "{{") && !strings.Contains(rest, "}}")
}

// backupTarget is the audit target of a guest.
func backupTarget(c *Cluster, typ string, vmid int) string {
	return c.Name() + "/" + guestResource(typ, vmid)
}

func (s *Service) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionOperate)
	if !ok {
		return
	}
	var req BackupRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Mode == "" {
		req.Mode = "snapshot"
	}
	if !slices.Contains(BackupModes, req.Mode) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "mode: snapshot, suspend or stop")
		return
	}
	if !validNotes(req.Notes) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request",
			"notes: at most 1024 characters; variables {{cluster}}, {{guestname}}, {{node}}, {{vmid}}")
		return
	}
	storages, err := backupStorages(r.Context(), c, res.Node)
	if err != nil {
		upstreamError(w, r, err)
		return
	}
	i := slices.IndexFunc(storages, func(x BackupStorage) bool { return x.Name == req.Storage })
	if i < 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "storage: not a backup storage of the guest's node")
		return
	}
	target := backupTarget(c, res.Type, res.VMID)
	details := map[string]any{"node": res.Node, "name": res.Name, "storage": req.Storage, "mode": req.Mode,
		"notes": req.Notes, "protected": req.Protected}
	upid, err := c.CreateBackup(r.Context(), res.Node, res.VMID, BackupOptions{Storage: req.Storage, Mode: req.Mode,
		Notes: notesTemplate(req.Notes), Protected: req.Protected, Compress: storages[i].Type != pbsType})
	if err != nil {
		details["error"] = err.Error()
		s.audit.RecordRequest(r, "proxmox.backup.create", target, audit.ResultFailure, details)
		upstreamError(w, r, err)
		return
	}
	details["upid"] = upid
	s.audit.RecordRequest(r, "proxmox.backup.create", target, audit.ResultSuccess, details)
	httpx.WriteJSON(w, http.StatusAccepted, TaskRef{UPID: upid, Node: res.Node})
}

func (s *Service) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionAdmin)
	if !ok {
		return
	}
	b, ok := s.findBackup(w, r, c, res, r.URL.Query().Get("volume"))
	if !ok {
		return
	}
	if b.Protected {
		httpx.WriteError(w, http.StatusConflict, "backup_protected", "the backup is protected; remove the protection in Proxmox first")
		return
	}
	target := backupTarget(c, res.Type, res.VMID)
	details := map[string]any{"node": res.Node, "name": res.Name, "volume": b.Volume, "time": b.Time}
	upid, err := c.DeleteBackup(r.Context(), res.Node, b.Volume)
	if err != nil {
		details["error"] = err.Error()
		s.audit.RecordRequest(r, "proxmox.backup.delete", target, audit.ResultFailure, details)
		upstreamError(w, r, err)
		return
	}
	details["upid"] = upid
	s.audit.RecordRequest(r, "proxmox.backup.delete", target, audit.ResultSuccess, details)
	if upid == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, TaskRef{UPID: upid, Node: res.Node})
}

// RestoreRequest is the body of POST .../backups/restore.
type RestoreRequest struct {
	Volume string `json:"volume"`
	// Target is "replace" (overwrite this guest, which must be stopped) or "new".
	Target string `json:"target"`
	// VMID of the new guest; 0 picks a free ID as for creating guests.
	VMID int `json:"vmid,omitempty"`
	// Storage of the new guest's disks; required for "new".
	Storage string `json:"storage,omitempty"`
	// Name of the new guest (host name of a container); empty keeps the backup's.
	Name  string `json:"name,omitempty"`
	Start bool   `json:"start"`
}

// RestoreResult is the response of POST .../backups/restore.
type RestoreResult struct {
	UPID string `json:"upid"`
	Node string `json:"node"`
	Type string `json:"type"`
	VMID int    `json:"vmid"`
}

// restoreHold keeps the ID of a guest restored as a new one reserved until the
// restore has created it.
const restoreHold = 6 * time.Hour

func (s *Service) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionAdmin)
	if !ok {
		return
	}
	var req RestoreRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Target != "replace" && req.Target != "new" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "target: replace or new")
		return
	}
	b, ok := s.findBackup(w, r, c, res, req.Volume)
	if !ok {
		return
	}
	ctx := r.Context()
	opts := RestoreOptions{Start: req.Start}
	vmid := res.VMID
	if req.Target == "replace" {
		st, err := c.GuestStatus(ctx, res.Node, res.Type, res.VMID)
		if err != nil {
			upstreamError(w, r, err)
			return
		}
		if liveStatus(st) != "stopped" {
			httpx.WriteError(w, http.StatusConflict, "guest_running", "stop the guest before restoring over it")
			return
		}
		opts.Replace = true
	} else {
		p, on := c.Provisioning()
		if !on {
			httpx.WriteError(w, http.StatusConflict, "provisioning_disabled", "creating guests is not enabled for this cluster")
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name != "" && (len(req.Name) > 253 || !dnsNamePattern.MatchString(req.Name)) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "name: a host name (letters, digits, '-' and '.')")
			return
		}
		if !slices.Contains(p.Storages, req.Storage) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "storage: not allowed for new guests")
			return
		}
		rs, err := c.Resources(ctx)
		if err != nil {
			upstreamError(w, r, err)
			return
		}
		subj := auth.SubjectFromContext(r.Context())
		id, ok := s.allocateID(w, r, c, subj, p, rs, res.Type, req.VMID)
		if !ok {
			return
		}
		vmid = id
		opts.Storage, opts.Pool, opts.Name = req.Storage, p.Pool, req.Name
	}
	target := backupTarget(c, res.Type, vmid)
	details := map[string]any{"node": res.Node, "volume": b.Volume, "time": b.Time, "source": backupTarget(c, res.Type, res.VMID),
		"replace": opts.Replace, "storage": opts.Storage, "start": req.Start, "newName": opts.Name}
	upid, err := c.RestoreBackup(ctx, res.Node, res.Type, vmid, b.Volume, opts)
	if err != nil {
		if !opts.Replace {
			s.jobs.release(c.Name(), vmid)
		}
		details["error"] = err.Error()
		s.audit.RecordRequest(r, "proxmox.backup.restore", target, audit.ResultFailure, details)
		upstreamError(w, r, err)
		return
	}
	if !opts.Replace {
		// Proxmox creates the guest's configuration within the task; keep the ID until then.
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreHold)
			defer cancel()
			_ = c.WaitTask(ctx, upid)
			s.jobs.release(c.Name(), vmid)
		}()
	}
	details["upid"] = upid
	s.audit.RecordRequest(r, "proxmox.backup.restore", target, audit.ResultSuccess, details)
	httpx.WriteJSON(w, http.StatusAccepted, RestoreResult{UPID: upid, Node: res.Node, Type: res.Type, VMID: vmid})
}

// BackupFile is an entry of a backup's content.
type BackupFile struct {
	// Path identifies the entry in further requests (opaque).
	Path string `json:"path"`
	Name string `json:"name"`
	// Type is directory, file, symlink, virtual (an archive or partition, browsable like
	// a directory), hardlink or other.
	Type  string    `json:"type"`
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime,omitzero"`
}

// BackupFiles is the response of GET .../backups/files.
type BackupFiles struct {
	Path    string       `json:"path"`
	Entries []BackupFile `json:"entries"`
}

var fileTypes = map[string]string{"d": "directory", "f": "file", "l": "symlink", "v": "virtual", "h": "hardlink"}

func toBackupFile(e FileEntry) BackupFile {
	f := BackupFile{Path: e.Filepath, Name: e.Text, Type: fileTypes[e.Type], Size: e.Size}
	if f.Type == "" {
		f.Type = "other"
	}
	if e.MTime > 0 {
		f.MTime = time.Unix(e.MTime, 0).UTC()
	}
	return f
}

// browsableBackup checks console on the guest and that the backup can be browsed.
func (s *Service) browsableBackup(w http.ResponseWriter, r *http.Request) (*Cluster, Resource, Backup, bool) {
	c, res, ok := s.guest(w, r, rbac.ActionConsole)
	if !ok {
		return nil, Resource{}, Backup{}, false
	}
	b, ok := s.findBackup(w, r, c, res, r.URL.Query().Get("volume"))
	if !ok {
		return nil, Resource{}, Backup{}, false
	}
	if !b.Browsable {
		httpx.WriteError(w, http.StatusConflict, "not_browsable", "only backups on a Proxmox Backup Server can be browsed")
		return nil, Resource{}, Backup{}, false
	}
	return c, res, b, true
}

func (s *Service) handleBackupFiles(w http.ResponseWriter, r *http.Request) {
	c, res, b, ok := s.browsableBackup(w, r)
	if !ok {
		return
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		p = "/"
	}
	if _, ok := DecodeBackupPath(p); !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid path")
		return
	}
	es, err := c.BackupFiles(r.Context(), res.Node, b.Volume, p)
	if err != nil {
		upstreamError(w, r, err)
		return
	}
	out := BackupFiles{Path: p, Entries: make([]BackupFile, 0, len(es))}
	for _, e := range es {
		out.Entries = append(out.Entries, toBackupFile(e))
	}
	slices.SortStableFunc(out.Entries, func(a, b BackupFile) int {
		ad, bd := a.Type == "directory" || a.Type == "virtual", b.Type == "directory" || b.Type == "virtual"
		if ad != bd {
			if ad {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	httpx.WriteJSON(w, http.StatusOK, out)
}

// lookupFile returns the entry of an encoded path by listing its parent directory.
func lookupFile(ctx context.Context, c *Cluster, node, volid, encoded string) (FileEntry, string, error) {
	p, ok := DecodeBackupPath(encoded)
	if !ok || p == "/" {
		return FileEntry{}, "", errInvalidPath
	}
	es, err := c.BackupFiles(ctx, node, volid, EncodeBackupPath(path.Dir(p)))
	if err != nil {
		return FileEntry{}, "", err
	}
	for _, e := range es {
		if d, ok := DecodeBackupPath(e.Filepath); ok && d == p {
			return e, p, nil
		}
	}
	return FileEntry{}, "", ErrNotFound
}

var errInvalidPath = errors.New("invalid path in backup")

// downloadName is a file name for Content-Disposition: printable ASCII without quotes
// and separators, the rest as filename*.
func contentDisposition(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || strings.ContainsRune(`"\/;`, r) {
			return '_'
		}
		return r
	}, name)
	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + url.PathEscape(name)
}

func (s *Service) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	c, res, b, ok := s.browsableBackup(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	e, p, err := lookupFile(ctx, c, res.Node, b.Volume, r.URL.Query().Get("path"))
	switch {
	case errors.Is(err, errInvalidPath):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid path")
		return
	case err != nil:
		upstreamError(w, r, err)
		return
	case e.Type != "f":
		httpx.WriteError(w, http.StatusBadRequest, "not_a_file", "only files can be downloaded singly; download directories as an archive")
		return
	}
	target := backupTarget(c, res.Type, res.VMID)
	details := map[string]any{"node": res.Node, "volume": b.Volume, "paths": []string{p}}
	body, err := c.BackupDownload(ctx, res.Node, b.Volume, e.Filepath, false)
	if err != nil {
		details["error"] = err.Error()
		s.audit.RecordRequest(r, "proxmox.backup.download", target, audit.ResultFailure, details)
		upstreamError(w, r, err)
		return
	}
	defer func() { _ = body.Close() }()
	s.audit.RecordRequest(r, "proxmox.backup.download", target, audit.ResultSuccess, details)
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", contentDisposition(path.Base(p)))
	h.Set("Content-Length", strconv.FormatInt(e.Size, 10))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := copyExactly(w, body, e.Size); err != nil {
		s.log.Warn().Err(err).Str("volume", b.Volume).Str("path", p).Msg("backup download aborted")
		panic(http.ErrAbortHandler)
	}
}
