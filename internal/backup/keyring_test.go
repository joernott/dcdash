// SPDX-License-Identifier: GPL-3.0-or-later

package backup_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	git "github.com/go-git/go-git/v5"
	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/backup"
	"github.com/joernott/dcdash/internal/config"
)

// newKey creates a key pair (Ed25519/X25519, fast). lifetime > 0 makes the key
// expire that long after created.
func newKey(t *testing.T, name string, created time.Time, lifetime time.Duration) *openpgp.Entity {
	t.Helper()
	cfg := &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Time: func() time.Time { return created }}
	if lifetime > 0 {
		cfg.KeyLifetimeSecs = uint32(lifetime.Seconds())
	}
	e, err := openpgp.NewEntity(name, "", name+"@example.org", cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// public returns the public key, armored or binary.
func public(t *testing.T, armored bool, keys ...*openpgp.Entity) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w io.Writer = &buf
	var aw io.WriteCloser
	if armored {
		var err error
		if aw, err = armor.Encode(&buf, openpgp.PublicKeyType, nil); err != nil {
			t.Fatal(err)
		}
		w = aw
	}
	for _, e := range keys {
		if err := e.Serialize(w); err != nil {
			t.Fatal(err)
		}
	}
	if aw != nil {
		_ = aw.Close()
	}
	return buf.Bytes()
}

func parse(t *testing.T, data []byte) openpgp.EntityList {
	t.Helper()
	list, err := backup.ParseKeys(data)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestParseKeys(t *testing.T) {
	alice := newKey(t, "alice", time.Now(), 0)
	bob := newKey(t, "bob", time.Now(), 0)
	if l := parse(t, public(t, true, alice, bob)); len(l) != 2 || backup.Fingerprint(l[1]) != backup.Fingerprint(bob) {
		t.Errorf("armored: %d keys", len(l))
	}
	// Two armored blocks in one file, with text around them.
	two := append(append([]byte("Alice:\n"), public(t, true, alice)...), append([]byte("\nBob:\n"), public(t, true, bob)...)...)
	if l := parse(t, two); len(l) != 2 {
		t.Errorf("two blocks: %d keys", len(l))
	}
	if l := parse(t, public(t, false, alice)); len(l) != 1 || l[0].PrivateKey != nil {
		t.Errorf("binary: %+v", l)
	}
	var priv bytes.Buffer
	w, _ := armor.Encode(&priv, openpgp.PrivateKeyType, nil)
	if err := alice.SerializePrivate(w, nil); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	for name, data := range map[string][]byte{"private": priv.Bytes(), "garbage": []byte("hello"), "empty": nil} {
		if _, err := backup.ParseKeys(data); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestKeyring(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backups", "keyring.asc")
	k, err := backup.OpenKeyring(path)
	if err != nil || len(k.List()) != 0 {
		t.Fatalf("empty: %v", err)
	}
	now := time.Now()
	alice := newKey(t, "alice", now.Add(-time.Hour), 0)
	old := newKey(t, "old", now.Add(-48*time.Hour), time.Hour)
	gone := newKey(t, "gone", now.Add(-time.Hour), 0)
	if err := gone.RevokeKey(packet.KeyCompromised, "lost", nil); err != nil {
		t.Fatal(err)
	}
	infos, replaced, err := k.Add(parse(t, public(t, true, gone, alice, old)))
	if err != nil || len(infos) != 3 || replaced[0] {
		t.Fatalf("add: %v %v %v", infos, replaced, err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("keyring file: %v %v", fi, err)
	}
	// Read again from the file, sorted by user ID.
	k, err = backup.OpenKeyring(path)
	if err != nil {
		t.Fatal(err)
	}
	list := k.List()
	if len(list) != 3 || list[0].UserIDs[0] != "alice <alice@example.org>" || list[0].Algorithm != "EdDSA" ||
		!list[0].CanEncrypt || list[0].Expires != nil || list[0].KeyID != backup.Fingerprint(alice)[24:] {
		t.Fatalf("list: %+v", list)
	}
	if !list[1].Revoked || list[1].CanEncrypt || !list[2].Expired || list[2].Expires == nil {
		t.Errorf("revoked, expired: %+v", list[1:])
	}
	// Adding a key again replaces it.
	if _, replaced, err := k.Add(parse(t, public(t, false, alice))); err != nil || !replaced[0] || len(k.List()) != 3 {
		t.Errorf("replace: %v %v", replaced, err)
	}

	fa, fg, fo := backup.Fingerprint(alice), backup.Fingerprint(gone), backup.Fingerprint(old)
	missing := "0000000000000000000000000000000000000000"
	if to, ids, err := k.Recipients([]string{fa}, now); err != nil || len(to) != 1 || ids == "" {
		t.Errorf("recipients: %v %q %v", to, ids, err)
	}
	for fp, want := range map[string]string{fa: "", fg: "revoked", fo: "expired", missing: "missing"} {
		if got := k.Status(fp, now); got != want {
			t.Errorf("status %s: %q, want %q", fp, got, want)
		}
	}
	var re *backup.RecipientError
	if _, _, err := k.Recipients([]string{fa, missing}, now); !errors.As(err, &re) || re.Fingerprint != missing {
		t.Errorf("missing recipient: %v", err)
	}

	if info, err := k.Delete(fg); err != nil || info.Fingerprint != fg || len(k.List()) != 2 {
		t.Errorf("delete: %v %v", info, err)
	}
	if _, err := k.Delete(fg); !errors.Is(err, backup.ErrKeyNotFound) {
		t.Errorf("delete again: %v", err)
	}
}

// decrypt decrypts an armored message with the private key.
func decrypt(t *testing.T, data []byte, key *openpgp.Entity) string {
	t.Helper()
	block, err := armor.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	md, err := openpgp.ReadMessage(block.Body, openpgp.EntityList{key}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(md.UnverifiedBody)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestEncryptedCommit(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	alice := newKey(t, "alice", now.Add(-time.Hour), 0)
	bob := newKey(t, "bob", now.Add(-time.Hour), 0)
	k, err := backup.OpenKeyring(filepath.Join(t.TempDir(), "keyring.asc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.Add(parse(t, public(t, true, alice, bob))); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "firewalls")
	r, err := backup.Open(dir, config.BackupRepo{Branch: "main"}, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	// A plain backup first, as before encryption was switched on.
	if _, err := r.Commit(ctx, map[string][]byte{"fw1.xml": []byte("<psk>secret</psk>")}, "plain"); err != nil {
		t.Fatal(err)
	}
	r.SetEncryption(k, []string{backup.Fingerprint(alice), backup.Fingerprint(bob)})
	if !r.Encrypted() || r.StoredName("fw1.xml") != "fw1.xml.asc" {
		t.Errorf("encrypted %v, stored name %s", r.Encrypted(), r.StoredName("fw1.xml"))
	}
	files := map[string][]byte{"fw1.xml": []byte("<psk>secret</psk>")}
	res, err := r.Commit(ctx, files, "encrypted")
	if err != nil || !res.Changed {
		t.Fatalf("encrypted: %+v %v", res, err)
	}
	if string(files["fw1.xml"]) != "<psk>secret</psk>" {
		t.Error("the caller's files were changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "fw1.xml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("plain file left: %v", err)
	}
	enc, err := r.Read("fw1.xml.asc")
	if err != nil || bytes.Contains(enc, []byte("secret")) || !bytes.HasPrefix(enc, []byte("-----BEGIN PGP MESSAGE-----")) {
		t.Fatalf("encrypted file: %v\n%s", err, enc)
	}
	for _, key := range []*openpgp.Entity{alice, bob} {
		if got := decrypt(t, enc, key); got != "<psk>secret</psk>" {
			t.Errorf("decrypted: %q", got)
		}
	}
	// The plain file is gone from the tree of the commit, too.
	repo, _ := git.PlainOpen(dir)
	head, _ := repo.Head()
	c, _ := repo.CommitObject(head.Hash())
	tree, _ := c.Tree()
	if _, err := tree.File("fw1.xml"); err == nil {
		t.Error("plain file still in the tree")
	}
	// Unchanged: no new encryption, no commit.
	again, err := r.Commit(ctx, map[string][]byte{"fw1.xml": []byte("<psk>secret</psk>")}, "again")
	if err != nil || again.Changed || again.Commit != res.Commit {
		t.Errorf("unchanged: %+v %v", again, err)
	}
	// Other recipients: encrypted again.
	r.SetEncryption(k, []string{backup.Fingerprint(alice)})
	if re, err := r.Commit(ctx, map[string][]byte{"fw1.xml": []byte("<psk>secret</psk>")}, "alice only"); err != nil || !re.Changed {
		t.Errorf("other recipients: %+v %v", re, err)
	}
	// A missing key: an error, nothing written.
	r.SetEncryption(k, []string{"0000000000000000000000000000000000000000"})
	before, _ := os.ReadFile(filepath.Join(dir, "fw1.xml.asc"))
	if _, err := r.Commit(ctx, map[string][]byte{"fw1.xml": []byte("<psk>new</psk>")}, "missing"); err == nil {
		t.Error("missing key: no error")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "fw1.xml.asc")); !bytes.Equal(before, after) {
		t.Error("missing key: file changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "fw1.xml")); !errors.Is(err, os.ErrNotExist) {
		t.Error("missing key: plain file written")
	}
	// Switched off: plain again, the encrypted file is removed.
	r.SetEncryption(k, nil)
	if res, err := r.Commit(ctx, map[string][]byte{"fw1.xml": []byte("<psk>secret</psk>")}, "off"); err != nil || !res.Changed {
		t.Errorf("off: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "fw1.xml.asc")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("encrypted file left: %v", err)
	}
}
