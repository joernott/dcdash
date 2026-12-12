// SPDX-License-Identifier: GPL-3.0-or-later

package apitoken

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/store"
)

func TestAPI(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := audit.New(st.DB(), zerolog.Nop())
	mux := http.NewServeMux()
	NewAPI(NewStore(st.DB()), func() []string { return []string{"ops"} }, log).Register(mux)

	do := func(user string, roles []string, method, path string, body any, out any) int {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		req := httptest.NewRequest(method, path, &b)
		req.Header.Set("Content-Type", "application/json")
		ctx := session.WithSession(req.Context(), &session.Session{ID: "s", Username: user, Source: "ldap", Stage: session.StageAuthenticated})
		req = req.WithContext(auth.WithSubject(ctx, &rbac.Subject{Username: user, Roles: roles}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if out != nil {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code
	}
	root := []string{rbac.RootRole}

	if st := do("bob", []string{"ops"}, "GET", "/api/v1/admin/api-tokens", nil, nil); st != http.StatusForbidden {
		t.Errorf("non-root list: %d", st)
	}
	if st := do("bob", []string{"ops"}, "POST", "/api/v1/admin/api-tokens", CreateBody{Name: "x", Role: "ops", Workflows: []string{"w"}}, nil); st != http.StatusForbidden {
		t.Errorf("non-root create: %d", st)
	}

	var c Created
	if st := do("admin", root, "POST", "/api/v1/admin/api-tokens", CreateBody{Name: "ci", Role: "ops", Workflows: []string{"w"}}, &c); st != http.StatusCreated ||
		c.Secret == "" || c.Token.CreatedBy != "admin" || c.Token.Expires.Sub(c.Token.Created) != DefaultLifetime {
		t.Fatalf("create: %d %+v", st, c)
	}
	if st := do("admin", root, "POST", "/api/v1/admin/api-tokens", CreateBody{Name: "ci", Role: "ops", Workflows: []string{"w"}}, nil); st != http.StatusConflict {
		t.Errorf("duplicate: %d", st)
	}
	if st := do("admin", root, "POST", "/api/v1/admin/api-tokens", CreateBody{Name: "x", Role: "root", Workflows: []string{"w"}, Days: 7}, nil); st != http.StatusBadRequest {
		t.Errorf("root role: %d", st)
	}
	var l List
	if st := do("admin", root, "GET", "/api/v1/admin/api-tokens", nil, &l); st != http.StatusOK || len(l.Tokens) != 1 || len(l.Roles) != 1 {
		t.Errorf("list: %d %+v", st, l)
	}
	var revoked Token
	if st := do("admin", root, "DELETE", "/api/v1/admin/api-tokens/"+c.Token.ID, nil, &revoked); st != http.StatusOK || revoked.Revoked.IsZero() {
		t.Errorf("revoke: %d %+v", st, revoked)
	}
	if st := do("admin", root, "DELETE", "/api/v1/admin/api-tokens/nope", nil, nil); st != http.StatusNotFound {
		t.Errorf("revoke unknown: %d", st)
	}
	for _, act := range []string{AuditCreate, AuditRevoke} {
		if e, _ := log.Query(context.Background(), audit.Filter{Action: act}); len(e) != 1 || e[0].Actor != "admin" || e[0].Target != "ci" {
			t.Errorf("%s audit: %+v", act, e)
		}
	}
}
