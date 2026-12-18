// SPDX-License-Identifier: GPL-3.0-or-later

package apitoken

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/store"
)

func TestValidateAPIOnly(t *testing.T) {
	n := New{Name: "foreman", Role: "ops", API: true, Lifetime: DefaultLifetime}
	if err := n.Validate([]string{"ops"}); err != nil {
		t.Errorf("a token for the API needs no workflows: %v", err)
	}
}

func TestVerifyLastUsedOncePerMinute(t *testing.T) {
	s, now := newStore(t)
	ctx := context.Background()
	_, secret, err := s.Create(ctx, New{Name: "ci", Role: "ops", API: true, Lifetime: 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	first := *now
	if got, err := s.Verify(ctx, secret); err != nil || !got.LastUsed.Equal(first) || !got.API {
		t.Fatalf("first: %+v %v", got, err)
	}
	*now = now.Add(30 * time.Second)
	if got, _ := s.Verify(ctx, secret); !got.LastUsed.Equal(first) {
		t.Errorf("within a minute: %v, want %v", got.LastUsed, first)
	}
	if l, _ := s.List(ctx); !l[0].LastUsed.Equal(first) {
		t.Errorf("stored within a minute: %v", l[0].LastUsed)
	}
	*now = now.Add(31 * time.Second)
	if got, _ := s.Verify(ctx, secret); !got.LastUsed.Equal(*now) {
		t.Errorf("after a minute: %v, want %v", got.LastUsed, *now)
	}
}

func TestMiddleware(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := audit.New(st.DB(), zerolog.Nop())
	s := NewStore(st.DB())
	ctx := context.Background()
	_, apiSecret, _ := s.Create(ctx, New{Name: "foreman", Role: "dns", API: true, Lifetime: time.Hour})
	_, wfSecret, _ := s.Create(ctx, New{Name: "ci", Role: "dns", Workflows: []string{"w"}, Lifetime: time.Hour})
	_, goneSecret, _ := s.Create(ctx, New{Name: "old", Role: "gone", API: true, Lifetime: time.Hour})
	_, revokedSecret, _ := s.Create(ctx, New{Name: "revoked", Role: "dns", API: true, Lifetime: time.Hour})
	_, _ = s.Revoke(ctx, "revoked")

	perms, _ := rbac.ParseSet([]string{"dns:*:*:write"})
	roles := func(name string) (rbac.Role, bool) {
		if name == "dns" {
			return rbac.Role{Name: "dns", Permissions: perms}, true
		}
		return rbac.Role{}, false
	}
	type seen struct {
		subject *rbac.Subject
		session *session.Session
		actor   audit.Actor
		token   bool
	}
	var got seen
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.subject = auth.SubjectFromContext(r.Context())
		got.session = session.FromContext(r.Context())
		got.actor, _ = audit.ActorFromContext(r.Context())
		got.token = auth.IsToken(r)
		if auth.Check(w, r, rbac.P("dns", "cf", "example.com", rbac.ActionWrite)) {
			w.WriteHeader(http.StatusNoContent)
		}
	})
	h := s.Middleware(roles, log)(inner)
	do := func(method, path, authz string) int {
		t.Helper()
		got = seen{}
		req := httptest.NewRequest(method, path, nil)
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		// A session of a browser that happens to send a cookie as well.
		user := &session.Session{ID: "s", Username: "alice", Source: "ldap", Stage: session.StageAuthenticated}
		req = req.WithContext(auth.WithSubject(session.WithSession(req.Context(), user), &rbac.Subject{Username: "alice"}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	// A token for the API: the role's permissions, no session, the token as the actor.
	if code := do(http.MethodPost, "/api/v1/dns/providers/cf/zones/example.com/records", "Bearer "+apiSecret); code != http.StatusNoContent {
		t.Fatalf("api token: %d", code)
	}
	if got.session != nil || got.subject == nil || got.subject.Username != "token:foreman" || !got.token ||
		got.actor != (audit.Actor{Name: "token:foreman", Source: audit.SourceToken}) || len(got.subject.Roles) != 1 {
		t.Errorf("api token: %+v", got)
	}
	if code := do(http.MethodGet, "/api/v1/dns/providers", "bearer "+apiSecret); code != http.StatusNoContent || !got.token {
		t.Errorf("scheme in lower case: %d", code)
	}

	// Without a bearer token, outside the API and on endpoints with their own credentials,
	// the request is passed on as it is.
	for _, c := range []struct{ method, path, authz string }{
		{http.MethodGet, "/api/v1/dns/providers", ""},
		{http.MethodGet, "/api/v1/dns/providers", "Basic YTpi"},
		{http.MethodGet, "/healthz", "Bearer " + apiSecret},
		{http.MethodPost, "/api/v1/workflows/w/start", "Bearer " + wfSecret},
		{http.MethodPost, "/api/v1/webhooks/netbox", "Bearer something"},
	} {
		if do(c.method, c.path, c.authz); got.session == nil || got.token {
			t.Errorf("%s %s %q: %+v", c.method, c.path, c.authz, got)
		}
	}

	// Refused tokens.
	for _, c := range []struct {
		authz string
		code  int
		actor string
	}{
		{"Bearer " + wfSecret, http.StatusForbidden, "token:ci"},
		{"Bearer " + goneSecret, http.StatusForbidden, "token:old"},
		{"Bearer " + revokedSecret, http.StatusUnauthorized, "token:revoked"},
		{"Bearer dcd_nope_nope", http.StatusUnauthorized, ""},
	} {
		if code := do(http.MethodGet, "/api/v1/dns/providers", c.authz); code != c.code || got.subject != nil {
			t.Errorf("%s: %d %+v", c.actor, code, got)
		}
		e, err := log.Query(ctx, audit.Filter{Action: AuditUse, Limit: 1})
		if err != nil || len(e) != 1 || e[0].Actor != c.actor || e[0].Result != audit.ResultDenied ||
			e[0].Target != "/api/v1/dns/providers" {
			t.Errorf("%s: audit %+v %v", c.actor, e, err)
		}
	}
	// No CSRF token is needed: the token replaces the session before the CSRF check.
	withCSRF := s.Middleware(roles, log)(session.CSRF(inner))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dns/providers/cf/zones/example.com/records", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiSecret)
	user := &session.Session{ID: "s", Username: "alice", Source: "ldap", Stage: session.StageAuthenticated, CSRFToken: "c"}
	req = req.WithContext(session.WithSession(req.Context(), user))
	rec := httptest.NewRecorder()
	withCSRF.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Errorf("POST with a token and no CSRF token: %d %s", rec.Code, rec.Body)
	}

	// The role's permissions as configured now apply.
	perms[0], _ = rbac.Parse("dns:*:*:read")
	if code := do(http.MethodPost, "/api/v1/dns/providers/cf/zones/example.com/records", "Bearer "+apiSecret); code != http.StatusForbidden {
		t.Errorf("role with read only: %d", code)
	}
}

func TestRequireSession(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	tokenReq := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/me/preferences", nil)
		ctx := audit.WithActor(r.Context(), audit.Actor{Name: "token:x", Source: audit.SourceToken})
		return r.WithContext(auth.WithSubject(ctx, &rbac.Subject{Username: "token:x"}))
	}
	rec := httptest.NewRecorder()
	auth.RequireSession(ok).ServeHTTP(rec, tokenReq())
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "session_required") {
		t.Errorf("session endpoint with a token: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	auth.RequireAuthenticated(ok).ServeHTTP(rec, tokenReq())
	if rec.Code != http.StatusNoContent {
		t.Errorf("authenticated endpoint with a token: %d", rec.Code)
	}
}
