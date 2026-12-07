// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/joernott/dcdash/internal/proxmox/pvefake"
)

const backups5100 = "/lab/guests/qemu/5100/backups"

// backupEnv is a test environment with two backups of VM 5100: on the Proxmox Backup
// Server "pbs" (protected) and on the directory storage "local".
func backupEnv(t *testing.T) (*provEnv, string, string) {
	t.Helper()
	e := newProvEnv(t)
	t1 := time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC).Unix()
	e.fake.AddBackup(pvefake.Backup{Storage: "pbs", Type: "qemu", VMID: 5100, Name: "old", Time: t1, Notes: "nightly"})
	e.fake.AddBackup(pvefake.Backup{Storage: "local", Type: "qemu", VMID: 5100, Name: "old", Time: t1 + 86400, Protected: true})
	// A backup of another guest on the same storage.
	e.fake.AddBackup(pvefake.Backup{Storage: "pbs", Type: "qemu", VMID: 101, Name: "web", Time: t1})
	l := e.backups(t, "viewer")
	return e, l.Backups[1].Volume, l.Backups[0].Volume
}

func (e *provEnv) backups(t *testing.T, user string) BackupList {
	t.Helper()
	var l BackupList
	if st, msg := e.do(t, user, http.MethodGet, backups5100, nil, &l); st != http.StatusOK {
		t.Fatalf("backups: %d %s", st, msg)
	}
	return l
}

// get sends a GET request and returns status, headers and body.
func (e *provEnv) get(t *testing.T, user, path string) (int, http.Header, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/api/v1/proxmox/clusters"+path, nil)
	req.Header.Set("X-Test-User", user)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, nil
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return -1, res.Header, data
	}
	return res.StatusCode, res.Header, data
}

func enc(p string) string { return url.QueryEscape(EncodeBackupPath(p)) }

func TestBackupList(t *testing.T) {
	e, pbs, local := backupEnv(t)
	l := e.backups(t, "viewer")
	if len(l.Storages) != 2 || len(l.Backups) != 2 || len(l.Errors) != 0 {
		t.Fatalf("list: %+v", l)
	}
	// Newest first.
	if l.Backups[0].Volume != local || !l.Backups[0].Protected || l.Backups[0].Browsable || l.Backups[0].Format != "vma.zst" {
		t.Errorf("local backup: %+v", l.Backups[0])
	}
	if b := l.Backups[1]; b.Volume != pbs || b.Storage != "pbs" || !b.Browsable || b.Notes != "nightly" || b.Verification != "ok" || b.Size == 0 {
		t.Errorf("pbs backup: %+v", b)
	}
	if !slices.ContainsFunc(l.Storages, func(s BackupStorage) bool { return s.Name == "pbs" && s.Browsable && s.Type == "pbs" }) {
		t.Errorf("storages: %+v", l.Storages)
	}
	if st, _ := e.do(t, "other", http.MethodGet, backups5100, nil, nil); st != http.StatusForbidden {
		t.Errorf("other cluster's user: %d", st)
	}
}

func TestCreateBackup(t *testing.T) {
	e, _, _ := backupEnv(t)
	var ref TaskRef
	req := BackupRequest{Storage: "pbs", Notes: "{{guestname}}: before\nthe update", Protected: true}
	if st, msg := e.do(t, "operator5", http.MethodPost, backups5100, req, &ref); st != http.StatusAccepted || ref.UPID == "" {
		t.Fatalf("create: %d %s", st, msg)
	}
	f := e.lastCall(t, http.MethodPost, "/vzdump")
	if f.Get("vmid") != "5100" || f.Get("storage") != "pbs" || f.Get("mode") != "snapshot" || f.Get("remove") != "0" ||
		f.Get("protected") != "1" || f.Get("compress") != "" || f.Get("notes-template") != `{{guestname}}: before\nthe update` {
		t.Errorf("vzdump form: %v", f)
	}
	if l := e.fake.Backups(5100); len(l) != 3 || l[2].Notes != "old: before\nthe update" {
		t.Errorf("fake backups: %+v", l)
	}
	// Directory storages compress.
	if st, msg := e.do(t, "operator5", http.MethodPost, backups5100, BackupRequest{Storage: "local", Mode: "stop"}, nil); st != http.StatusAccepted {
		t.Fatalf("local: %d %s", st, msg)
	}
	if f := e.lastCall(t, http.MethodPost, "/vzdump"); f.Get("compress") != "zstd" || f.Get("mode") != "stop" {
		t.Errorf("local form: %v", f)
	}
	if l := e.entries(t, "proxmox.backup.create"); len(l) != 2 || l[0].Target != "lab/qemu/5100" || l[0].Result != "success" {
		t.Errorf("audit: %+v", l)
	}

	for name, tc := range map[string]struct {
		user string
		req  BackupRequest
		want int
	}{
		"read only":         {"viewer", BackupRequest{Storage: "pbs"}, http.StatusForbidden},
		"unknown storage":   {"operator5", BackupRequest{Storage: "ceph"}, http.StatusBadRequest},
		"invalid mode":      {"operator5", BackupRequest{Storage: "pbs", Mode: "fast"}, http.StatusBadRequest},
		"unknown variable":  {"operator5", BackupRequest{Storage: "pbs", Notes: "{{secret}}"}, http.StatusBadRequest},
		"braces":            {"operator5", BackupRequest{Storage: "pbs", Notes: "a }} b"}, http.StatusBadRequest},
		"control character": {"operator5", BackupRequest{Storage: "pbs", Notes: "a\tb"}, http.StatusBadRequest},
		"too long":          {"operator5", BackupRequest{Storage: "pbs", Notes: strings.Repeat("x", 1025)}, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			if st, msg := e.do(t, tc.user, http.MethodPost, backups5100, tc.req, nil); st != tc.want {
				t.Errorf("status %d (%s), want %d", st, msg, tc.want)
			}
		})
	}
}

func TestDeleteBackup(t *testing.T) {
	e, pbs, local := backupEnv(t)
	q := "?volume=" + url.QueryEscape(pbs)
	if st, _ := e.do(t, "console5", http.MethodDelete, backups5100+q, nil, nil); st != http.StatusForbidden {
		t.Errorf("console: %d", st)
	}
	if st, code := e.do(t, "remover", http.MethodDelete, backups5100+"?volume="+url.QueryEscape(local), nil, nil); st != http.StatusConflict || !strings.HasPrefix(code, "backup_protected") {
		t.Errorf("protected: %d %s", st, code)
	}
	// A backup of another guest can't be reached through this one.
	other := e.fake.Backups(101)[0].VolID
	if st, _ := e.do(t, "remover", http.MethodDelete, backups5100+"?volume="+url.QueryEscape(other), nil, nil); st != http.StatusNotFound {
		t.Errorf("other guest's backup: %d", st)
	}
	if st, _ := e.do(t, "remover", http.MethodDelete, backups5100+"?volume="+url.QueryEscape("pbs:images/x"), nil, nil); st != http.StatusBadRequest {
		t.Errorf("no backup volume: %d", st)
	}
	var ref TaskRef
	if st, msg := e.do(t, "remover", http.MethodDelete, backups5100+q, nil, &ref); st != http.StatusAccepted || ref.UPID == "" {
		t.Fatalf("delete: %d %s", st, msg)
	}
	if l := e.fake.Backups(5100); len(l) != 1 || l[0].VolID != local {
		t.Errorf("after delete: %+v", l)
	}
	// The task of the deletion ("<vmid>@<storage>") is readable with read on the guest.
	if st, msg := e.do(t, "operator5", http.MethodGet, "/lab/tasks/"+url.PathEscape(ref.UPID), nil, nil); st != http.StatusOK {
		t.Errorf("task: %d %s", st, msg)
	}
	if l := e.entries(t, "proxmox.backup.delete"); len(l) != 1 || l[0].Details["volume"] != pbs {
		t.Errorf("audit: %+v", l)
	}
}

func TestRestoreBackup(t *testing.T) {
	e, pbs, _ := backupEnv(t)
	path := backups5100 + "/restore"
	// Over the guest: it must be stopped (5100 is), and admin on it is needed.
	if st, _ := e.do(t, "configurer", http.MethodPost, path, RestoreRequest{Volume: pbs, Target: "replace"}, nil); st != http.StatusForbidden {
		t.Errorf("write only: %d", st)
	}
	var res RestoreResult
	if st, msg := e.do(t, "remover", http.MethodPost, path, RestoreRequest{Volume: pbs, Target: "replace"}, &res); st != http.StatusAccepted || res.VMID != 5100 || res.Type != "qemu" {
		t.Fatalf("replace: %d %s %+v", st, msg, res)
	}
	f := e.lastCall(t, http.MethodPost, "/pve1/qemu")
	if f.Get("archive") != pbs || f.Get("force") != "1" || f.Get("vmid") != "5100" || f.Get("unique") != "" {
		t.Errorf("replace form: %v", f)
	}
	if g, _ := e.fake.Guest("qemu", 5100); g.Config["restored-from"] != pbs {
		t.Errorf("guest after restore: %+v", g)
	}

	// A running guest is not replaced.
	e.fake.AddBackup(pvefake.Backup{Storage: "pbs", Type: "qemu", VMID: 101, Name: "web", Time: 1767225600})
	web := e.fake.Backups(101)
	if st, code := e.do(t, "admin", http.MethodPost, "/lab/guests/qemu/101/backups/restore", RestoreRequest{Volume: web[len(web)-1].VolID, Target: "replace"}, nil); st != http.StatusConflict || !strings.HasPrefix(code, "guest_running") {
		t.Errorf("running: %d %s", st, code)
	}

	// As a new guest: provisioning rules for ID, storage and pool.
	req := RestoreRequest{Volume: pbs, Target: "new", Storage: "local-lvm", Name: "old-copy", Start: true}
	if st, msg := e.do(t, "remover", http.MethodPost, path, req, &res); st != http.StatusAccepted || res.VMID < 5000 || res.VMID > 5999 || res.VMID == 5100 {
		t.Fatalf("new: %d %s %+v", st, msg, res)
	}
	f = e.lastCall(t, http.MethodPost, "/pve1/qemu")
	if f.Get("storage") != "local-lvm" || f.Get("pool") != "dev" || f.Get("unique") != "1" || f.Get("force") != "" || f.Get("name") != "old-copy" || f.Get("start") != "1" {
		t.Errorf("new form: %v", f)
	}
	if g, ok := e.fake.Guest("qemu", res.VMID); !ok || g.Status != "running" {
		t.Errorf("new guest: %+v", g)
	}
	if l := e.entries(t, "proxmox.backup.restore"); len(l) != 2 || l[0].Details["source"] != "lab/qemu/5100" {
		t.Errorf("audit: %+v", l)
	}

	for name, tc := range map[string]struct {
		user string
		req  RestoreRequest
		want int
	}{
		"unknown target":  {"remover", RestoreRequest{Volume: pbs, Target: "copy"}, http.StatusBadRequest},
		"storage":         {"remover", RestoreRequest{Volume: pbs, Target: "new", Storage: "local"}, http.StatusBadRequest},
		"ID out of range": {"remover", RestoreRequest{Volume: pbs, Target: "new", Storage: "ceph", VMID: 7000}, http.StatusBadRequest},
		"ID taken":        {"remover", RestoreRequest{Volume: pbs, Target: "new", Storage: "ceph", VMID: 5100}, http.StatusConflict},
		"invalid name":    {"remover", RestoreRequest{Volume: pbs, Target: "new", Storage: "ceph", Name: "a b"}, http.StatusBadRequest},
		"unknown volume":  {"remover", RestoreRequest{Volume: "pbs:backup/vm/5100/2020-01-01T00:00:00Z", Target: "replace"}, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			if st, msg := e.do(t, tc.user, http.MethodPost, path, tc.req, nil); st != tc.want {
				t.Errorf("status %d (%s), want %d", st, msg, tc.want)
			}
		})
	}
	// Without provisioning, only replacing works.
	if st, code := e.do(t, "other", http.MethodPost, "/off/guests/qemu/5100/backups/restore", RestoreRequest{Volume: pbs, Target: "new", Storage: "ceph"}, nil); st != http.StatusConflict || !strings.HasPrefix(code, "provisioning_disabled") {
		t.Errorf("without provisioning: %d %s", st, code)
	}
}

func TestBackupFiles(t *testing.T) {
	e, pbs, local := backupEnv(t)
	q := "?volume=" + url.QueryEscape(pbs)
	var root BackupFiles
	if st, msg := e.do(t, "console5", http.MethodGet, backups5100+"/files"+q, nil, &root); st != http.StatusOK {
		t.Fatalf("root: %d %s", st, msg)
	}
	if len(root.Entries) != 1 || root.Entries[0].Name != "drive-scsi0.img.fidx" || root.Entries[0].Type != "virtual" {
		t.Fatalf("root: %+v", root)
	}
	var dir BackupFiles
	if st, msg := e.do(t, "console5", http.MethodGet, backups5100+"/files"+q+"&path="+url.QueryEscape(root.Entries[0].Path), nil, &dir); st != http.StatusOK {
		t.Fatalf("dir: %d %s", st, msg)
	}
	// Directories first, then files by name.
	names := []string{}
	for _, x := range dir.Entries {
		names = append(names, x.Name+":"+x.Type)
	}
	if strings.Join(names, " ") != "etc:directory README.txt:file" || dir.Entries[1].Size == 0 || dir.Entries[1].MTime.IsZero() {
		t.Errorf("dir: %+v", dir.Entries)
	}

	for name, tc := range map[string]struct {
		user, path string
		want       int
	}{
		"operate only":   {"operator5", backups5100 + "/files" + q, http.StatusForbidden},
		"not browsable":  {"console5", backups5100 + "/files?volume=" + url.QueryEscape(local), http.StatusConflict},
		"invalid path":   {"console5", backups5100 + "/files" + q + "&path=%25%25", http.StatusBadRequest},
		"dot dot":        {"console5", backups5100 + "/files" + q + "&path=" + enc("/drive-scsi0.img.fidx/../x"), http.StatusBadRequest},
		"other guest":    {"admin", "/lab/guests/qemu/5100/backups/files?volume=" + url.QueryEscape(e.fake.Backups(101)[0].VolID), http.StatusNotFound},
		"missing volume": {"console5", backups5100 + "/files", http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			if st, msg := e.do(t, tc.user, http.MethodGet, tc.path, nil, nil); st != tc.want {
				t.Errorf("status %d (%s), want %d", st, msg, tc.want)
			}
		})
	}
}

func TestBackupDownload(t *testing.T) {
	e, pbs, _ := backupEnv(t)
	q := "?volume=" + url.QueryEscape(pbs)
	st, h, body := e.get(t, "console5", backups5100+"/download"+q+"&path="+enc("/drive-scsi0.img.fidx/etc/hosts"))
	if st != http.StatusOK || string(body) != "127.0.0.1 localhost\n" || h.Get("Content-Length") != "20" ||
		h.Get("Content-Disposition") != `attachment; filename="hosts"; filename*=UTF-8''hosts` || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download: %d %v %q", st, h, body)
	}
	if l := e.entries(t, "proxmox.backup.download"); len(l) != 1 || l[0].Target != "lab/qemu/5100" {
		t.Errorf("audit: %+v", l)
	}
	if st, _, _ := e.get(t, "console5", backups5100+"/download"+q+"&path="+enc("/drive-scsi0.img.fidx/etc")); st != http.StatusBadRequest {
		t.Errorf("directory: %d", st)
	}
	if st, _, _ := e.get(t, "console5", backups5100+"/download"+q+"&path="+enc("/drive-scsi0.img.fidx/nope")); st != http.StatusNotFound {
		t.Errorf("missing file: %d", st)
	}
	if st, _, _ := e.get(t, "operator5", backups5100+"/download"+q+"&path="+enc("/drive-scsi0.img.fidx/etc/hosts")); st != http.StatusForbidden {
		t.Errorf("operate only: %d", st)
	}
}

// archiveNames returns the entry names (with "/" for directories) and the content of
// the regular files of an archive.
func archiveNames(t *testing.T, format string, data []byte) ([]string, map[string]string) {
	t.Helper()
	names, files := []string{}, map[string]string{}
	if format == "zip" {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			names = append(names, f.Name)
			if !strings.HasSuffix(f.Name, "/") {
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				_ = rc.Close()
				files[f.Name] = string(b)
			}
		}
		return names, files
	}
	var r io.Reader = bytes.NewReader(data)
	var err error
	switch format {
	case "tar.gz":
		r, err = gzip.NewReader(r)
	case "tar.xz":
		r, err = xz.NewReader(r)
	}
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		n := h.Name
		if h.Typeflag == tar.TypeDir {
			n = strings.TrimSuffix(n, "/") + "/"
		} else {
			b, _ := io.ReadAll(tr)
			files[n] = string(b)
		}
		names = append(names, n)
	}
	return names, files
}

func TestBackupArchive(t *testing.T) {
	e, pbs, _ := backupEnv(t)
	q := "?volume=" + url.QueryEscape(pbs) + "&path=" + enc("/drive-scsi0.img.fidx/etc") + "&path=" + enc("/drive-scsi0.img.fidx/README.txt") +
		// Inside the selected directory: already part of it.
		"&path=" + enc("/drive-scsi0.img.fidx/etc/hosts")
	want := "README.txt etc/ etc/hostname etc/hosts etc/ssh/ etc/ssh/sshd_config"
	for _, format := range ArchiveFormats {
		t.Run(format, func(t *testing.T) {
			st, h, body := e.get(t, "console5", backups5100+"/archive"+q+"&format="+format)
			if st != http.StatusOK {
				t.Fatalf("archive: %d %s", st, body)
			}
			if !strings.HasSuffix(h.Get("Content-Disposition"), `qemu-5100-2026-11-30T02-00-00Z.`+format) {
				t.Errorf("name: %s", h.Get("Content-Disposition"))
			}
			names, files := archiveNames(t, format, body)
			slices.Sort(names)
			if strings.Join(names, " ") != want || files["etc/ssh/sshd_config"] != "PermitRootLogin no\n" || files["README.txt"] == "" {
				t.Errorf("entries: %v %v", names, files)
			}
		})
	}
	if l := e.entries(t, "proxmox.backup.download"); len(l) != len(ArchiveFormats) || l[0].Details["format"] == nil {
		t.Errorf("audit: %+v", l)
	}
	for name, tc := range map[string]struct {
		query string
		want  int
	}{
		"format":   {"&format=rar&path=" + enc("/drive-scsi0.img.fidx/etc"), http.StatusBadRequest},
		"no paths": {"&format=zip", http.StatusBadRequest},
		"virtual":  {"&format=zip&path=" + enc("/drive-scsi0.img.fidx"), http.StatusOK},
		"missing":  {"&format=zip&path=" + enc("/drive-scsi0.img.fidx/nope"), http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			if st, _, body := e.get(t, "console5", backups5100+"/archive?volume="+url.QueryEscape(pbs)+tc.query); st != tc.want {
				t.Errorf("status %d (%s), want %d", st, body, tc.want)
			}
		})
	}
	if st, _, _ := e.get(t, "operator5", backups5100+"/archive"+q+"&format=zip"); st != http.StatusForbidden {
		t.Errorf("operate only: %d", st)
	}
}

func TestBackupHelpers(t *testing.T) {
	for in, want := range map[string]string{
		"":                        "/",
		"/":                       "/",
		EncodeBackupPath("/a/b"):  "/a/b",
		EncodeBackupPath("a/b"):   "/a/b", // Proxmox encodes entries below the root without "/"
		EncodeBackupPath("a//b/"): "/a/b",
	} {
		if got, ok := DecodeBackupPath(in); !ok || got != want {
			t.Errorf("DecodeBackupPath(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"%%", EncodeBackupPath("/a/../b"), EncodeBackupPath("a\x00b")} {
		if _, ok := DecodeBackupPath(bad); ok {
			t.Errorf("DecodeBackupPath(%q) accepted", bad)
		}
	}
	for in, want := range map[string]string{"./etc/hosts": "etc/hosts", "/abs": "abs", "a/./b": "a/b"} {
		if got, ok := safeName(in); !ok || got != want {
			t.Errorf("safeName(%q) = %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"../x", "a/../../x", "", "."} {
		if _, ok := safeName(bad); ok {
			t.Errorf("safeName(%q) accepted", bad)
		}
	}
	if d := commonDir([]string{"/a/b/c", "/a/b/d/e", "/a/b"}); d != "/a" {
		t.Errorf("commonDir: %s", d)
	}
	if d := commonDir([]string{"/x/y"}); d != "/x" {
		t.Errorf("commonDir single: %s", d)
	}
	for in, want := range map[string]string{
		"pbs:backup/vm/101/2026-01-01T00:00:00Z": "pbs", "local:backup/vzdump-qemu-101.vma.zst": "local",
		"pbs:images/x": "", "pbs:backup/../x": "", "backup/x": "",
	} {
		if got := BackupStorageOf(in); got != want {
			t.Errorf("BackupStorageOf(%q) = %q", in, got)
		}
	}
	if u, _ := ParseUPID("UPID:pve1:00000001:00000002:6B167D4F:imgdel:1001@pbs:root@pam:"); u.VMID() != 1001 {
		t.Errorf("imgdel VMID: %d", u.VMID())
	}
	if !validNotes("{{guestname}} on {{node}} ({{vmid}}, {{cluster}})\nline") || validNotes("{{x}}") || validNotes("}}") {
		t.Error("validNotes")
	}
	if got := notesTemplate("a\\b\r\nc\n{{vmid}}"); got != `a\\b\nc\n{{vmid}}` {
		t.Errorf("notesTemplate: %q", got)
	}
}
