// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/apitoken"
	"github.com/joernott/dcdash/internal/audit"
)

func TestTokenCommands(t *testing.T) {
	dir := t.TempDir()
	cfg := writeConfig(t, dir, keyA)
	f, err := os.OpenFile(cfg, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("roles:\n  - name: ops\n    permissions: [\"workflow:*:instance:operate\"]\n")
	_ = f.Close()

	out, _, err := run(t, "--config", cfg, "token", "create", "ci", "--role", "ops", "--workflow", "a", "--workflow", "b", "--days", "7")
	secret := regexp.MustCompile(`dcd_[0-9a-f]{16}_\S+`).FindString(out)
	if err != nil || secret == "" {
		t.Fatalf("create: %v %s", err, out)
	}
	for _, args := range [][]string{
		{"create", "x", "--role", "root", "--workflow", "a"},
		{"create", "x", "--role", "gone", "--workflow", "a"},
		{"create", "x", "--role", "ops"},
		{"create", "ci", "--role", "ops", "--workflow", "a"},
		{"create", "x", "--role", "ops", "--workflow", "a", "--days", "400"},
		{"revoke", "gone"},
	} {
		if _, _, err := run(t, append([]string{"--config", cfg, "token"}, args...)...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	out, _, err = run(t, "--config", cfg, "token", "list")
	if err != nil || !strings.Contains(out, "ci") || !strings.Contains(out, "a,b") || !strings.Contains(out, "valid") {
		t.Errorf("list: %v %s", err, out)
	}
	if _, _, err := run(t, "--config", cfg, "token", "revoke", "ci"); err != nil {
		t.Fatal(err)
	}
	if out, _, _ = run(t, "--config", cfg, "token", "list"); !strings.Contains(out, "revoked") {
		t.Errorf("after revoke: %s", out)
	}

	s, err := openState(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, err := apitoken.NewStore(s.st.DB()).Verify(context.Background(), secret); err == nil {
		t.Error("the revoked token verifies")
	}
	for _, act := range []string{apitoken.AuditCreate, apitoken.AuditRevoke} {
		if e, _ := s.audit.Query(context.Background(), audit.Filter{Action: act}); len(e) != 1 || e[0].Target != "ci" {
			t.Errorf("%s audit: %+v", act, e)
		}
	}
}
