// SPDX-License-Identifier: GPL-3.0-or-later

package pvefake

import (
	"archive/tar"
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Snapshots, backups (vzdump, storage content, restore) and file-restore of backups on
// the Proxmox Backup Server storage "pbs" (tasks 20.3–20.8).

// Snapshot is a snapshot of a guest in the fake.
type Snapshot struct {
	Name, Description, Parent string
	Time                      int64
	RAM                       bool
}

// Backup is a backup volume in the fake.
type Backup struct {
	VolID, Storage, Notes string
	VMID                  int
	Type                  string // qemu or lxc
	Name                  string // guest name at backup time
	Time                  int64
	Protected             bool
}

// pbsStorage is the fake Proxmox Backup Server storage.
const pbsStorage = "pbs"

// AddBackup adds a backup volume, e.g. on "pbs" or "local".
func (s *Server) AddBackup(b Backup) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.VolID == "" {
		b.VolID = backupVolID(b.Storage, b.Type, b.VMID, b.Time)
	}
	s.backups = append(s.backups, b)
}

// Backups returns the backups of a guest.
func (s *Server) Backups(vmid int) []Backup {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.backups), func(b Backup) bool { return b.VMID != vmid })
}

// Snapshots returns the snapshots of a guest.
func (s *Server) Snapshots(vmid int) []Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.snapshots[vmid])
}

func backupVolID(storage, typ string, vmid int, t int64) string {
	kind := map[string]string{"qemu": "vm", "lxc": "ct"}[typ]
	ts := time.Unix(t, 0).UTC()
	if storage == pbsStorage {
		return fmt.Sprintf("%s:backup/%s/%d/%s", storage, kind, vmid, ts.Format("2006-01-02T15:04:05Z"))
	}
	ext := map[string]string{"qemu": "vma.zst", "lxc": "tar.zst"}[typ]
	return fmt.Sprintf("%s:backup/vzdump-%s-%d-%s.%s", storage, map[string]string{"qemu": "qemu", "lxc": "lxc"}[typ], vmid, ts.Format("2006_01_02-15_04_05"), ext)
}

// --- snapshots ---------------------------------------------------------------

func (s *Server) snapshotRequest(w http.ResponseWriter, r *http.Request, g *Guest, rest, p, user string) {
	prefix := map[string]string{"qemu": "qm", "lxc": "vz"}[g.Type]
	id := strconv.Itoa(g.VMID)
	switch {
	case rest == "snapshot" && r.Method == http.MethodGet:
		s.mu.Lock()
		out := []map[string]any{}
		parent := s.current[g.VMID]
		for _, x := range s.snapshots[g.VMID] {
			m := map[string]any{"name": x.Name, "description": x.Description, "snaptime": x.Time}
			if x.Parent != "" {
				m["parent"] = x.Parent
			}
			if x.RAM {
				m["vmstate"] = 1
			}
			out = append(out, m)
		}
		s.mu.Unlock()
		cur := map[string]any{"name": "current", "description": "You are here!", "running": map[bool]int{true: 1}[g.Status == "running"]}
		if parent != "" {
			cur["parent"] = parent
		}
		writeData(w, append(out, cur))
	case rest == "snapshot" && r.Method == http.MethodPost:
		f := s.record(r, p)
		s.mu.Lock()
		defer s.mu.Unlock()
		name := f.Get("snapname")
		if slices.ContainsFunc(s.snapshots[g.VMID], func(x Snapshot) bool { return x.Name == name }) {
			fail(w, http.StatusInternalServerError, "snapshot name '"+name+"' already used")
			return
		}
		exit := s.taskExit(prefix + "snapshot")
		if exit == "OK" {
			s.snapshots[g.VMID] = append(s.snapshots[g.VMID], Snapshot{Name: name, Description: f.Get("description"),
				Parent: s.current[g.VMID], Time: time.Now().Unix(), RAM: f.Get("vmstate") == "1"})
			s.current[g.VMID] = name
		}
		writeData(w, s.newTask(g.Node, prefix+"snapshot", id, user, exit))
	case strings.HasPrefix(rest, "snapshot/"):
		name, action, _ := strings.Cut(strings.TrimPrefix(rest, "snapshot/"), "/")
		f := s.record(r, p)
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.snapshots[g.VMID], func(x Snapshot) bool { return x.Name == name })
		if i < 0 {
			fail(w, http.StatusInternalServerError, "snapshot '"+name+"' does not exist")
			return
		}
		switch {
		case action == "rollback" && r.Method == http.MethodPost:
			exit := s.taskExit(prefix + "rollback")
			if exit == "OK" {
				g.Status = "stopped"
				if s.snapshots[g.VMID][i].RAM || f.Get("start") == "1" {
					g.Status = "running"
				}
				// Later snapshots stay; the current state is based on this one.
				s.current[g.VMID] = name
			}
			writeData(w, s.newTask(g.Node, prefix+"rollback", id, user, exit))
		case action == "" && r.Method == http.MethodDelete:
			exit := s.taskExit(prefix + "delsnapshot")
			if exit == "OK" {
				// Children of the deleted snapshot get its parent.
				gone := s.snapshots[g.VMID][i]
				for j := range s.snapshots[g.VMID] {
					if s.snapshots[g.VMID][j].Parent == name {
						s.snapshots[g.VMID][j].Parent = gone.Parent
					}
				}
				if s.current[g.VMID] == name {
					s.current[g.VMID] = gone.Parent
				}
				s.snapshots[g.VMID] = slices.Delete(s.snapshots[g.VMID], i, i+1)
			}
			writeData(w, s.newTask(g.Node, prefix+"delsnapshot", id, user, exit))
		default:
			fail(w, http.StatusNotImplemented, "not implemented")
		}
	default:
		fail(w, http.StatusNotImplemented, "not implemented")
	}
}

// --- backups -----------------------------------------------------------------

func (s *Server) backupContent(w http.ResponseWriter, r *http.Request, storage string) {
	vmid, _ := strconv.Atoi(r.URL.Query().Get("vmid"))
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, b := range s.backups {
		if b.Storage != storage || (vmid != 0 && b.VMID != vmid) {
			continue
		}
		m := map[string]any{"volid": b.VolID, "ctime": b.Time, "size": 2 << 30, "vmid": b.VMID, "content": "backup",
			"subtype": b.Type, "notes": b.Notes, "protected": map[bool]int{true: 1}[b.Protected]}
		if storage == pbsStorage {
			m["format"] = map[string]string{"qemu": "pbs-vm", "lxc": "pbs-ct"}[b.Type]
			m["verification"] = map[string]any{"state": "ok", "upid": "UPID:pbs:verify"}
		} else {
			m["format"] = map[string]string{"qemu": "vma.zst", "lxc": "tar.zst"}[b.Type]
		}
		out = append(out, m)
	}
	writeData(w, out)
}

func (s *Server) vzdump(w http.ResponseWriter, r *http.Request, node, p, user string) {
	f := s.record(r, p)
	vmid, _ := strconv.Atoi(f.Get("vmid"))
	s.mu.Lock()
	defer s.mu.Unlock()
	var g *Guest
	for _, x := range s.guests {
		if x.VMID == vmid {
			g = x
		}
	}
	if g == nil {
		fail(w, http.StatusInternalServerError, "unable to find VM "+f.Get("vmid"))
		return
	}
	store := f.Get("storage")
	if !slices.ContainsFunc(storages, func(st storage) bool { return st.name == store && strings.Contains(st.content, "backup") }) {
		fail(w, http.StatusBadRequest, "parameter verification failed - storage '"+store+"' does not support backups")
		return
	}
	exit := s.taskExit("vzdump")
	if exit == "OK" {
		// One backup per second at most, as in Proxmox (the time is part of the ID).
		t := time.Now().Unix()
		for slices.ContainsFunc(s.backups, func(b Backup) bool { return b.VMID == vmid && b.Time == t }) {
			t++
		}
		notes := strings.NewReplacer(`\n`, "\n", `\\`, `\`, "{{guestname}}", g.Name).Replace(f.Get("notes-template"))
		s.backups = append(s.backups, Backup{VolID: backupVolID(store, g.Type, vmid, t), Storage: store, VMID: vmid,
			Type: g.Type, Name: g.Name, Time: t, Notes: notes, Protected: f.Get("protected") == "1"})
	}
	writeData(w, s.newTask(node, "vzdump", f.Get("vmid"), user, exit))
}

func (s *Server) deleteBackup(w http.ResponseWriter, r *http.Request, node, storage, volid, p, user string) {
	s.record(r, p)
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.backups, func(b Backup) bool { return b.VolID == volid && b.Storage == storage })
	if i < 0 {
		fail(w, http.StatusInternalServerError, "volume '"+volid+"' does not exist")
		return
	}
	vmid := s.backups[i].VMID
	if s.backups[i].Protected {
		fail(w, http.StatusBadRequest, "backup is protected")
		return
	}
	s.backups = slices.Delete(s.backups, i, i+1)
	// Proxmox names the task after "<vmid>@<storage>".
	writeData(w, s.newTask(node, "imgdel", fmt.Sprintf("%d@%s", vmid, storage), user, "OK"))
}

// restore handles POST /nodes/{node}/{type} with archive (VMs) or ostemplate and restore
// (containers). It returns false if the request is no restore.
func (s *Server) restore(w http.ResponseWriter, node, typ, user string, f map[string][]string) bool {
	get := func(k string) string {
		if v := f[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	volid := get("archive")
	if typ == "lxc" {
		if get("restore") != "1" {
			return false
		}
		volid = get("ostemplate")
	}
	if volid == "" {
		return false
	}
	vmid, _ := strconv.Atoi(get("vmid"))
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.backups, func(b Backup) bool { return b.VolID == volid })
	if i < 0 {
		fail(w, http.StatusInternalServerError, "volume '"+volid+"' does not exist")
		return true
	}
	b := s.backups[i]
	ttype := map[string]string{"qemu": "qmrestore", "lxc": "vzrestore"}[typ]
	var g *Guest
	for _, x := range s.guests {
		if x.VMID == vmid {
			g = x
		}
	}
	switch {
	case g != nil && get("force") != "1":
		fail(w, http.StatusInternalServerError, "unable to restore VM "+get("vmid")+" - VM "+get("vmid")+" already exists")
		return true
	case g != nil && g.Status != "stopped":
		writeData(w, s.newTask(node, ttype, get("vmid"), user, "VM "+get("vmid")+" is running - destroy failed"))
		return true
	case vmid < 100 || s.set.Taken[vmid]:
		fail(w, http.StatusInternalServerError, "unable to restore VM "+get("vmid")+" - VM already exists")
		return true
	}
	exit := s.taskExit(ttype)
	if exit == "OK" {
		if g == nil {
			g = &Guest{Type: typ, VMID: vmid, Name: b.Name, Node: node, Config: map[string]string{}}
			s.guests = append(s.guests, g)
		}
		g.Status = "stopped"
		if get("start") == "1" {
			g.Status = "running"
		}
		if g.Config == nil {
			g.Config = map[string]string{}
		}
		g.Config["restored-from"] = volid
		if st := get("storage"); st != "" {
			g.Config["restored-storage"] = st
		}
	}
	writeData(w, s.newTask(node, ttype, get("vmid"), user, exit))
	return true
}

// --- file-restore ------------------------------------------------------------

// fakeTree is the content of every backup on "pbs": directories end with "/".
var fakeTree = map[string]string{
	"/drive-scsi0.img.fidx/":                    "",
	"/drive-scsi0.img.fidx/etc/":                "",
	"/drive-scsi0.img.fidx/etc/hostname":        "fake-guest\n",
	"/drive-scsi0.img.fidx/etc/hosts":           "127.0.0.1 localhost\n",
	"/drive-scsi0.img.fidx/etc/ssh/":            "",
	"/drive-scsi0.img.fidx/etc/ssh/sshd_config": "PermitRootLogin no\n",
	"/drive-scsi0.img.fidx/README.txt":          "This is a backup of the fake.\n",
}

// fakeTime is the modification time of the files of fakeTree.
const fakeTime = 1767225600 // 2026-01-01

func encodePath(p string) string { return base64.StdEncoding.EncodeToString([]byte(p)) }

func (s *Server) fileRestore(w http.ResponseWriter, r *http.Request, storage, op string) {
	q := r.URL.Query()
	s.mu.Lock()
	ok := slices.ContainsFunc(s.backups, func(b Backup) bool { return b.VolID == q.Get("volume") && b.Storage == storage })
	s.mu.Unlock()
	if !ok || storage != pbsStorage {
		fail(w, http.StatusInternalServerError, "volume '"+q.Get("volume")+"' does not exist")
		return
	}
	p := "/"
	if fp := q.Get("filepath"); fp != "/" {
		b, err := base64.StdEncoding.DecodeString(fp)
		if err != nil {
			fail(w, http.StatusBadRequest, "invalid filepath")
			return
		}
		p = string(b)
	}
	switch op {
	case "list":
		listTree(w, p)
	case "download":
		downloadTree(w, p, q.Get("tar") == "1")
	default:
		fail(w, http.StatusNotImplemented, "not implemented")
	}
}

func listTree(w http.ResponseWriter, dir string) {
	prefix := strings.TrimSuffix(dir, "/") + "/"
	if dir != "/" {
		if _, ok := fakeTree[prefix]; !ok {
			fail(w, http.StatusInternalServerError, "no such directory")
			return
		}
	}
	out := []map[string]any{}
	for k, content := range fakeTree {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok || rest == "" || strings.Contains(strings.TrimSuffix(rest, "/"), "/") {
			continue
		}
		name := strings.TrimSuffix(rest, "/")
		full := prefix + name
		e := map[string]any{"filepath": encodePath(full), "text": name, "leaf": 1, "mtime": fakeTime, "size": len(content), "type": "f"}
		if strings.HasSuffix(rest, "/") {
			e["leaf"], e["type"], e["size"] = 0, "d", 0
			if dir == "/" {
				e["type"] = "v"
			}
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b map[string]any) int { return strings.Compare(a["text"].(string), b["text"].(string)) })
	writeData(w, out)
}

// downloadTree sends a file, or a directory as tar.zst whose entries are relative to the
// directory's parent (like Proxmox: "etc/", "etc/hosts", ...).
func downloadTree(w http.ResponseWriter, p string, asTar bool) {
	if content, ok := fakeTree[p]; ok && !strings.HasSuffix(p, "/") {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte(content))
		return
	}
	dir := strings.TrimSuffix(p, "/") + "/"
	if _, ok := fakeTree[dir]; !ok || !asTar {
		fail(w, http.StatusBadRequest, "not a file (fake: directories only as tar)")
		return
	}
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	parent := path.Dir(strings.TrimSuffix(dir, "/")) + "/"
	keys := make([]string, 0, len(fakeTree))
	for k := range fakeTree {
		if strings.HasPrefix(k, dir) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		name := strings.TrimPrefix(k, parent)
		h := &tar.Header{Name: name, ModTime: time.Unix(fakeTime, 0), Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(fakeTree[k]))}
		if strings.HasSuffix(k, "/") {
			h.Typeflag, h.Mode, h.Size = tar.TypeDir, 0o755, 0
		}
		_ = tw.WriteHeader(h)
		_, _ = tw.Write([]byte(fakeTree[k]))
	}
	_ = tw.Close()
	_ = zw.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(buf.Bytes())
}
