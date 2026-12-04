// SPDX-License-Identifier: GPL-3.0-or-later

package switches_test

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
	"github.com/joernott/dcdash/internal/switches"
)

func TestBackups(t *testing.T) {
	e := newAPIEnv(t)
	var res backup.DeviceResult
	if st, _ := e.do(t, "viewer", http.MethodPost, "/api/v1/switches/sw1/backup", nil, nil); st != http.StatusForbidden {
		t.Errorf("viewer: %d", st)
	}
	if st, _ := e.do(t, "backup", http.MethodPost, "/api/v1/switches/nope/backup", nil, nil); st != http.StatusNotFound {
		t.Errorf("unknown switch: %d", st)
	}
	if st, c := e.do(t, "backup", http.MethodGet, "/api/v1/switches/sw1/backup", nil, nil); st != http.StatusNotFound || c != "no_backup" {
		t.Errorf("download before a backup: %d %s", st, c)
	}
	if st, msg := e.do(t, "backup", http.MethodPost, "/api/v1/switches/sw1/backup", nil, &res); st != http.StatusOK || !res.Changed || res.File != "sw1.cfg" || res.Commit == "" {
		t.Fatalf("backup: %d %s %+v", st, msg, res)
	}
	if data, err := os.ReadFile(filepath.Join(e.backupDir, "sw1.cfg")); err != nil || !strings.Contains(string(data), "hostname sw-test") {
		t.Errorf("file: %q %v", data, err)
	}
	// Unchanged: no new commit.
	var again backup.DeviceResult
	if e.do(t, "backup", http.MethodPost, "/api/v1/switches/sw1/backup", nil, &again); again.Changed || again.Commit != res.Commit {
		t.Errorf("again: %+v", again)
	}

	// Download.
	req, _ := http.NewRequest(http.MethodGet, e.srv.URL+"/api/v1/switches/sw1/backup", nil)
	req.Header.Set("X-Test-User", "backup")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "hostname sw-test") ||
		resp.Header.Get("Content-Disposition") != `attachment; filename="sw1.cfg"` || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("download: %d %v %q", resp.StatusCode, resp.Header, body)
	}

	// All switches: sw2 can't be reached (wrong password); sw1 changed.
	e.sw1.Lock()
	e.sw1.Hostname = "sw-renamed"
	e.sw1.Unlock()
	var all backup.AllResult
	if st, _ := e.do(t, "admin", http.MethodPost, "/api/v1/switches/backup", nil, &all); st != http.StatusOK || len(all.Results) != 2 ||
		all.Results[0].Name != "sw1" || !all.Results[0].Changed || all.Results[1].Error == "" {
		t.Fatalf("all: %d %+v", st, all)
	}
	if st, c := e.do(t, "admin", http.MethodPost, "/api/v1/switches/sw2/backup", nil, nil); st != http.StatusBadGateway {
		t.Errorf("unreachable switch: %d %s", st, c)
	}
	// The user "backup" may back up sw1 only.
	if e.do(t, "backup", http.MethodPost, "/api/v1/switches/backup", nil, &all); len(all.Results) != 1 {
		t.Errorf("all of backup: %+v", all)
	}
	if st, _ := e.do(t, "viewer", http.MethodPost, "/api/v1/switches/backup", nil, nil); st != http.StatusForbidden {
		t.Errorf("all of viewer: %d", st)
	}

	l, err := e.audit.Query(context.Background(), audit.Filter{Action: switches.AuditBackup})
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
	if l, _ := e.audit.Query(context.Background(), audit.Filter{Action: switches.AuditBackup + ".download"}); len(l) != 1 || l[0].Actor != "backup" {
		t.Errorf("download audit: %+v", l)
	}

	// The scheduled backup covers all switches and is audited as dcdash.
	e.svc.BackupJob()(context.Background())
	l, _ = e.audit.Query(context.Background(), audit.Filter{Action: switches.AuditBackup, Actor: "dcdash"})
	if len(l) != 2 || l[0].Details["scheduled"] != true {
		t.Errorf("scheduled: %+v", l)
	}
}
