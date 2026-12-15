// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/workflow/form"
)

func (d testDefs) Definitions() []*Definition {
	out := make([]*Definition, 0, len(d))
	for _, def := range d {
		out = append(out, def)
	}
	slices.SortFunc(out, func(a, b *Definition) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

const wfAPI = `
title: {en: Create user, de: Benutzer anlegen}
input:
  type: object
  required: [name]
  properties:
    name: {type: string}
    password: {type: string, writeOnly: true}
elements:
  - {id: start, type: startEvent, next: task}
  - {id: task, type: serviceTask, name: {en: Create, de: Anlegen}, action: test.item.fail, next: end}
  - {id: end, type: endEvent}
`

var apiUsers = map[string][]string{
	"alice": {"workflow:user:instance:operate"},
	"bob":   {"workflow:user:instance:operate", "workflow:other:definition:read"},
	"carol": {"workflow:*:instance:admin", "workflow:*:definition:read"},
	"frank": {"workflow:ask:instance:operate"},
	"grace": {"workflow:start:instance:operate", "workflow:ask:instance:operate"},
	"hank":  {"workflow:*:definition:read", "workflow:ask:instance:operate"},
	"ivan":  {"workflow:zone:instance:operate"},
	"dave":  {"workflow:user:definition:read"},
	"eve":   {"dns:*:*:read"},
}

type apiTest struct {
	*testEnv
	srv *httptest.Server
}

func newAPITest(t *testing.T) *apiTest {
	t.Helper()
	return serveAPI(t, newTestEnv(t, "user", wfAPI, "other", wfSequence), nil)
}

// serveAPI serves the API of a test environment.
func serveAPI(t *testing.T, env *testEnv, sources FormSources) *apiTest {
	t.Helper()
	return serveAPIOf(t, env, NewAPI(env.defs, env.e, sources))
}

// serveAPIOf serves an API (or the editor) of a test environment.
func serveAPIOf(t *testing.T, env *testEnv, api interface{ Register(*http.ServeMux) }) *apiTest {
	t.Helper()
	mux := http.NewServeMux()
	api.Register(mux)
	authz := auth.NewAuthorizer(rbac.NewResolver("", nil), env.audit)
	inject := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("X-Test-User")
		if perms, ok := apiUsers[user]; ok {
			set, _ := rbac.ParseSet(perms)
			ctx := session.WithSession(r.Context(), &session.Session{ID: "sess-" + user, Username: user, DisplayName: "User " + user,
				Source: "ldap", Stage: session.StageAuthenticated})
			r = r.WithContext(auth.WithSubject(ctx, &rbac.Subject{Username: user, Permissions: set}))
		}
		mux.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(authz.Middleware(inject))
	t.Cleanup(srv.Close)
	return &apiTest{testEnv: env, srv: srv}
}

// do sends a request and returns the status and the error code, decoding a success into out.
func (a *apiTest) do(t *testing.T, user, method, path string, body, out any) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, a.srv.URL+path, rd)
	req.Header.Set("X-Test-User", user)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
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

func TestAPIDefinitions(t *testing.T) {
	a := newAPITest(t)
	names := func(user string) []string {
		var l []DefinitionInfo
		if st, code := a.do(t, user, "GET", "/api/v1/workflows", nil, &l); st != http.StatusOK {
			t.Fatalf("%s: %d %s", user, st, code)
		}
		var out []string
		for _, d := range l {
			out = append(out, d.Name)
		}
		return out
	}
	for user, want := range map[string][]string{"alice": {"user"}, "bob": {"other", "user"}, "carol": {"other", "user"},
		"dave": {"user"}, "eve": nil} {
		if got := names(user); !slices.Equal(got, want) {
			t.Errorf("%s sees %v, want %v", user, got, want)
		}
	}
	if st, _ := a.do(t, "nobody", "GET", "/api/v1/workflows", nil, nil); st != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", st)
	}

	// The file content only with definition:read.
	var d DefinitionDetail
	a.do(t, "alice", "GET", "/api/v1/workflows/user", nil, &d)
	if !d.CanStart || d.CanRead || d.Content != "" || d.Diagram != nil || d.Title.In("de") != "Benutzer anlegen" || d.Input == nil {
		t.Errorf("alice: %+v", d)
	}
	d = DefinitionDetail{}
	a.do(t, "dave", "GET", "/api/v1/workflows/user", nil, &d)
	if d.CanStart || !d.CanRead || d.Content == "" || d.Version == "" || d.Diagram == nil || len(d.Diagram.Nodes) == 0 {
		t.Errorf("dave: %+v", d)
	}
	for _, c := range []struct{ user, path string }{{"eve", "/api/v1/workflows/user"}, {"alice", "/api/v1/workflows/other"},
		{"carol", "/api/v1/workflows/missing"}} {
		if st, _ := a.do(t, c.user, "GET", c.path, nil, nil); st != http.StatusNotFound {
			t.Errorf("%s %s: %d", c.user, c.path, st)
		}
	}
}

func TestAPIInstances(t *testing.T) {
	a := newAPITest(t)
	start := func(user string, input map[string]any) (Instance, int, string) {
		var inst Instance
		st, code := a.do(t, user, "POST", "/api/v1/workflows/user/instances", StartBody{Input: input}, &inst)
		a.settle()
		return inst, st, code
	}

	// Starting needs operate; invalid input is 400.
	if _, st, _ := start("dave", map[string]any{"name": "x"}); st != http.StatusForbidden {
		t.Errorf("dave starts: %d", st)
	}
	if _, st, _ := start("eve", map[string]any{"name": "x"}); st != http.StatusNotFound {
		t.Errorf("eve starts: %d", st)
	}
	if _, st, code := start("alice", map[string]any{}); st != http.StatusBadRequest || code != "invalid_input" {
		t.Errorf("invalid input: %d %s", st, code)
	}

	// The instance runs as alice; the secret start variable isn't shown.
	a.acts.failNext(action.ErrForbidden)
	inst, st, _ := start("alice", map[string]any{"name": "x", "password": "geheim"})
	if st != http.StatusCreated || inst.Starter != (Starter{Username: "alice", DisplayName: "User alice", Source: "ldap"}) ||
		inst.Input["password"] != SecretValue || inst.Input["name"] != "x" {
		t.Fatalf("start: %d %+v", st, inst)
	}
	if l := a.audited(t, AuditStart); len(l) != 1 || l[0].Actor != "alice" || l[0].ClientIP == "" {
		t.Errorf("start audit: %+v", l)
	}
	path := "/api/v1/workflow-instances/" + inst.ID
	var detail InstanceDetail
	a.do(t, "alice", "GET", path, nil, &detail)
	if detail.Instance.State != StateIncident || detail.Instance.Input["password"] != SecretValue || len(detail.History) == 0 ||
		detail.Title.In("en") != "Create user" || detail.Tokens[0].Error.Code != action.ErrForbidden ||
		detail.Elements["task"].Name.In("de") != "Anlegen" || detail.Elements["start"].Type != TypeStartEvent ||
		detail.Diagram == nil || len(detail.Diagram.Nodes) != len(detail.Elements) {
		t.Fatalf("detail: %+v", detail)
	}
	var raw map[string]any
	a.do(t, "alice", "GET", path, nil, &raw)
	if _, ok := raw["completions"].([]any); !ok {
		t.Errorf("completions are not a list: %v", raw["completions"])
	}
	bobs, _, _ := start("bob", map[string]any{"name": "y"})
	a.do(t, "bob", "GET", "/api/v1/workflow-instances/"+bobs.ID, nil, &raw)
	if _, ok := raw["tokens"].([]any); !ok {
		t.Errorf("tokens of an ended instance are not a list: %v", raw["tokens"])
	}

	// Own instances with operate, all with admin; others don't exist.
	list := func(user, query string) []string {
		var l []Instance
		if st, code := a.do(t, user, "GET", "/api/v1/workflow-instances"+query, nil, &l); st != http.StatusOK {
			t.Fatalf("%s: %d %s", user, st, code)
		}
		var out []string
		for _, i := range l {
			if i.Vars != nil || i.Input != nil {
				t.Errorf("list with variables: %+v", i)
			}
			out = append(out, i.ID)
		}
		slices.Sort(out)
		return out
	}
	all := []string{inst.ID, bobs.ID}
	slices.Sort(all)
	for _, c := range []struct {
		user, query string
		want        []string
	}{
		{"alice", "", []string{inst.ID}},
		{"bob", "", []string{bobs.ID}},
		{"carol", "", all},
		{"carol", "?mine=true", nil},
		{"carol", "?active=true", []string{inst.ID}},
		{"carol", "?workflow=other", nil},
		{"dave", "", nil},
	} {
		if got := list(c.user, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s %s: %v, want %v", c.user, c.query, got, c.want)
		}
	}
	if got := list("carol", "?limit=1"); len(got) != 1 || !slices.Contains(all, got[0]) {
		t.Errorf("limit 1: %v", got)
	}
	if st, _ := a.do(t, "carol", "GET", "/api/v1/workflow-instances?limit=0", nil, nil); st != http.StatusBadRequest {
		t.Errorf("limit 0: %d", st)
	}
	for _, user := range []string{"bob", "dave", "eve"} {
		if st, _ := a.do(t, user, "GET", path, nil, nil); st != http.StatusNotFound {
			t.Errorf("%s sees alice's instance: %d", user, st)
		}
		if st, _ := a.do(t, user, "POST", path+"/cancel", nil, nil); st != http.StatusNotFound {
			t.Errorf("%s cancels alice's instance: %d", user, st)
		}
	}

	// Retry and cancel.
	if st, code := a.do(t, "alice", "POST", "/api/v1/workflow-instances/"+bobs.ID+"/retry", nil, nil); st != http.StatusNotFound {
		t.Errorf("retry of another's: %d %s", st, code)
	}
	if st, code := a.do(t, "bob", "POST", "/api/v1/workflow-instances/"+bobs.ID+"/retry", nil, nil); st != http.StatusConflict || code != "ended" {
		t.Errorf("retry ended: %d %s", st, code)
	}
	if st, _ := a.do(t, "carol", "POST", path+"/retry", nil, nil); st != http.StatusNoContent {
		t.Fatalf("retry: %d", st)
	}
	a.settle()
	if l := a.audited(t, AuditRetry); len(l) != 1 || l[0].Actor != "carol" {
		t.Errorf("retry audit: %+v", l)
	}
	if st, code := a.do(t, "alice", "POST", path+"/cancel", nil, nil); st != http.StatusConflict || code != "ended" {
		t.Errorf("cancel completed: %d %s", st, code)
	}

	a.acts.failNext(action.ErrForbidden)
	inst, _, _ = start("alice", map[string]any{"name": "z"})
	path = "/api/v1/workflow-instances/" + inst.ID
	if st, code := a.do(t, "alice", "POST", path+"/cancel", nil, nil); st != http.StatusNoContent {
		t.Fatalf("cancel: %d %s", st, code)
	}
	detail = InstanceDetail{}
	a.do(t, "alice", "GET", path, nil, &detail)
	if detail.Instance.State != StateCanceled {
		t.Errorf("canceled: %+v", detail.Instance)
	}
	if st, code := a.do(t, "alice", "POST", path+"/retry", nil, nil); st != http.StatusConflict || code != "ended" {
		t.Errorf("retry canceled: %d %s", st, code)
	}
	if st, _ := a.do(t, "carol", "POST", "/api/v1/workflow-instances/nope/retry", nil, nil); st != http.StatusNotFound {
		t.Errorf("retry unknown: %d", st)
	}
}

func TestAPILimit(t *testing.T) {
	a := newAPITest(t)
	for i := range 4 {
		a.acts.failNext(action.ErrForbidden)
		var inst Instance
		st, code := a.do(t, "alice", "POST", "/api/v1/workflows/user/instances", StartBody{Input: map[string]any{"name": "x"}}, &inst)
		a.settle()
		if i < 3 && st != http.StatusCreated {
			t.Fatalf("start %d: %d %s", i, st, code)
		}
		if i == 3 && (st != http.StatusTooManyRequests || code != "limit") {
			t.Errorf("over the limit: %d %s", st, code)
		}
	}
}

// testFormSources gives the test source to users who may operate the workflow.
type testFormSources struct{}

func (testFormSources) Values(ctx context.Context, subj *rbac.Subject, source string, params map[string]string) ([]any, error) {
	if !subj.Can(perm("ask", ResourceInstance, rbac.ActionOperate)) {
		return nil, nil
	}
	return testSources(ctx, source, params)
}

func TestAPITasks(t *testing.T) {
	env := newTestEnv(t, "ask", wfUserTask)
	env.withForms(t, map[string]string{"details": formDetails})
	a := serveAPI(t, env, testFormSources{})
	var inst Instance
	if st, code := a.do(t, "frank", "POST", "/api/v1/workflows/ask/instances", map[string]any{"input": map[string]any{"n": 2}}, &inst); st != http.StatusCreated {
		t.Fatalf("start: %d %s", st, code)
	}
	a.settle()

	var tasks []UserTask
	a.do(t, "frank", "GET", "/api/v1/workflow-tasks", nil, &tasks)
	if len(tasks) != 1 || tasks[0].Instance != inst.ID || tasks[0].Element != "ask" {
		t.Fatalf("tasks %+v", tasks)
	}
	var none []UserTask
	if st, _ := a.do(t, "carol", "GET", "/api/v1/workflow-tasks", nil, &none); st != http.StatusOK || none == nil || len(none) != 0 {
		t.Errorf("carol's tasks: %d %v", st, none)
	}
	path := "/api/v1/workflow-instances/" + inst.ID + "/tasks/" + tasks[0].Token

	// The form with its start values, only for the starter (an admin neither).
	var tf map[string]any
	if st, code := a.do(t, "frank", "GET", path, nil, &tf); st != http.StatusOK {
		t.Fatalf("task: %d %s", st, code)
	}
	def, _ := tf["definition"].(map[string]any)
	if tf["values"].(map[string]any)["size"] != 4.0 || def["name"] != "details" || def["elements"].(map[string]any)["pin"] == nil {
		t.Errorf("task form %v", tf)
	}
	for _, user := range []string{"carol", "alice"} {
		if st, code := a.do(t, user, "GET", path, nil, nil); st != http.StatusNotFound || code != "not_found" {
			t.Errorf("%s: %d %s", user, st, code)
		}
	}

	// Invalid values come back by field.
	req, _ := http.NewRequest(http.MethodPost, a.srv.URL+path, bytes.NewReader([]byte(`{"values": {"size": 0, "host": "h7"}}`)))
	req.Header.Set("X-Test-User", "frank")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || !bytes.Contains(data, []byte(`"fields":[{"field":"size","code":"invalid","rule":"between"},{"field":"host","code":"option"}]`)) {
		t.Errorf("invalid: %d %s", res.StatusCode, data)
	}

	if st, code := a.do(t, "frank", "POST", path, map[string]any{"values": map[string]any{"size": 3, "pin": "1234", "host": "h1"}}, nil); st != http.StatusNoContent {
		t.Fatalf("complete: %d %s", st, code)
	}
	a.settle()
	if st, code := a.do(t, "frank", "POST", path, map[string]any{"values": map[string]any{"size": 3}}, nil); st != http.StatusConflict || code != "ended" {
		t.Errorf("again: %d %s", st, code)
	}
	var d InstanceDetail
	a.do(t, "frank", "GET", "/api/v1/workflow-instances/"+inst.ID, nil, &d)
	if d.Instance.State != StateCompleted || d.Instance.Vars["pin"] != SecretValue || d.Instance.Vars["size"] != 3.0 {
		t.Errorf("instance %+v", d.Instance)
	}
}

func TestAPIStartForm(t *testing.T) {
	env := newTestEnv(t, "start", wfStartForm)
	env.withForms(t, map[string]string{"start": formStart})
	a := serveAPI(t, env, testFormSources{})

	// The detail has the start form, also without definition:read.
	var d map[string]any
	if st, code := a.do(t, "grace", "GET", "/api/v1/workflows/start", nil, &d); st != http.StatusOK {
		t.Fatalf("detail: %d %s", st, code)
	}
	sf, _ := d["startForm"].(map[string]any)
	if sf["name"] != "start" || sf["elements"].(map[string]any)["host"] == nil || d["content"] != nil {
		t.Errorf("detail %v", d)
	}
	// With definition:read, the content is the workflow file, not the stored bundle of the
	// workflow and its forms (task 28.8.3).
	var full DefinitionDetail
	if st, code := a.do(t, "hank", "GET", "/api/v1/workflows/start", nil, &full); st != http.StatusOK || full.Content != wfStartForm {
		t.Errorf("content for hank: %d %s %q", st, code, full.Content)
	}

	req, _ := http.NewRequest(http.MethodPost, a.srv.URL+"/api/v1/workflows/start/instances", bytes.NewReader([]byte(`{"input": {"host": "h7"}}`)))
	req.Header.Set("X-Test-User", "grace")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || !bytes.Contains(data, []byte(`"fields":[{"field":"host","code":"option"}]`)) {
		t.Errorf("invalid: %d %s", res.StatusCode, data)
	}
	var inst Instance
	if st, code := a.do(t, "grace", "POST", "/api/v1/workflows/start/instances", map[string]any{"input": map[string]any{"host": "h1"}}, &inst); st != http.StatusCreated || inst.Input["host"] != "h1" {
		t.Errorf("start: %d %s %+v", st, code, inst)
	}
	a.settle()
}

// testSourceRegistry offers the specs of the test source to the preview.
type testSourceRegistry struct{ testFormSources }

func (testSourceRegistry) Specs() []formsource.Spec { return []formsource.Spec{{Name: "test.hosts"}} }

func TestAPIPreview(t *testing.T) {
	a := serveAPI(t, newTestEnv(t, "user", wfAPI), testSourceRegistry{})
	const path = "/api/v1/workflow-forms/preview"
	var shown struct {
		Form struct {
			Name     string         `json:"name"`
			Elements map[string]any `json:"elements"`
		} `json:"form"`
		Checked bool `json:"checked"`
	}
	if st, code := a.do(t, "hank", "POST", path, PreviewBody{Content: formDetails}, &shown); st != http.StatusOK ||
		shown.Form.Name != "preview" || shown.Checked || len(shown.Form.Elements) != 3 {
		t.Fatalf("preview: %d %s %+v", st, code, shown)
	}
	var p Preview
	a.do(t, "hank", "POST", path, PreviewBody{Content: formDetails, Values: map[string]any{"size": 12, "host": "h9"}}, &p)
	if !p.Checked || p.Values != nil || len(p.Errors) != 2 || p.Errors[0].Field != "size" || p.Errors[1].Code != form.CodeOption {
		t.Errorf("invalid values: %+v", p)
	}
	p = Preview{}
	a.do(t, "hank", "POST", path, PreviewBody{Content: formDetails, Values: map[string]any{"size": "3", "host": "h2"}}, &p)
	if !p.Checked || len(p.Errors) != 0 || p.Values["size"] != 3.0 || p.Values["host"] != "h2" {
		t.Errorf("valid values: %+v", p)
	}
	for _, c := range []struct {
		user, content string
		status        int
		code          string
	}{
		{"hank", "elements:\n  x: {type: nope}\n", http.StatusBadRequest, "invalid_form"},
		{"hank", "elements:\n  x: {type: select, items: {source: nope}}\n", http.StatusBadRequest, "invalid_form"},
		{"dave", formDetails, http.StatusForbidden, "forbidden"},
		{"alice", formDetails, http.StatusForbidden, "forbidden"},
	} {
		if st, code := a.do(t, c.user, "POST", path, PreviewBody{Content: c.content}, nil); st != c.status || code != c.code {
			t.Errorf("%s %q: %d %s", c.user, c.content, st, code)
		}
	}
}

func TestAPIButtons(t *testing.T) {
	a := serveAPI(t, newTestEnv(t, "zone", wfSlot, "user", wfAPI), nil)
	ctx := func(zone string) map[string]any { return map[string]any{"provider": "cf", "zone": zone} }
	body := ButtonsRequest{Slot: "dns.zone.toolbar", Contexts: []map[string]any{ctx("a.example"), ctx("secret.example"), ctx("b.example")}}
	var buttons []Button
	if st, code := a.do(t, "ivan", "POST", "/api/v1/workflow-buttons", body, &buttons); st != http.StatusOK {
		t.Fatalf("%d %s", st, code)
	}
	if len(buttons) != 1 || buttons[0].Workflow != "zone" || buttons[0].Icon != "search" || buttons[0].Label.In("de") != "Zone prüfen" ||
		!slices.Equal(buttons[0].Contexts, []int{0, 2}) {
		t.Errorf("buttons %+v", buttons)
	}
	var none []Button
	if st, _ := a.do(t, "eve", "POST", "/api/v1/workflow-buttons", body, &none); st != http.StatusOK || none == nil || len(none) != 0 {
		t.Errorf("eve: %d %+v", st, none)
	}
	for _, bad := range []ButtonsRequest{
		{Slot: "nope"},
		{Slot: "dns.zone.toolbar", Contexts: []map[string]any{{"zone": "x"}}},
	} {
		if st, code := a.do(t, "ivan", "POST", "/api/v1/workflow-buttons", bad, nil); st != http.StatusBadRequest || code != "invalid_request" {
			t.Errorf("%+v: %d %s", bad, st, code)
		}
	}
	var slots []Slot
	if a.do(t, "eve", "GET", "/api/v1/workflow-slots", nil, &slots); len(slots) != len(Slots) {
		t.Errorf("slots %+v", slots)
	}

	// Started from the slot, with its context.
	var inst Instance
	start := map[string]any{"input": map[string]any{"zone": "a.example"}, "slot": "dns.zone.toolbar", "context": ctx("a.example")}
	if st, code := a.do(t, "ivan", "POST", "/api/v1/workflows/zone/instances", start, &inst); st != http.StatusCreated || inst.Context["provider"] != "cf" {
		t.Errorf("start: %d %s %+v", st, code, inst)
	}
	start["context"] = ctx("secret.example")
	if st, code := a.do(t, "ivan", "POST", "/api/v1/workflows/zone/instances", start, nil); st != http.StatusBadRequest || code != "invalid_input" {
		t.Errorf("hidden button: %d %s", st, code)
	}
	a.settle()
}
