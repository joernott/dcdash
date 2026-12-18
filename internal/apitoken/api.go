// SPDX-License-Identifier: GPL-3.0-or-later

package apitoken

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/hlog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/session"
)

// Audit actions of the tokens.
const (
	AuditCreate = "api_token.create"
	AuditRevoke = "api_token.revoke"
	AuditUse    = "api_token.use"
)

// API is the administration of the tokens, for root only.
type API struct {
	store *Store
	roles func() []string
	audit *audit.Log
}

// NewAPI returns the API; roles returns the roles a token may be bound to.
func NewAPI(store *Store, roles func() []string, auditLog *audit.Log) *API {
	return &API{store: store, roles: roles, audit: auditLog}
}

// Register adds the routes.
func (a *API) Register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/admin/api-tokens", auth.RequireRoot(http.HandlerFunc(a.handleList)))
	mux.Handle("POST /api/v1/admin/api-tokens", auth.RequireRoot(http.HandlerFunc(a.handleCreate)))
	mux.Handle("DELETE /api/v1/admin/api-tokens/{id}", auth.RequireRoot(http.HandlerFunc(a.handleRevoke)))
}

// List is the response of GET /api/v1/admin/api-tokens.
type List struct {
	Tokens []Token `json:"tokens"`
	// Roles are the roles a new token may be bound to.
	Roles []string `json:"roles"`
}

// CreateBody is the body of POST /api/v1/admin/api-tokens.
type CreateBody struct {
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Workflows []string `json:"workflows"`
	// API allows the token the whole REST API with the permissions of its role.
	API bool `json:"api"`
	// Days is the lifetime in days (default 90, at most 366).
	Days int `json:"days"`
}

// Created is the response of a creation: the token with its secret, shown once.
type Created struct {
	Token  Token  `json:"token"`
	Secret string `json:"secret"`
}

func internalError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	hlog.FromRequest(r).Error().Err(err).Msg(msg)
	httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error")
}

func (a *API) handleList(w http.ResponseWriter, r *http.Request) {
	l, err := a.store.List(r.Context())
	if err != nil {
		internalError(w, r, err, "cannot list API tokens")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, List{Tokens: l, Roles: a.roles()})
}

func (a *API) handleCreate(w http.ResponseWriter, r *http.Request) {
	var body CreateBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	days := body.Days
	if days == 0 {
		days = int(DefaultLifetime.Hours() / 24)
	}
	by := ""
	if s := session.FromContext(r.Context()); s != nil {
		by = s.Username
	}
	n := New{Name: strings.TrimSpace(body.Name), Role: body.Role, Workflows: body.Workflows, API: body.API,
		Lifetime: time.Duration(days) * 24 * time.Hour, CreatedBy: by}
	if err := n.Validate(a.roles()); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_input", err.Error())
		return
	}
	t, secret, err := a.store.Create(r.Context(), n)
	switch {
	case errors.Is(err, ErrExists):
		httpx.WriteError(w, http.StatusConflict, "conflict", err.Error())
		return
	case err != nil:
		internalError(w, r, err, "cannot create API token")
		return
	}
	a.audit.RecordRequest(r, AuditCreate, t.Name, audit.ResultSuccess,
		map[string]any{"id": t.ID, "role": t.Role, "workflows": t.Workflows, "api": t.API, "expires": t.Expires.Format(time.RFC3339)})
	httpx.WriteJSON(w, http.StatusCreated, Created{Token: t, Secret: secret})
}

func (a *API) handleRevoke(w http.ResponseWriter, r *http.Request) {
	t, err := a.store.Revoke(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "API token not found")
		return
	case err != nil:
		internalError(w, r, err, "cannot revoke API token")
		return
	}
	a.audit.RecordRequest(r, AuditRevoke, t.Name, audit.ResultSuccess, map[string]any{"id": t.ID})
	httpx.WriteJSON(w, http.StatusOK, t)
}
