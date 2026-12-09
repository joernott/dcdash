// SPDX-License-Identifier: GPL-3.0-or-later

package backup

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/tlsutil"
)

// The keyring page (task 22.2): list the keys, add them from a file or a keyserver,
// delete them.

// Audit actions of the keyring.
const (
	AuditKeyAdd    = "backup.key.add"
	AuditKeyDelete = "backup.key.delete"
)

// maxKeyserverAnswer limits the answer of the keyserver.
const maxKeyserverAnswer = 1 << 20

// keyserverTimeout limits a keyserver lookup.
const keyserverTimeout = 20 * time.Second

var (
	// keyQuery is what the keyserver is searched for: a fingerprint, a long key
	// ID or an email address.
	fingerprintQuery = regexp.MustCompile(`^([0-9A-F]{40}|[0-9A-F]{64})$`)
	keyIDQuery       = regexp.MustCompile(`^[0-9A-F]{16}$`)
	emailQuery       = regexp.MustCompile(`^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$`)
)

// Keys serves the keyring.
type Keys struct {
	Keyring *Keyring
	// Repos are the backup repositories by name ("switches", "firewalls"), for the
	// recipients they encrypt to.
	Repos map[string]*Repo
	// Keyserver is the base URL of the keyserver; "" if the lookup is off.
	Keyserver string
	Audit     *audit.Log
	Log       zerolog.Logger

	client *http.Client
}

// NewKeys creates the keyring service with the keyserver of the configuration.
func NewKeys(k *Keyring, cfg config.Backups, repos map[string]*Repo, auditLog *audit.Log, log zerolog.Logger) (*Keys, error) {
	s := &Keys{Keyring: k, Repos: repos, Keyserver: cfg.KeyserverURL(), Audit: auditLog, Log: log.With().Str("component", "backup").Logger()}
	if s.Keyserver != "" {
		u, err := url.Parse(s.Keyserver)
		if err != nil {
			return nil, fmt.Errorf("backup: keyserver: %w", err)
		}
		tc, err := tlsutil.ClientConfig(cfg.KeyserverTLS, u.Hostname())
		if err != nil {
			return nil, fmt.Errorf("backup: keyserver_tls: %w", err)
		}
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = tc
		s.client = &http.Client{Transport: tr, Timeout: keyserverTimeout,
			CheckRedirect: func(r *http.Request, via []*http.Request) error {
				if r.URL.Scheme != "https" || len(via) > 3 {
					return errors.New("redirect refused")
				}
				return nil
			}}
	}
	return s, nil
}

// Register adds the routes.
func (s *Keys) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/backups/keys", auth.Require(rbac.PermBackupKeysRead, http.HandlerFunc(s.handleList)))
	mux.Handle("POST /api/v1/backups/keys", auth.Require(rbac.PermBackupKeysWrite, http.HandlerFunc(s.handleUpload)))
	mux.Handle("POST /api/v1/backups/keys/search", auth.Require(rbac.PermBackupKeysWrite, http.HandlerFunc(s.handleSearch)))
	mux.Handle("POST /api/v1/backups/keys/keyserver", auth.Require(rbac.PermBackupKeysWrite, http.HandlerFunc(s.handleKeyserver)))
	mux.Handle("DELETE /api/v1/backups/keys/{fingerprint}", auth.Require(rbac.PermBackupKeysWrite, http.HandlerFunc(s.handleDelete)))
}

// ListedKey is a key of the keyring with the repositories that encrypt to it.
type ListedKey struct {
	KeyInfo
	UsedBy []string `json:"usedBy"`
}

// Recipient is a configured recipient of a repository; Problem is "" if it can be
// used, else "missing", "revoked", "expired" or "noEncryption".
type Recipient struct {
	Repository  string `json:"repository"`
	Fingerprint string `json:"fingerprint"`
	Problem     string `json:"problem,omitempty"`
}

// KeyList is the answer of GET /api/v1/backups/keys.
type KeyList struct {
	Keys       []ListedKey `json:"keys"`
	Recipients []Recipient `json:"recipients"`
	// Keyserver is the keyserver of the lookup; "" if it is off.
	Keyserver string `json:"keyserver"`
}

func (s *Keys) repoNames() []string {
	names := make([]string, 0, len(s.Repos))
	for n := range s.Repos {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// usedBy returns the repositories that encrypt to a key.
func (s *Keys) usedBy(fp string) []string {
	out := []string{}
	for _, n := range s.repoNames() {
		if slices.Contains(s.Repos[n].Recipients(), fp) {
			out = append(out, n)
		}
	}
	return out
}

func (s *Keys) handleList(w http.ResponseWriter, _ *http.Request) {
	out := KeyList{Keys: []ListedKey{}, Recipients: []Recipient{}, Keyserver: s.Keyserver}
	for _, k := range s.Keyring.List() {
		out.Keys = append(out.Keys, ListedKey{KeyInfo: k, UsedBy: s.usedBy(k.Fingerprint)})
	}
	now := time.Now()
	for _, n := range s.repoNames() {
		for _, fp := range s.Repos[n].Recipients() {
			out.Recipients = append(out.Recipients, Recipient{Repository: n, Fingerprint: fp, Problem: s.Keyring.Status(fp, now)})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// AddResult is the answer of adding keys.
type AddResult struct {
	Added []AddedKey `json:"added"`
}

// AddedKey is a key that was added; Replaced is true if it was there already.
type AddedKey struct {
	KeyInfo
	Replaced bool `json:"replaced"`
}

// add adds keys and records them in the audit log.
func (s *Keys) add(w http.ResponseWriter, r *http.Request, list openpgp.EntityList, source string) {
	infos, replaced, err := s.Keyring.Add(list)
	if err != nil {
		s.Log.Error().Err(err).Msg("keyring not saved")
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "the keyring could not be saved")
		return
	}
	out := AddResult{Added: make([]AddedKey, 0, len(infos))}
	for i, k := range infos {
		out.Added = append(out.Added, AddedKey{KeyInfo: k, Replaced: replaced[i]})
		s.Audit.RecordRequest(r, AuditKeyAdd, k.Fingerprint, audit.ResultSuccess,
			map[string]any{"userIds": k.UserIDs, "source": source, "replaced": replaced[i]})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Keys) handleUpload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		// Data is the key file, base64 encoded (armored or binary).
		Data string `json:"data"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	data, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "data: not base64")
		return
	}
	list, err := ParseKeys(data)
	if err != nil {
		s.Audit.RecordRequest(r, AuditKeyAdd, "", audit.ResultFailure, map[string]any{"source": "upload", "error": err.Error()})
		httpx.WriteError(w, http.StatusBadRequest, "invalid_key", err.Error())
		return
	}
	s.add(w, r, list, "upload")
}

// lookup fetches the keys for a query from the keyserver (HKP, op=get).
func (s *Keys) lookup(ctx context.Context, query string) (openpgp.EntityList, error) {
	search := query
	if fingerprintQuery.MatchString(query) || keyIDQuery.MatchString(query) {
		search = "0x" + query
	}
	u := s.Keyserver + "/pks/lookup?op=get&options=mr&search=" + url.QueryEscape(search)
	ctx, cancel := context.WithTimeout(ctx, keyserverTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "dcdash")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("keyserver: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("keyserver: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxKeyserverAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("keyserver: %w", err)
	}
	if len(data) > maxKeyserverAnswer {
		return nil, errors.New("keyserver: answer too large")
	}
	list, err := ParseKeys(data)
	if err != nil {
		return nil, fmt.Errorf("keyserver: %w", err)
	}
	return list, nil
}

// normalizeQuery checks a search: a fingerprint or key ID (spaces, colons and 0x
// allowed) or an email address. ok is false for anything else.
func normalizeQuery(q string) (string, bool) {
	q = strings.TrimSpace(q)
	if emailQuery.MatchString(q) {
		return q, true
	}
	f := config.NormalizeFingerprint(q)
	return f, fingerprintQuery.MatchString(f) || keyIDQuery.MatchString(f)
}

// keyserverReady writes an error and returns false if the lookup is off.
func (s *Keys) keyserverReady(w http.ResponseWriter) bool {
	if s.client == nil {
		httpx.WriteError(w, http.StatusConflict, "no_keyserver", "no keyserver is configured")
		return false
	}
	return true
}

// SearchResult is the answer of a keyserver search; the keys aren't added.
type SearchResult struct {
	Keys []KeyInfo `json:"keys"`
}

func (s *Keys) handleSearch(w http.ResponseWriter, r *http.Request) {
	if !s.keyserverReady(w) {
		return
	}
	var req struct {
		Query string `json:"query"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	q, ok := normalizeQuery(req.Query)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "a fingerprint, a long key ID (16 hex digits) or an email address")
		return
	}
	list, err := s.lookup(r.Context(), q)
	if err != nil {
		s.Log.Warn().Err(err).Str("query", q).Msg("keyserver lookup failed")
		httpx.WriteError(w, http.StatusBadGateway, "keyserver_error", err.Error())
		return
	}
	out := SearchResult{Keys: make([]KeyInfo, 0, len(list))}
	now := time.Now()
	for _, e := range list {
		out.Keys = append(out.Keys, Info(e, now))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Keys) handleKeyserver(w http.ResponseWriter, r *http.Request) {
	if !s.keyserverReady(w) {
		return
	}
	var req struct {
		Fingerprint string `json:"fingerprint"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	fp := config.NormalizeFingerprint(req.Fingerprint)
	if !fingerprintQuery.MatchString(fp) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "fingerprint: 40 or 64 hex digits")
		return
	}
	list, err := s.lookup(r.Context(), fp)
	if err != nil {
		s.Log.Warn().Err(err).Str("fingerprint", fp).Msg("keyserver lookup failed")
		s.Audit.RecordRequest(r, AuditKeyAdd, fp, audit.ResultFailure, map[string]any{"source": "keyserver", "error": err.Error()})
		httpx.WriteError(w, http.StatusBadGateway, "keyserver_error", err.Error())
		return
	}
	// Only the key that was asked for, whatever else the keyserver sends.
	list = slices.DeleteFunc(list, func(e *openpgp.Entity) bool { return Fingerprint(e) != fp })
	if len(list) == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "the keyserver has no key "+fp)
		return
	}
	s.add(w, r, list, "keyserver")
}

func (s *Keys) handleDelete(w http.ResponseWriter, r *http.Request) {
	fp := config.NormalizeFingerprint(r.PathValue("fingerprint"))
	if used := s.usedBy(fp); len(used) > 0 {
		httpx.WriteError(w, http.StatusConflict, "key_in_use",
			"the backups of "+strings.Join(used, " and ")+" are encrypted to this key (backups.<repository>.encrypt_to)")
		return
	}
	info, err := s.Keyring.Delete(fp)
	if errors.Is(err, ErrKeyNotFound) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "key not found")
		return
	}
	if err != nil {
		s.Log.Error().Err(err).Msg("keyring not saved")
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "the keyring could not be saved")
		return
	}
	s.Audit.RecordRequest(r, AuditKeyDelete, fp, audit.ResultSuccess, map[string]any{"userIds": info.UserIDs})
	w.WriteHeader(http.StatusNoContent)
}

// WarnUnusable logs a warning for each configured recipient that can't be used:
// the backups of its repository fail until the key is added or replaced.
func (s *Keys) WarnUnusable() {
	now := time.Now()
	for _, n := range s.repoNames() {
		for _, fp := range s.Repos[n].Recipients() {
			if p := s.Keyring.Status(fp, now); p != "" {
				s.Log.Warn().Str("repository", n).Str("fingerprint", fp).Str("problem", p).
					Msg("backups can't be encrypted to this key and fail; add the key on the keyring page")
			}
		}
	}
}
