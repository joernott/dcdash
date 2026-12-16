// SPDX-License-Identifier: GPL-3.0-or-later

package apitoken

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/rs/zerolog/hlog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
)

// RoleLookup returns a configured role by its name (rbac.Resolver.Role).
type RoleLookup func(name string) (rbac.Role, bool)

// Middleware authenticates requests under /api/v1 that carry "Authorization: Bearer
// dcd_..." with an API token for the REST API (task 29.2). The request then has the
// permissions of the token's role as configured now, the actor token:<name> and no session,
// so neither a session cookie nor a CSRF token is used. It must run after the session and
// authorizer middleware and before the CSRF check.
//
// A token without api, an invalid, revoked or expired token and a token whose role isn't
// configured any more are refused and audited as api_token.use. Successful requests aren't
// audited as such: the changes they make are, with the token as the actor.
//
// POST /api/v1/workflows/{name}/start and the webhooks check their own credentials.
func (s *Store) Middleware(roles RoleLookup, auditLog *audit.Log) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			bearer, ok := bearerToken(r)
			if !ok || !strings.HasPrefix(r.URL.Path, "/api/v1/") || ownCredentials(r) {
				next.ServeHTTP(w, r)
				return
			}
			deny := func(status int, code, msg string, tok Token) {
				e := audit.FromRequest(r, AuditUse, r.URL.Path, audit.ResultDenied)
				e.Actor, e.ActorSource = "", audit.SourceAnonymous
				if tok.Name != "" {
					e.Actor, e.ActorSource = tok.Actor(), audit.SourceToken
				}
				e.Details = map[string]any{"method": r.Method, "path": r.URL.Path, "error": msg}
				_ = auditLog.Record(r.Context(), e)
				httpx.WriteError(w, status, code, msg)
			}
			tok, err := s.Verify(r.Context(), bearer)
			switch {
			case errors.Is(err, ErrInvalid):
				deny(http.StatusUnauthorized, "invalid_token", "invalid, revoked or expired API token", tok)
				return
			case err != nil:
				hlog.FromRequest(r).Error().Err(err).Msg("cannot verify an API token")
				httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error")
				return
			}
			if !tok.API {
				deny(http.StatusForbidden, "forbidden", "this API token may only start workflows", tok)
				return
			}
			role, ok := roles(tok.Role)
			if !ok || role.Name == rbac.RootRole {
				deny(http.StatusForbidden, "forbidden", fmt.Sprintf("the role %q of the API token isn't configured", tok.Role), tok)
				return
			}
			ctx := session.WithSession(r.Context(), nil)
			ctx = audit.WithActor(ctx, audit.Actor{Name: tok.Actor(), Source: audit.SourceToken})
			ctx = auth.WithSubject(ctx, &rbac.Subject{Username: tok.Actor(), Roles: []string{role.Name},
				Permissions: append(rbac.Set{}, role.Permissions...)})
			hlog.FromRequest(r).Debug().Str("component", "apitoken").Str("token", tok.Name).Msg("request with an API token")
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// bearerToken returns the value of an "Authorization: Bearer" header.
func bearerToken(r *http.Request) (string, bool) {
	scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	value = strings.TrimSpace(value)
	return value, value != ""
}

// ownCredentials reports whether the endpoint checks its credentials itself: starting a
// workflow with a token (task 27.3) and the webhooks (task 27.4).
func ownCredentials(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/webhooks/"); ok {
		return rest != "" && !strings.Contains(rest, "/")
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/workflows/"); ok {
		name, end, ok := strings.Cut(rest, "/")
		return ok && name != "" && end == "start"
	}
	return false
}
