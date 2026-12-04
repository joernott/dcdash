// SPDX-License-Identifier: GPL-3.0-or-later

package backup

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
	"testing"

	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"

	"github.com/joernott/dcdash/internal/config"
)

// The host key algorithms are taken from known_hosts, so a server that prefers another key
// type than the pinned one is not refused as a mismatch.
func TestSSHAuthHostKeyAlgorithms(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	hostKey := string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	knownHosts := filepath.Join(t.TempDir(), "known_hosts")
	content := "[git.example.org]:2222 " + hostKey + "git.example.org " + hostKey
	if err := os.WriteFile(knownHosts, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ remote, user string }{
		{"ssh://backup@git.example.org:2222/net/switches.git", "backup"},
		{"git@git.example.org:/srv/git/switches.git", "git"},
		{"git.example.org:net/switches.git", "git"},
	} {
		auth, err := sshAuth(config.BackupRepo{
			Remote: tc.remote, SSHKey: config.NewSecret(string(pem.EncodeToMemory(block))), KnownHosts: knownHosts,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.remote, err)
		}
		keys := auth.(*gitssh.PublicKeys)
		if keys.User != tc.user || !slices.Contains(keys.HostKeyAlgorithms, ssh.KeyAlgoED25519) ||
			slices.Contains(keys.HostKeyAlgorithms, ssh.KeyAlgoRSA) {
			t.Errorf("%s: user %q, algorithms %v", tc.remote, keys.User, keys.HostKeyAlgorithms)
		}
	}
}
