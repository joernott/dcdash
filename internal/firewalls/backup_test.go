// SPDX-License-Identifier: GPL-3.0-or-later

package firewalls_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/backup"
	"github.com/joernott/dcdash/internal/firewalls"
)

func TestBackups(t *testing.T) {
	e := newAPIEnv(t)
	var res backup.DeviceResult
	if st, _ := e.do(t, "viewer", http.MethodPost, "/api/v1/firewalls/fw1/backup", nil, nil); st != http.StatusForbidden {
		t.Errorf("viewer: %d", st)
	}
	if st, _ := e.do(t, "backup", http.MethodPost, "/api/v1/firewalls/nope/backup", nil, nil); st != http.StatusNotFound {
		t.Errorf("unknown firewall: %d", st)
	}
	if st, c := e.do(t, "backup", http.MethodGet, "/api/v1/firewalls/fw1/backup", nil, nil); st != http.StatusNotFound || c != "no_backup" {
		t.Errorf("download before a backup: %d %s", st, c)
	}
	if st, msg := e.do(t, "backup", http.MethodPost, "/api/v1/firewalls/fw1/backup", nil, &res); st != http.StatusOK || !res.Changed || res.File != "fw1.xml" || res.Commit == "" {
		t.Fatalf("backup: %d %s %+v", st, msg, res)
	}
	if data, err := os.ReadFile(filepath.Join(e.backupDir, "fw1.xml")); err != nil || !strings.Contains(string(data), "<opnsense>") {
		t.Errorf("file: %q %v", data, err)
	}
	// Unchanged: no new commit.
	var again backup.DeviceResult
	if e.do(t, "backup", http.MethodPost, "/api/v1/firewalls/fw1/backup", nil, &again); again.Changed || again.Commit != res.Commit {
		t.Errorf("again: %+v", again)
	}

	// Download.
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/api/v1/firewalls/fw1/backup", nil)
	req.Header.Set("X-Test-User", "backup")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<opnsense>") ||
		resp.Header.Get("Content-Disposition") != `attachment; filename="fw1.xml"` || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("download: %d %v %q", resp.StatusCode, resp.Header, body)
	}

	// All firewalls: fw2 can't be reached (wrong secret); fw1 changed.
	e.fw1.Lock()
	e.fw1.Product = "OPNsense-renamed"
	e.fw1.Unlock()
	var all backup.AllResult
	if st, _ := e.do(t, "admin", http.MethodPost, "/api/v1/firewalls/backup", nil, &all); st != http.StatusOK || len(all.Results) != 2 ||
		all.Results[0].Name != "fw1" || !all.Results[0].Changed || all.Results[1].Error == "" {
		t.Fatalf("all: %d %+v", st, all)
	}
	if st, c := e.do(t, "admin", http.MethodPost, "/api/v1/firewalls/fw2/backup", nil, nil); st != http.StatusBadGateway {
		t.Errorf("unreachable firewall: %d %s", st, c)
	}
	// The user "backup" may back up fw1 only.
	if e.do(t, "backup", http.MethodPost, "/api/v1/firewalls/backup", nil, &all); len(all.Results) != 1 {
		t.Errorf("all of backup: %+v", all)
	}
	if st, _ := e.do(t, "viewer", http.MethodPost, "/api/v1/firewalls/backup", nil, nil); st != http.StatusForbidden {
		t.Errorf("all of viewer: %d", st)
	}

	l, err := e.audit.Query(context.Background(), audit.Filter{Action: firewalls.AuditBackup})
	if err != nil || len(l) != 6 {
		t.Fatalf("audit: %d %v", len(l), err)
	}
	failed := 0
	for _, x := range l {
		if x.Result == audit.ResultFailure {
			failed++
		}
	}
	if failed != 2 {
		t.Errorf("failed backups audited: %d", failed)
	}
	if l, _ := e.audit.Query(context.Background(), audit.Filter{Action: firewalls.AuditBackup + ".download"}); len(l) != 1 || l[0].Actor != "backup" {
		t.Errorf("download audit: %+v", l)
	}

	// The scheduled backup covers all firewalls and is audited as dcdash.
	e.svc.BackupJob()(context.Background())
	l, _ = e.audit.Query(context.Background(), audit.Filter{Action: firewalls.AuditBackup, Actor: "dcdash"})
	if len(l) != 2 || l[0].Details["scheduled"] != true {
		t.Errorf("scheduled: %+v", l)
	}
}
