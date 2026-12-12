// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/joernott/dcdash/internal/apitoken"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/store"
)

// tokenStart starts a workflow with an API token and returns the status, the error
// code and the instance.
func (a *apiTest) tokenStart(t *testing.T, bearer, workflow string, input map[string]any) (int, string, Instance) {
	t.Helper()
	b, _ := json.Marshal(TokenStartBody{Input: input})
	req, _ := http.NewRequest(http.MethodPost, a.srv.URL+"/api/v1/workflows/"+workflow+"/start", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	var out struct {
		Instance
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &out)
	return res.StatusCode, out.Error.Code, out.Instance
}

func TestTokenStart(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, "user", wfAPI, "other", wfSequence, "ask", wfUserTask, "form", wfStartForm)
	env.withForms(t, map[string]string{"details": formDetails, "start": formStart})
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tokens := apitoken.NewStore(st.DB())
	tok, secret, err := tokens.Create(ctx, apitoken.New{Name: "ci", Role: "ops", Workflows: []string{"user", "ask", "form"},
		Lifetime: time.Hour, CreatedBy: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	api := serveAPIOf(t, env, NewAPI(env.defs, env.e, testFormSources{}).WithTokens(tokens))

	status, _, inst := api.tokenStart(t, secret, "user", map[string]any{"name": "x"})
	if status != http.StatusCreated || inst.Starter.Username != "token:ci" || inst.Starter.Source != audit.SourceToken ||
		inst.Starter.Role != "ops" || inst.Starter.Trigger != TriggerAPI {
		t.Fatalf("start: %d %+v", status, inst.Starter)
	}
	if e, _ := env.audit.Query(ctx, audit.Filter{Action: apitoken.AuditUse, Result: audit.ResultSuccess}); len(e) != 1 ||
		e[0].Actor != "token:ci" || e[0].ActorSource != audit.SourceToken || e[0].Target != "user" {
		t.Errorf("use audit: %+v", e)
	}

	for _, c := range []struct {
		name, bearer, workflow string
		input                  map[string]any
		status                 int
		code                   string
	}{
		{"no token", "", "user", nil, http.StatusUnauthorized, "not_authenticated"},
		{"bad token", "dcd_0000000000000000_nope", "user", nil, http.StatusUnauthorized, "invalid_token"},
		{"not allowed", secret, "other", nil, http.StatusNotFound, "not_found"},
		{"unknown", secret, "gone", nil, http.StatusNotFound, "not_found"},
		{"user task", secret, "ask", nil, http.StatusBadRequest, "invalid_input"},
		{"bad input", secret, "user", map[string]any{}, http.StatusBadRequest, "invalid_input"},
		// The start form applies: host must be one of the data source's values.
		{"start form", secret, "form", map[string]any{"host": "nope"}, http.StatusBadRequest, "invalid_input"},
	} {
		if status, code, _ := api.tokenStart(t, c.bearer, c.workflow, c.input); status != c.status || code != c.code {
			t.Errorf("%s: %d %s", c.name, status, code)
		}
	}
	if e, _ := env.audit.Query(ctx, audit.Filter{Action: apitoken.AuditUse}); len(e) != 8 {
		t.Errorf("%d use audits", len(e))
	}

	// A revoked token can't start any more.
	if _, err := tokens.Revoke(ctx, tok.ID); err != nil {
		t.Fatal(err)
	}
	if status, code, _ := api.tokenStart(t, secret, "user", map[string]any{"name": "x"}); status != http.StatusUnauthorized || code != "invalid_token" {
		t.Errorf("revoked: %d %s", status, code)
	}
}
