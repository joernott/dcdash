// SPDX-License-Identifier: GPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
)

// ResourceBackup is the permission resource of backups:
// "<module>:<device>:backup:write" allows creating and downloading the backups of a
// device. Downloading needs write too, because backups contain secrets.
const ResourceBackup = "backup"

// fetchTimeout limits reading the configuration of one device.
const fetchTimeout = 2 * time.Minute

// Source connects the backups of a module (switches or firewalls) to its devices.
type Source struct {
	// Module is the permission module ("switch", "firewall"); the audit actions are
	// <module>.backup and <module>.backup.download.
	Module string
	// Kind names the devices in commit messages ("switch", "firewall").
	Kind string
	// Ext is the file extension (".cfg", ".xml") and ContentType the type of the download.
	Ext, ContentType string
	// Names lists the devices in configuration order.
	Names func() []string
	// Fetch reads the configuration of a device.
	Fetch func(ctx context.Context, name string) ([]byte, error)
	// WriteError writes the response for an error of Fetch.
	WriteError func(w http.ResponseWriter, r *http.Request, err error)

	Repo  *Repo
	Audit *audit.Log
	Log   zerolog.Logger
}

// DeviceResult is the outcome of the backup of one device.
type DeviceResult struct {
	Name string `json:"name"`
	// File is the name of the backup file in the repository.
	File string `json:"file"`
	Result
	// Error is set if the configuration could not be read or committed.
	Error string `json:"error,omitempty"`

	// fetchErr is the error of reading the configuration.
	fetchErr error
}

// AllResult is the response of a backup of all devices.
type AllResult struct {
	Results []DeviceResult `json:"results"`
}

// Action returns the audit action of a backup; Download the one of a download.
func (s *Source) Action() string { return s.Module + ".backup" }

func (s *Source) downloadAction() string { return s.Module + ".backup.download" }

func (s *Source) file(name string) string { return name + s.Ext }

func (s *Source) permission(name string) rbac.Permission {
	return rbac.P(s.Module, name, ResourceBackup, rbac.ActionWrite)
}

// Register adds the routes below base (for example "/api/v1/switches"; the device
// is the path value param).
func (s *Source) Register(mux *http.ServeMux, base, param string) {
	mux.HandleFunc("POST "+base+"/backup", s.handleAll)
	mux.HandleFunc("POST "+base+"/{"+param+"}/backup", func(w http.ResponseWriter, r *http.Request) { s.handleOne(w, r, param) })
	mux.HandleFunc("GET "+base+"/{"+param+"}/backup", func(w http.ResponseWriter, r *http.Request) { s.handleDownload(w, r, param) })
}

// device returns the device of the request after checking the backup permission. A
// device the user may not see is not found.
func (s *Source) device(w http.ResponseWriter, r *http.Request, param string) (string, bool) {
	subj := auth.SubjectFromContext(r.Context())
	if subj == nil {
		httpx.WriteError(w, http.StatusUnauthorized, "not_authenticated", "not logged in")
		return "", false
	}
	name := r.PathValue(param)
	if !slices.Contains(s.Names(), name) || !subj.Permissions.AllowsAny(s.Module, name, rbac.ActionRead) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", s.Kind+" not found")
		return "", false
	}
	return name, auth.Check(w, r, s.permission(name))
}

// backup reads the configurations of the devices and commits them in one commit.
func (s *Source) backup(ctx context.Context, names []string, actor string) []DeviceResult {
	files := map[string][]byte{}
	out := make([]DeviceResult, 0, len(names))
	for _, n := range names {
		fctx, cancel := context.WithTimeout(ctx, fetchTimeout)
		data, err := s.Fetch(fctx, n)
		cancel()
		// File is the name in the repository: with .asc if encrypted (task 22.2).
		res := DeviceResult{Name: n, File: s.Repo.StoredName(s.file(n))}
		if err != nil {
			res.Error, res.fetchErr = err.Error(), err
			s.Log.Warn().Err(err).Str(s.Kind, n).Msg("configuration not read for the backup")
		} else {
			files[s.file(n)] = data
		}
		out = append(out, res)
	}
	if len(files) == 0 {
		return out
	}
	subject := "Backup of " + s.Kind + " " + names[0]
	if len(names) > 1 {
		subject = fmt.Sprintf("Backup of %d %ss", len(files), s.Kind)
	}
	res, err := s.Repo.Commit(ctx, files, subject+" ("+actor+")")
	for i := range out {
		if out[i].Error != "" {
			continue
		}
		if err != nil {
			out[i].Error = err.Error()
		} else {
			out[i].Result = res
		}
	}
	return out
}

// details are the audit details of a device result.
func details(d DeviceResult, scheduled bool) (string, map[string]any) {
	m := map[string]any{"file": d.File, "commit": d.Commit, "changed": d.Changed, "pushed": d.Pushed}
	if d.PushError != "" {
		m["pushError"] = d.PushError
	}
	if scheduled {
		m["scheduled"] = true
	}
	if d.Error != "" {
		m["error"] = d.Error
		return audit.ResultFailure, m
	}
	return audit.ResultSuccess, m
}

func (s *Source) handleOne(w http.ResponseWriter, r *http.Request, param string) {
	name, ok := s.device(w, r, param)
	if !ok {
		return
	}
	actor := auth.SubjectFromContext(r.Context()).Username
	res := s.backup(r.Context(), []string{name}, actor)[0]
	result, d := details(res, false)
	s.Audit.RecordRequest(r, s.Action(), name, result, d)
	switch {
	case res.fetchErr != nil:
		// Reported as the module reports other errors of the device.
		s.WriteError(w, r, res.fetchErr)
		return
	case res.Error != "":
		httpx.WriteError(w, http.StatusInternalServerError, "backup_failed", res.Error)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (s *Source) handleAll(w http.ResponseWriter, r *http.Request) {
	subj := auth.SubjectFromContext(r.Context())
	if subj == nil {
		httpx.WriteError(w, http.StatusUnauthorized, "not_authenticated", "not logged in")
		return
	}
	var names []string
	for _, n := range s.Names() {
		if subj.Can(s.permission(n)) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "no "+s.Kind+" may be backed up")
		return
	}
	out := AllResult{Results: s.backup(r.Context(), names, subj.Username)}
	for _, d := range out.Results {
		result, det := details(d, false)
		s.Audit.RecordRequest(r, s.Action(), d.Name, result, det)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Source) handleDownload(w http.ResponseWriter, r *http.Request, param string) {
	name, ok := s.device(w, r, param)
	if !ok {
		return
	}
	// An encrypted backup is downloaded encrypted: dcdash has no private key (task 22.2).
	file, contentType := s.file(name), s.ContentType
	if s.Repo.Encrypted() {
		file, contentType = s.Repo.StoredName(file), "application/pgp-encrypted"
	}
	data, err := s.Repo.Read(file)
	if errors.Is(err, os.ErrNotExist) {
		httpx.WriteError(w, http.StatusNotFound, "no_backup", "there is no backup of "+name+" yet")
		return
	}
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "the backup could not be read")
		s.Log.Error().Err(err).Str(s.Kind, name).Msg("backup not read")
		return
	}
	s.Audit.RecordRequest(r, s.downloadAction(), name, audit.ResultSuccess, map[string]any{"file": file})
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(file, `"`, "")+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) //nolint:gosec // G705: a download (attachment, nosniff), never rendered
}

// Job returns the scheduled backup of all devices of the source (task 19.6),
// audited with the actor dcdash.
func (s *Source) Job() Job {
	return func(ctx context.Context) {
		names := s.Names()
		if len(names) == 0 {
			return
		}
		results := s.backup(ctx, names, "scheduled")
		failed := 0
		for _, d := range results {
			result, det := details(d, true)
			if d.Error != "" {
				failed++
			}
			e := audit.Entry{Actor: "dcdash", ActorSource: "system", Action: s.Action(), Target: d.Name, Result: result, Details: det}
			if err := s.Audit.Record(context.WithoutCancel(ctx), e); err != nil {
				s.Log.Error().Err(err).Msg("audit backup")
			}
		}
		s.Log.Info().Int("devices", len(results)).Int("failed", failed).Str("kind", s.Kind).Msg("scheduled backup done")
	}
}
