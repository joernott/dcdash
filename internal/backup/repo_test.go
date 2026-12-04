// SPDX-License-Identifier: GPL-3.0-or-later

package backup_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/backup"
	"github.com/joernott/dcdash/internal/config"
)

func TestCommitAndPush(t *testing.T) {
	ctx := context.Background()
	remote := filepath.Join(t.TempDir(), "remote.git")
	if _, err := git.PlainInit(remote, true); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "switches")
	r, err := backup.Open(dir, config.BackupRepo{Remote: remote, Branch: "main"}, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("directory: %v %v", fi, err)
	}

	res, err := r.Commit(ctx, map[string][]byte{"sw1.cfg": []byte("hostname sw1\n")}, "Backup sw1 (alice)")
	if err != nil || !res.Changed || !res.Pushed || res.Commit == "" || res.PushError != "" {
		t.Fatalf("first: %+v %v", res, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "sw1.cfg")); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode())
	}
	// Unchanged: no new commit.
	again, err := r.Commit(ctx, map[string][]byte{"sw1.cfg": []byte("hostname sw1\n")}, "Backup sw1")
	if err != nil || again.Changed || again.Commit != res.Commit {
		t.Errorf("unchanged: %+v %v", again, err)
	}
	// Changed and a second file.
	two, err := r.Commit(ctx, map[string][]byte{"sw1.cfg": []byte("hostname sw1-new\n"), "sw2.cfg": []byte("x")}, "Backup all switches")
	if err != nil || !two.Changed || two.Commit == res.Commit || !two.Pushed {
		t.Fatalf("second: %+v %v", two, err)
	}
	bare, _ := git.PlainOpen(remote)
	ref, err := bare.Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil || ref.Hash().String() != two.Commit {
		t.Errorf("remote main: %v %v", ref, err)
	}
	c, _ := bare.CommitObject(ref.Hash())
	if c.Message != "Backup all switches" || c.Author.Name != "dcdash" {
		t.Errorf("commit: %+v", c)
	}
	if data, err := r.Read("sw1.cfg"); err != nil || string(data) != "hostname sw1-new\n" {
		t.Errorf("read: %q %v", data, err)
	}
	if _, err := r.Read("../x"); err == nil {
		t.Error("read outside the repository")
	}
	if _, err := r.Commit(ctx, map[string][]byte{"../evil": nil}, "x"); err == nil {
		t.Error("invalid file name accepted")
	}

	// Reopening keeps the history; a new clone of the remote gets it.
	if _, err := backup.Open(dir, config.BackupRepo{Remote: remote, Branch: "main"}, zerolog.Nop()); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	if _, err := backup.Open(clone, config.BackupRepo{Remote: remote, Branch: "main"}, zerolog.Nop()); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(clone, "sw2.cfg")); err != nil || string(data) != "x" {
		t.Errorf("clone: %q %v", data, err)
	}
}

func TestPushFailureKeepsCommit(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "firewalls")
	missing := filepath.Join(t.TempDir(), "missing.git")
	r, err := backup.Open(dir, config.BackupRepo{Remote: missing, Branch: "main"}, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Commit(ctx, map[string][]byte{"fw1.xml": []byte("<opnsense/>")}, "Backup fw1")
	if err != nil || !res.Changed || res.Pushed || res.PushError == "" {
		t.Errorf("%+v %v", res, err)
	}
	// Without remote: committed, not pushed, no error.
	local, err := backup.Open(filepath.Join(t.TempDir(), "local"), config.BackupRepo{}, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	if res, err := local.Commit(ctx, map[string][]byte{"a": []byte("1")}, "x"); err != nil || !res.Changed || res.Pushed || res.PushError != "" {
		t.Errorf("local: %+v %v", res, err)
	}
	if local.HasRemote() || !r.HasRemote() {
		t.Error("HasRemote")
	}
}

func TestInvalidSSHConfig(t *testing.T) {
	cfg := config.BackupRepo{Remote: "git@example.org:backups.git", SSHKey: config.NewSecret("not a key"), KnownHosts: "/nonexistent"}
	if _, err := backup.Open(t.TempDir(), cfg, zerolog.Nop()); err == nil {
		t.Error("invalid key accepted")
	}
}

func TestNextRun(t *testing.T) {
	loc := time.FixedZone("test", 3600)
	now := time.Date(2026, 12, 4, 1, 30, 0, 0, loc)
	if got := backup.NextRun(now, 2, 0); !got.Equal(time.Date(2026, 12, 4, 2, 0, 0, 0, loc)) {
		t.Errorf("same day: %v", got)
	}
	if got := backup.NextRun(now, 1, 30); !got.Equal(time.Date(2026, 12, 5, 1, 30, 0, 0, loc)) {
		t.Errorf("next day: %v", got)
	}
}
