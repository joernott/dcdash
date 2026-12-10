// SPDX-License-Identifier: GPL-3.0-or-later

// Package backup keeps configuration backups of switches and firewalls in git
// repositories and pushes them to an upstream (tasks 19.3–19.6,
// docs/backups.md). It uses go-git, so no git binary is needed.
package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/config"
)

// remoteName is the name of the upstream in the repository.
const remoteName = "origin"

// pushTimeout limits a push.
const pushTimeout = 2 * time.Minute

// Repo is a backup repository.
type Repo struct {
	dir  string
	cfg  config.BackupRepo
	auth transport.AuthMethod // nil without remote
	log  zerolog.Logger

	mu   sync.Mutex
	repo *git.Repository
	// keyring and recipients encrypt the files (task 22.2); no recipients: plain text.
	keyring    *Keyring
	recipients []string
}

// Result is the outcome of a commit.
type Result struct {
	// Commit is the hash of the commit with the files; the previous one if
	// nothing changed.
	Commit string `json:"commit"`
	// Changed is false if the files were unchanged (no new commit).
	Changed bool `json:"changed"`
	// Pushed is true if the commit is on the remote; false without remote.
	Pushed bool `json:"pushed"`
	// PushError is set if the push failed; the commit is kept locally.
	PushError string `json:"pushError,omitempty"`
}

// fileName is the pattern of file names in a repository (from switch and
// firewall names).
var fileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Open opens the repository in dir, creating it (or cloning the remote into it)
// if it doesn't exist.
func Open(dir string, cfg config.BackupRepo, log zerolog.Logger) (*Repo, error) {
	r := &Repo{dir: dir, cfg: cfg, log: log.With().Str("component", "backup").Str("repository", filepath.Base(dir)).Logger()}
	// A local path as remote (only in tests; the configuration allows SSH URLs only) needs no
	// authentication.
	if cfg.Remote != "" && !filepath.IsAbs(cfg.Remote) {
		auth, err := sshAuth(cfg)
		if err != nil {
			return nil, err
		}
		r.auth = auth
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	repo, err := git.PlainOpen(dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		repo, err = r.create()
	}
	if err != nil {
		return nil, fmt.Errorf("backup: %s: %w", dir, err)
	}
	r.repo = repo
	if err := r.setRemote(); err != nil {
		return nil, fmt.Errorf("backup: %s: %w", dir, err)
	}
	return r, nil
}

// create clones the remote, or initializes an empty repository if there is no
// remote, the remote is empty or can't be reached.
func (r *Repo) create() (*git.Repository, error) {
	if r.cfg.Remote != "" {
		ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
		defer cancel()
		repo, err := git.PlainCloneContext(ctx, r.dir, false, &git.CloneOptions{URL: r.cfg.Remote, Auth: r.auth,
			RemoteName: remoteName, ReferenceName: plumbing.NewBranchReferenceName(r.cfg.Branch), SingleBranch: true})
		if err == nil {
			r.log.Info().Msg("backup repository cloned")
			return repo, nil
		}
		if !errors.Is(err, transport.ErrEmptyRemoteRepository) {
			r.log.Warn().Err(err).Msg("backup repository not cloned, created empty")
		}
		// A failed clone may leave a partial repository behind.
		if err := removeContents(r.dir); err != nil {
			return nil, err
		}
	}
	repo, err := git.PlainInitWithOptions(r.dir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName(r.branch())}})
	if err == nil {
		r.log.Info().Msg("backup repository created")
	}
	return repo, err
}

func removeContents(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repo) branch() string {
	if r.cfg.Branch == "" {
		return "main"
	}
	return r.cfg.Branch
}

// setRemote configures, changes or removes the remote to match the configuration.
func (r *Repo) setRemote() error {
	cur, err := r.repo.Remote(remoteName)
	switch {
	case errors.Is(err, git.ErrRemoteNotFound):
		cur = nil
	case err != nil:
		return err
	}
	if cur != nil && (r.cfg.Remote == "" || len(cur.Config().URLs) != 1 || cur.Config().URLs[0] != r.cfg.Remote) {
		if err := r.repo.DeleteRemote(remoteName); err != nil {
			return err
		}
		cur = nil
	}
	if cur == nil && r.cfg.Remote != "" {
		_, err := r.repo.CreateRemote(&gitconfig.RemoteConfig{Name: remoteName, URLs: []string{r.cfg.Remote}})
		return err
	}
	return nil
}

// sshAuth builds the SSH authentication with the key and the known hosts.
func sshAuth(cfg config.BackupRepo) (transport.AuthMethod, error) {
	ep, err := transport.NewEndpoint(cfg.Remote)
	if err != nil {
		return nil, fmt.Errorf("backup: remote: %w", err)
	}
	user := ep.User
	if user == "" {
		user = "git"
	}
	port := ep.Port
	if port == 0 {
		port = 22
	}
	keys, err := gitssh.NewPublicKeys(user, []byte(cfg.SSHKey.Value()), "")
	if err != nil {
		return nil, fmt.Errorf("backup: ssh_key: %w", err)
	}
	db, err := gitssh.NewKnownHostsDb(cfg.KnownHosts)
	if err != nil {
		return nil, fmt.Errorf("backup: known_hosts: %w", err)
	}
	// go-git derives the host key algorithms from known_hosts only for its own default
	// callback. Without them the server may present a key type known_hosts does not list,
	// which is then refused as a mismatch.
	keys.HostKeyCallback = db.HostKeyCallback()
	keys.HostKeyAlgorithms = db.HostKeyAlgorithms(net.JoinHostPort(ep.Host, strconv.Itoa(port)))
	return keys, nil
}

// Dir returns the directory of the repository.
func (r *Repo) Dir() string { return r.dir }

// HasRemote reports whether the repository is pushed to an upstream.
func (r *Repo) HasRemote() bool { return r.cfg.Remote != "" }

// EncryptedExt is the extension of encrypted backup files (ASCII armored OpenPGP).
const EncryptedExt = ".asc"

// stateFile keeps the hashes of the plain texts of encrypted files, in the .git
// directory, so that it is never committed or pushed.
const stateFile = "dcdash-encrypted.json"

// SetEncryption makes the repository encrypt its files to the keys with the
// fingerprints (task 22.2); no fingerprints: plain text.
func (r *Repo) SetEncryption(k *Keyring, fingerprints []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keyring, r.recipients = k, slices.Clone(fingerprints)
}

// Encrypted reports whether the files are encrypted.
func (r *Repo) Encrypted() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.encrypted()
}

func (r *Repo) encrypted() bool { return r.keyring != nil && len(r.recipients) > 0 }

// Recipients returns the fingerprints the files are encrypted to.
func (r *Repo) Recipients() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.recipients)
}

// StoredName returns the name a file has in the repository: with EncryptedExt
// if the files are encrypted.
func (r *Repo) StoredName(name string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.storedName(name)
}

func (r *Repo) storedName(name string) string {
	if r.encrypted() {
		return name + EncryptedExt
	}
	return name
}

// Commit writes the files (name to content), commits them if they changed and
// pushes to the remote, if there is one. A failed push is reported in the
// result, not as error: the commit stays and is pushed with the next one. With
// encryption, the files are stored encrypted (name + EncryptedExt) and the plain
// ones removed; if a file can't be encrypted, nothing is written.
func (r *Repo) Commit(ctx context.Context, files map[string][]byte, message string) (Result, error) {
	for name := range files {
		if !fileName.MatchString(name) {
			return Result{}, fmt.Errorf("backup: invalid file name %q", name)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	wt, err := r.repo.Worktree()
	if err != nil {
		return Result{}, err
	}
	// The contents are replaced when encrypted; the caller's map stays as it is.
	files = maps.Clone(files)
	var state map[string]string
	if r.encrypted() {
		if state, err = r.encryptFiles(files); err != nil {
			return Result{}, err
		}
	}
	for name, data := range files {
		stored, stale := name, name+EncryptedExt
		if r.encrypted() {
			stored, stale = name+EncryptedExt, name
		}
		if data != nil {
			if err := os.WriteFile(filepath.Join(r.dir, stored), data, 0o600); err != nil {
				return Result{}, fmt.Errorf("backup: %w", err)
			}
			if _, err := wt.Add(stored); err != nil {
				return Result{}, fmt.Errorf("backup: add %s: %w", stored, err)
			}
		}
		// The file in the other form (plain after switching encryption on, encrypted
		// after switching it off) is removed.
		if err := r.remove(wt, stale); err != nil {
			return Result{}, err
		}
	}
	st, err := wt.Status()
	if err != nil {
		return Result{}, fmt.Errorf("backup: status: %w", err)
	}
	var res Result
	if st.IsClean() {
		if head, err := r.repo.Head(); err == nil {
			res.Commit = head.Hash().String()
		}
	} else {
		h, err := wt.Commit(message, &git.CommitOptions{Author: &object.Signature{Name: "dcdash", Email: "dcdash@localhost", When: time.Now()}})
		if err != nil {
			return Result{}, fmt.Errorf("backup: commit: %w", err)
		}
		res.Commit, res.Changed = h.String(), true
		r.log.Info().Str("commit", res.Commit).Str("message", message).Msg("backup committed")
	}
	if state != nil {
		if err := r.writeState(state); err != nil {
			r.log.Warn().Err(err).Msg("hashes of the encrypted backups not saved")
		}
	}
	if r.cfg.Remote != "" && res.Commit != "" {
		if err := r.push(ctx); err != nil {
			res.PushError = err.Error()
			r.log.Warn().Err(err).Msg("backup not pushed")
		} else {
			res.Pushed = true
		}
	}
	return res, nil
}

// encryptFiles replaces the contents of the files with their encrypted form, or
// with nil if the plain text and the keys are those of the stored file. It
// returns the new hashes of the plain texts.
func (r *Repo) encryptFiles(files map[string][]byte) (map[string]string, error) {
	to, keys, err := r.keyring.Recipients(r.recipients, time.Now())
	if err != nil {
		return nil, fmt.Errorf("backup: not encrypted, nothing stored: %w", err)
	}
	state := r.readState()
	for name, data := range files {
		h := plainHash(keys, data)
		if _, err := os.Stat(filepath.Join(r.dir, name+EncryptedExt)); err == nil && state[name] == h {
			files[name] = nil
			continue
		}
		enc, err := encrypt(data, name, to)
		if err != nil {
			return nil, err
		}
		files[name], state[name] = enc, h
	}
	return state, nil
}

// remove deletes a file from the worktree and the index, if it is there.
func (r *Repo) remove(wt *git.Worktree, name string) error {
	if _, err := os.Stat(filepath.Join(r.dir, name)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if _, err := wt.Remove(name); err != nil {
		// Not tracked: only on disk.
		if err := os.Remove(filepath.Join(r.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("backup: remove %s: %w", name, err)
		}
	}
	return nil
}

func (r *Repo) readState() map[string]string {
	state := map[string]string{}
	data, err := os.ReadFile(filepath.Join(r.dir, ".git", stateFile)) //nolint:gosec // G304: below the repository
	if err == nil {
		_ = json.Unmarshal(data, &state)
	}
	return state
}

func (r *Repo) writeState(state map[string]string) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(r.dir, ".git", stateFile), data, 0o600)
}

// push pushes the current branch to the configured branch of the remote.
func (r *Repo) push(ctx context.Context) error {
	head, err := r.repo.Head()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	spec := gitconfig.RefSpec(head.Name().String() + ":" + plumbing.NewBranchReferenceName(r.branch()).String())
	err = r.repo.PushContext(ctx, &git.PushOptions{RemoteName: remoteName, RefSpecs: []gitconfig.RefSpec{spec}, Auth: r.auth})
	if errors.Is(err, git.NoErrAlreadyUpToDate) {
		return nil
	}
	return err
}

// Read returns the last backup of a file, or os.ErrNotExist.
func (r *Repo) Read(name string) ([]byte, error) {
	if !fileName.MatchString(name) {
		return nil, os.ErrNotExist
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(name)
}
