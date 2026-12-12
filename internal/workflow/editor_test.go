// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/config"
)

// newTestEditor returns an editor whose service knows the workflow other, the form ask,
// the test actions, the role ops and the webhook hook.
func newTestEditor(t *testing.T) *Editor {
	t.Helper()
	dir, forms := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "other.yaml"), []byte(wfSequence), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(forms, "ask.yaml"), []byte("elements:\n  note: {type: text}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Workflows{Dir: dir, FormsDir: forms, Webhooks: []config.Webhook{{Name: "hook", Secret: config.NewSecret("0123456789abcdef0123456789abcdef")}}}
	svc := New(cfg, newTestActions().reg, nil, []string{"ops", "root"}, zerolog.Nop())
	if len(svc.Definitions()) != 1 {
		t.Fatalf("definitions: %v", svc.Definitions())
	}
	schema, err := os.ReadFile("../../docs/workflow.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEditor(svc, schema)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEditorCheck(t *testing.T) {
	e := newTestEditor(t)
	ok := e.Check("draft", []byte(wfAPI))
	if !ok.Valid || len(ok.Problems) != 0 || ok.Diagram == nil || len(ok.Diagram.Nodes) != 3 {
		t.Fatalf("valid workflow: %+v", ok)
	}
	for _, c := range []struct {
		name, content string
		line          int
		source, msg   string
		diagram       bool
	}{
		{"syntax", "title: x\nelements: [\n", 2, "check", "did not find expected", false},
		{"empty", "", 1, "check", "the file is empty", false},
		{"schema type", "title: x\nelements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: nope}\n", 4, "schema", "/elements/1", false},
		{"schema unknown key", "title: x\ncolour: red\nelements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: endEvent}\n", 1, "schema", "colour", false},
		{"parser", "title: x\nelements:\n  - {id: start, type: startEvent, next: gone}\n  - {id: end, type: endEvent}\n", 3, "check", "gone", false},
		{"action", "title: x\nelements:\n  - {id: start, type: startEvent, next: t}\n  - {id: t, type: serviceTask, action: test.item.nope, next: end}\n  - {id: end, type: endEvent}\n",
			4, "check", "action: test.item.nope doesn't exist", true},
		{"form", "title: x\nelements:\n  - {id: start, type: startEvent, form: nope, next: end}\n  - {id: end, type: endEvent}\n", 0, "check", "nope", true},
		{"run_as", "title: x\nrun_as: nobody\nelements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: endEvent}\n", 0, "check", "nobody", true},
		{"webhook", "title: x\nrun_as: ops\ntriggers:\n  - {webhook: nope}\nelements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: endEvent}\n",
			4, "check", "nope", true},
		{"call", "title: x\nelements:\n  - {id: start, type: startEvent, next: c}\n  - {id: c, type: callActivity, workflow: ghost, next: end}\n  - {id: end, type: endEvent}\n",
			0, "check", "calls the workflow ghost", true},
	} {
		got := e.Check("draft", []byte(c.content))
		if got.Valid || len(got.Problems) == 0 || (got.Diagram != nil) != c.diagram {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		p := got.Problems[0]
		if p.Source != c.source || !strings.Contains(p.Message, c.msg) || c.line != 0 && p.Line != c.line {
			t.Errorf("%s: %+v", c.name, got.Problems)
		}
		if strings.HasPrefix(p.Message, "draft.yaml") || strings.HasPrefix(p.Message, "line ") {
			t.Errorf("%s: file name in %q", c.name, p.Message)
		}
	}
	// A draft may call the loaded workflows and replace one of the same name.
	calls := "title: x\nelements:\n  - {id: start, type: startEvent, next: c}\n  - {id: c, type: callActivity, workflow: other, next: end}\n  - {id: end, type: endEvent}\n"
	if got := e.Check("draft", []byte(calls)); !got.Valid {
		t.Errorf("call to other: %+v", got.Problems)
	}
	if got := e.Check("other", []byte(strings.ReplaceAll(calls, "workflow: other", "workflow: draft"))); got.Valid {
		t.Errorf("draft replacing other, calling draft: %+v", got)
	}
}

func TestEditorFlatten(t *testing.T) {
	inner := errors.Join(errors.New(`element "a" (line 3): x`), errors.New(`element "b" (line 5): y`))
	err := errors.Join(fmt.Errorf("f.yaml: %w", inner), errors.New("f.yaml: plain"), fmt.Errorf("other: %w", inner))
	got := flatten(err, "f.yaml: ")
	want := []string{`element "a" (line 3): x`, `element "b" (line 5): y`, "plain", `other: element "a" (line 3): x`, `other: element "b" (line 5): y`}
	if !slices.Equal(got, want) {
		t.Errorf("flatten: %q", got)
	}
	if lineOf(got[1]) != 5 || lineOf("plain") != 0 {
		t.Error("lineOf")
	}
}

func TestEditorCatalog(t *testing.T) {
	c := newTestEditor(t).Catalog()
	if !slices.Equal(c.Forms, []string{"ask"}) || !slices.Equal(c.Roles, []string{"ops"}) || !slices.Equal(c.Webhooks, []string{"hook"}) ||
		!slices.Equal(c.Workflows, []string{"other"}) || len(c.Slots) != len(Slots) || c.Sources == nil {
		t.Fatalf("catalog: %+v", c)
	}
	i := slices.IndexFunc(c.Actions, func(a EditorAction) bool { return a.ID == "test.item.echo" })
	if i < 0 {
		t.Fatalf("actions: %+v", c.Actions)
	}
	a := c.Actions[i]
	want := []EditorField{{Name: "value", Type: "object", Optional: true}, {Name: "name", Type: "string", Optional: true}, {Name: "code", Type: "string", Optional: true}}
	if !slices.Equal(a.Input, want) || !slices.Equal(a.Output, []EditorField{{Name: "value", Type: "object"}, {Name: "n", Type: "integer"}}) {
		t.Errorf("fields: %+v", a)
	}
}

func TestEditorAPI(t *testing.T) {
	a := serveAPIOf(t, newTestEnv(t), newTestEditor(t))
	var res EditorCheck
	if st, code := a.do(t, "hank", "POST", "/api/v1/workflow-editor/check", EditorBody{Content: wfAPI}, &res); st != http.StatusOK || !res.Valid {
		t.Fatalf("check: %d %s %+v", st, code, res)
	}
	var cat EditorCatalog
	if st, code := a.do(t, "hank", "GET", "/api/v1/workflow-editor/catalog", nil, &cat); st != http.StatusOK || len(cat.Actions) == 0 {
		t.Fatalf("catalog: %d %s %+v", st, code, cat)
	}
	var f EditorForm
	if st, code := a.do(t, "hank", "GET", "/api/v1/workflow-editor/forms/ask", nil, &f); st != http.StatusOK ||
		f.Name != "ask" || f.Content != "elements:\n  note: {type: text}\n" {
		t.Fatalf("form: %d %s %+v", st, code, f)
	}
	for _, c := range []struct {
		user, method, path string
		body               any
		status             int
		code               string
	}{
		{"hank", "POST", "/api/v1/workflow-editor/check", EditorBody{Name: "Bad Name", Content: wfAPI}, http.StatusBadRequest, "invalid_request"},
		{"dave", "POST", "/api/v1/workflow-editor/check", EditorBody{Content: wfAPI}, http.StatusForbidden, "forbidden"},
		{"dave", "GET", "/api/v1/workflow-editor/catalog", nil, http.StatusForbidden, "forbidden"},
		{"nobody", "GET", "/api/v1/workflow-editor/catalog", nil, http.StatusUnauthorized, "not_authenticated"},
		{"hank", "GET", "/api/v1/workflow-editor/forms/nope", nil, http.StatusNotFound, "not_found"},
		{"dave", "GET", "/api/v1/workflow-editor/forms/ask", nil, http.StatusForbidden, "forbidden"},
	} {
		if st, code := a.do(t, c.user, c.method, c.path, c.body, nil); st != c.status || code != c.code {
			t.Errorf("%s %s %s: %d %s", c.user, c.method, c.path, st, code)
		}
	}
}
