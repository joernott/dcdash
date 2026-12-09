// SPDX-License-Identifier: GPL-3.0-or-later

package backup_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/backup"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/store"
)

var keyUsers = map[string][]string{
	"reader": {"system:core:backupkeys:read"},
	"writer": {"system:core:backupkeys:write"},
	"nobody": {"switch:*:*:read"},
}

type keysEnv struct {
	srv   *httptest.Server
	keys  *backup.Keys
	audit *audit.Log
}

func newKeysEnv(t *testing.T, keyserver http.Handler, recipients []string) *keysEnv {
	t.Helper()
	cfg := config.Backups{Keyserver: "none"}
	if keyserver != nil {
		ks := httptest.NewTLSServer(keyserver)
		t.Cleanup(ks.Close)
		ca := filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ks.Certificate().Raw}), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg = config.Backups{Keyserver: strings.Replace(ks.URL, "https://", "hkps://", 1) + "/", KeyserverTLS: config.TLSClient{CAFile: ca}}
	}
	k, err := backup.OpenKeyring(filepath.Join(t.TempDir(), "keyring.asc"))
	if err != nil {
		t.Fatal(err)
	}
	repo, err := backup.Open(filepath.Join(t.TempDir(), "firewalls"), config.BackupRepo{Branch: "main"}, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	repo.SetEncryption(k, recipients)
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &keysEnv{audit: audit.New(st.DB(), zerolog.Nop())}
	if e.keys, err = backup.NewKeys(k, cfg, map[string]*backup.Repo{"firewalls": repo}, e.audit, zerolog.Nop()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	e.keys.Register(mux)
	authz := auth.NewAuthorizer(rbac.NewResolver("", nil), e.audit)
	inject := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("X-Test-User")
		set, _ := rbac.ParseSet(keyUsers[user])
		ctx := session.WithSession(r.Context(), &session.Session{ID: "sess-" + user, Username: user, Source: "ldap", Stage: session.StageAuthenticated})
		mux.ServeHTTP(w, r.WithContext(auth.WithSubject(ctx, &rbac.Subject{Username: user, Permissions: set})))
	})
	e.srv = httptest.NewServer(authz.Middleware(inject))
	t.Cleanup(e.srv.Close)
	return e
}

// do sends a request and returns the status, the error code and decodes the body into out.
func (e *keysEnv) do(t *testing.T, user, method, path string, body, out any) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("X-Test-User", user)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		var eb struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &eb)
		return res.StatusCode, eb.Error.Code
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
	return res.StatusCode, ""
}

func TestKeysAPI(t *testing.T) {
	now := time.Now()
	alice := newKey(t, "alice", now.Add(-time.Hour), 0)
	bob := newKey(t, "bob", now.Add(-time.Hour), 0)
	fa, fb := backup.Fingerprint(alice), backup.Fingerprint(bob)
	var searches []string
	keyserver := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		searches = append(searches, q.Get("search"))
		if r.URL.Path != "/pks/lookup" || q.Get("op") != "get" || q.Get("options") != "mr" {
			http.NotFound(w, r)
			return
		}
		switch q.Get("search") {
		case "alice@example.org":
			_, _ = w.Write(public(t, true, alice))
		case "0x" + fb:
			// More than was asked for: only bob is added.
			_, _ = w.Write(public(t, true, alice, bob))
		default:
			http.NotFound(w, r)
		}
	})
	e := newKeysEnv(t, keyserver, []string{fa})

	var list backup.KeyList
	if code, _ := e.do(t, "reader", "GET", "/api/v1/backups/keys", nil, &list); code != 200 ||
		len(list.Keys) != 0 || !strings.HasPrefix(list.Keyserver, "https://127.0.0.1:") || strings.HasSuffix(list.Keyserver, "/") ||
		len(list.Recipients) != 1 || list.Recipients[0].Problem != "missing" || list.Recipients[0].Repository != "firewalls" {
		t.Fatalf("empty list: %d %+v", code, list)
	}
	for _, c := range []struct{ user, method, path string }{
		{"nobody", "GET", "/api/v1/backups/keys"},
		{"reader", "POST", "/api/v1/backups/keys"},
		{"reader", "POST", "/api/v1/backups/keys/search"},
		{"reader", "DELETE", "/api/v1/backups/keys/" + fa},
	} {
		if code, _ := e.do(t, c.user, c.method, c.path, map[string]string{}, nil); code != http.StatusForbidden {
			t.Errorf("%s %s %s: %d", c.user, c.method, c.path, code)
		}
	}

	// Upload, armored.
	var added backup.AddResult
	code, _ := e.do(t, "writer", "POST", "/api/v1/backups/keys", map[string]string{"data": base64.StdEncoding.EncodeToString(public(t, true, alice))}, &added)
	if code != 200 || len(added.Added) != 1 || added.Added[0].Fingerprint != fa || added.Added[0].Replaced {
		t.Fatalf("upload: %d %+v", code, added)
	}
	for name, data := range map[string]string{"not base64": "%%%", "not a key": base64.StdEncoding.EncodeToString([]byte("hello"))} {
		if code, ec := e.do(t, "writer", "POST", "/api/v1/backups/keys", map[string]string{"data": data}, nil); code != 400 {
			t.Errorf("%s: %d %s", name, code, ec)
		}
	}

	// Search by email address and by fingerprint (with spaces), add by fingerprint.
	var found backup.SearchResult
	if code, _ := e.do(t, "writer", "POST", "/api/v1/backups/keys/search", map[string]string{"query": " alice@example.org "}, &found); code != 200 ||
		len(found.Keys) != 1 || found.Keys[0].Fingerprint != fa {
		t.Errorf("search email: %d %+v", code, found)
	}
	if code, _ := e.do(t, "writer", "POST", "/api/v1/backups/keys/search", map[string]string{"query": "nobody@example.org"}, &found); code != 200 || len(found.Keys) != 0 {
		t.Errorf("search unknown: %d %+v", code, found)
	}
	if code, ec := e.do(t, "writer", "POST", "/api/v1/backups/keys/search", map[string]string{"query": "alice"}, nil); code != 400 || ec != "invalid_query" {
		t.Errorf("invalid query: %d %s", code, ec)
	}
	spaced := strings.Join([]string{fb[:4], fb[4:8], fb[8:]}, " ")
	added = backup.AddResult{}
	if code, _ := e.do(t, "writer", "POST", "/api/v1/backups/keys/keyserver", map[string]string{"fingerprint": "0x" + spaced}, &added); code != 200 ||
		len(added.Added) != 1 || added.Added[0].Fingerprint != fb {
		t.Errorf("add from keyserver: %d %+v", code, added)
	}
	if code, ec := e.do(t, "writer", "POST", "/api/v1/backups/keys/keyserver", map[string]string{"fingerprint": strings.Repeat("A", 40)}, nil); code != 404 {
		t.Errorf("unknown fingerprint: %d %s", code, ec)
	}
	if want := "alice@example.org"; searches[0] != want {
		t.Errorf("searches %v", searches)
	}

	list = backup.KeyList{}
	e.do(t, "reader", "GET", "/api/v1/backups/keys", nil, &list)
	if len(list.Keys) != 2 || list.Recipients[0].Problem != "" {
		t.Fatalf("list: %+v", list)
	}
	for _, k := range list.Keys {
		want := k.Fingerprint == fa
		if (len(k.UsedBy) == 1) != want {
			t.Errorf("used by %s: %v", k.Fingerprint, k.UsedBy)
		}
	}

	// A key in use can't be deleted; another one can.
	if code, ec := e.do(t, "writer", "DELETE", "/api/v1/backups/keys/"+fa, nil, nil); code != 409 || ec != "key_in_use" {
		t.Errorf("delete in use: %d %s", code, ec)
	}
	if code, _ := e.do(t, "writer", "DELETE", "/api/v1/backups/keys/"+strings.ToLower(fb), nil, nil); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if code, _ := e.do(t, "writer", "DELETE", "/api/v1/backups/keys/"+fb, nil, nil); code != 404 {
		t.Errorf("delete again: %d", code)
	}
}

func TestKeysWithoutKeyserver(t *testing.T) {
	e := newKeysEnv(t, nil, nil)
	if code, ec := e.do(t, "writer", "POST", "/api/v1/backups/keys/search", map[string]string{"query": "a@example.org"}, nil); code != 409 || ec != "no_keyserver" {
		t.Errorf("search: %d %s", code, ec)
	}
	var list backup.KeyList
	if e.do(t, "reader", "GET", "/api/v1/backups/keys", nil, &list); list.Keyserver != "" {
		t.Errorf("keyserver %q", list.Keyserver)
	}
}
