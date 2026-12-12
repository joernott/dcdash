// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// maxEditorProblems limits the problems one check returns.
const maxEditorProblems = 100

// EditorBody is the body of POST /api/v1/workflow-editor/check (task 28.2).
type EditorBody struct {
	// Name is the name of the workflow (the file name without extension); default draft.
	Name    string `json:"name"`
	Content string `json:"content"`
}

// EditorProblem is a problem of a workflow file, with its line if known.
type EditorProblem struct {
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	// Source is schema (docs/workflow.schema.json) or check (the checks of dcdash).
	Source string `json:"source"`
}

// EditorCheck is the result of a check: the problems and, if the file could be read, the
// diagram.
type EditorCheck struct {
	Valid    bool            `json:"valid"`
	Problems []EditorProblem `json:"problems"`
	Diagram  *Diagram        `json:"diagram,omitempty"`
}

// EditorCatalog is what the dialogs of the editor offer (task 28.2).
type EditorCatalog struct {
	Actions   []EditorAction    `json:"actions"`
	Forms     []string          `json:"forms"`
	Roles     []string          `json:"roles"`
	Webhooks  []string          `json:"webhooks"`
	Workflows []string          `json:"workflows"`
	Slots     []Slot            `json:"slots"`
	Sources   []formsource.Spec `json:"sources"`
}

// EditorAction is an action with its fields.
type EditorAction struct {
	ID          string        `json:"id"`
	Description string        `json:"description"`
	Input       []EditorField `json:"input"`
	Output      []EditorField `json:"output"`
	Idempotent  bool          `json:"idempotent"`
	Undo        string        `json:"undo,omitempty"`
}

// EditorField is a field of an action's input or output.
type EditorField struct {
	Name string `json:"name"`
	// Type is string, integer, number, boolean, array or object.
	Type     string `json:"type"`
	Optional bool   `json:"optional"`
	Secret   bool   `json:"secret,omitempty"`
}

// Editor checks workflow files for the workflow editor; it doesn't save them.
type Editor struct {
	svc    *Service
	schema *jsonschema.Schema
}

// NewEditor returns the editor's API; schema is docs/workflow.schema.json.
func NewEditor(svc *Service, schema []byte) (*Editor, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, fmt.Errorf("workflow schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(noLoader{})
	if err := c.AddResource("workflow.schema.json", doc); err != nil {
		return nil, err
	}
	s, err := c.Compile("workflow.schema.json")
	if err != nil {
		return nil, fmt.Errorf("workflow schema: %w", err)
	}
	return &Editor{svc: svc, schema: s}, nil
}

// Register adds the routes.
func (e *Editor) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/workflow-editor/check", e.handleCheck)
	mux.HandleFunc("GET /api/v1/workflow-editor/catalog", e.handleCatalog)
	mux.HandleFunc("GET /api/v1/workflow-editor/forms/{name}", e.handleForm)
}

func (e *Editor) handleCheck(w http.ResponseWriter, r *http.Request) {
	if subject(w, r) == nil || !auth.Check(w, r, perm("*", ResourceDefinition, rbac.ActionRead)) {
		return
	}
	var body EditorBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if body.Name == "" {
		body.Name = "draft"
	}
	if !ValidName(body.Name) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "name: lower-case letters, digits and '-' (at most 64)")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, e.Check(body.Name, []byte(body.Content)))
}

func (e *Editor) handleCatalog(w http.ResponseWriter, r *http.Request) {
	if subject(w, r) == nil || !auth.Check(w, r, perm("*", ResourceDefinition, rbac.ActionRead)) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, e.Catalog())
}

// EditorForm is a loaded form file for the form editor (task 28.6).
type EditorForm struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

func (e *Editor) handleForm(w http.ResponseWriter, r *http.Request) {
	if subject(w, r) == nil || !auth.Check(w, r, perm("*", ResourceDefinition, rbac.ActionRead)) {
		return
	}
	forms, _ := form.Load(e.svc.cfg.FormsDir)
	f, ok := forms[r.PathValue("name")]
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "no such form")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, EditorForm{Name: f.Name, Content: string(f.Content())})
}

// Check checks a workflow file: against the published schema, then with the checks that
// dcdash runs when it loads the file. A file that dcdash can read has a diagram.
func (e *Editor) Check(name string, data []byte) EditorCheck {
	out := EditorCheck{Problems: []EditorProblem{}}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		msg := cleanYAMLError(err).Error()
		out.Problems = append(out.Problems, EditorProblem{Line: lineOf(msg), Message: linePrefix.ReplaceAllString(msg, ""), Source: "check"})
		return out
	}
	if len(root.Content) == 0 {
		out.Problems = append(out.Problems, EditorProblem{Line: 1, Message: "the file is empty", Source: "check"})
		return out
	}
	flagged := map[int]bool{}
	for _, p := range e.schemaProblems(&root) {
		flagged[p.Line] = true
		out.Problems = append(out.Problems, p)
	}
	d, errs := e.svc.CheckContent(name, data)
	for _, err := range errs {
		for _, msg := range flatten(err, name+".yaml: ") {
			p := EditorProblem{Line: lineOf(msg), Message: linePrefix.ReplaceAllString(msg, ""), Source: "check"}
			// The schema already marks this line; the checks would mostly say the same.
			if len(flagged) > 0 && flagged[p.Line] {
				continue
			}
			out.Problems = append(out.Problems, p)
		}
	}
	if d != nil {
		diagram := d.Diagram()
		out.Diagram = &diagram
	}
	out.Problems = dedupe(out.Problems)
	if len(out.Problems) > maxEditorProblems {
		out.Problems = out.Problems[:maxEditorProblems]
	}
	out.Valid = len(out.Problems) == 0
	return out
}

// schemaProblems validates the file against the published schema.
func (e *Editor) schemaProblems(root *yaml.Node) []EditorProblem {
	var v any
	if err := root.Decode(&v); err != nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		// YAML that isn't JSON (e.g. keys that aren't strings); the parser reports it.
		return nil
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	err = e.schema.Validate(inst)
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	printer := message.NewPrinter(language.English)
	var out []EditorProblem
	var walk func(ve *jsonschema.ValidationError)
	walk = func(ve *jsonschema.ValidationError) {
		if len(ve.Causes) > 0 {
			for _, c := range ve.Causes {
				walk(c)
			}
			return
		}
		msg := ve.ErrorKind.LocalizedString(printer)
		if loc := ve.InstanceLocation; len(loc) > 0 {
			msg = "/" + strings.Join(loc, "/") + ": " + msg
		}
		out = append(out, EditorProblem{Line: nodeLine(root, ve.InstanceLocation), Message: msg, Source: "schema"})
	}
	walk(ve)
	return out
}

// nodeLine returns the line of the value at a JSON pointer in a YAML document, or of the
// nearest parent that exists.
func nodeLine(root *yaml.Node, path []string) int {
	n := root
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	line := n.Line
	for _, seg := range path {
		var next *yaml.Node
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == seg {
					next = n.Content[i+1]
					line = n.Content[i].Line
					break
				}
			}
		case yaml.SequenceNode:
			if i, err := strconv.Atoi(seg); err == nil && i >= 0 && i < len(n.Content) {
				next = n.Content[i]
				line = next.Line
			}
		}
		if next == nil {
			return line
		}
		n = next
	}
	return line
}

var (
	lineNumber = regexp.MustCompile(`\bline (\d+)`)
	// linePrefix is the line at the start of the YAML parser's messages.
	linePrefix = regexp.MustCompile(`^line \d+: `)
)

// lineOf returns the first line number a message names, or 0.
func lineOf(msg string) int {
	if m := lineNumber.FindStringSubmatch(msg); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// flatten returns the messages of the single problems in an error built with
// errors.Join and fmt.Errorf("...: %w"), without the prefix of the file name.
func flatten(err error, filePrefix string) []string {
	var out []string
	var walk func(err error, prefix string)
	walk = func(err error, prefix string) {
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			for _, e := range j.Unwrap() {
				walk(e, prefix)
			}
			return
		}
		msg := err.Error()
		if u := errors.Unwrap(err); u != nil {
			if _, joined := u.(interface{ Unwrap() []error }); joined && strings.HasSuffix(msg, u.Error()) {
				outer := strings.TrimSuffix(msg, u.Error())
				if outer == filePrefix {
					outer = ""
				}
				walk(u, prefix+outer)
				return
			}
		}
		out = append(out, strings.TrimPrefix(prefix+msg, filePrefix))
	}
	walk(err, "")
	return out
}

func dedupe(ps []EditorProblem) []EditorProblem {
	seen := map[string]bool{}
	out := ps[:0]
	for _, p := range ps {
		k := fmt.Sprint(p.Line, "\x00", p.Message)
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b EditorProblem) int { return a.Line - b.Line })
	return out
}

// Catalog returns what the dialogs of the editor offer.
func (e *Editor) Catalog() EditorCatalog {
	out := EditorCatalog{Actions: []EditorAction{}, Forms: []string{}, Roles: []string{}, Webhooks: e.svc.cfg.WebhookNames(),
		Workflows: []string{}, Slots: Slots, Sources: e.svc.sources}
	var specs []action.Spec
	switch c := e.svc.actions.(type) {
	case action.Specs:
		specs = slices.Clone(c)
		action.SortSpecs(specs)
	case interface{ Specs() []action.Spec }:
		specs = c.Specs()
	}
	for _, s := range specs {
		out.Actions = append(out.Actions, EditorAction{ID: s.ID, Description: s.Description, Idempotent: s.Idempotent, Undo: s.Undo,
			Input: fieldsOf(s.Input, s.Secrets), Output: fieldsOf(s.Output, nil)})
	}
	forms, _ := form.Load(e.svc.cfg.FormsDir)
	for name := range forms {
		out.Forms = append(out.Forms, name)
	}
	slices.Sort(out.Forms)
	out.Roles = append(out.Roles, e.svc.roles...)
	out.Roles = slices.DeleteFunc(out.Roles, func(r string) bool { return r == rbac.RootRole })
	for _, d := range e.svc.Definitions() {
		out.Workflows = append(out.Workflows, d.Name)
	}
	if out.Sources == nil {
		out.Sources = []formsource.Spec{}
	}
	if out.Webhooks == nil {
		out.Webhooks = []string{}
	}
	return out
}

var timeType = reflect.TypeFor[time.Time]()

// fieldsOf describes the JSON fields of an action's input or output type.
func fieldsOf(v any, secrets []string) []EditorField {
	out := []EditorField{}
	if v == nil {
		return out
	}
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return out
	}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for f := range t.Fields() {
			name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			switch {
			case name == "-" || !f.IsExported() && !f.Anonymous:
				continue
			case f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct:
				walk(f.Type)
				continue
			case name == "":
				name = f.Name
			}
			optional := strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero") || f.Type.Kind() == reflect.Pointer
			out = append(out, EditorField{Name: name, Type: jsonType(f.Type), Optional: optional, Secret: slices.Contains(secrets, name)})
		}
	}
	walk(t)
	return out
}

func jsonType(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == timeType {
		return "string"
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array"
	}
	return "object"
}

// CheckContent reads a workflow file as dcdash would load it under name, without loading
// it: the parser, then the forms, data sources, actions, run_as, webhooks and called
// workflows. It returns the definition if the parser accepted the file, and the problems.
func (s *Service) CheckContent(name string, data []byte) (*Definition, []error) {
	d, err := Parse(name, data)
	if err != nil {
		return nil, []error{err}
	}
	d.File = name + ".yaml"
	one := []*Definition{d}
	var errs []error
	// Broken form files are reported where they are loaded; only valid ones count here.
	forms, _ := form.Load(s.cfg.FormsDir)
	if _, e := CheckForms(one, forms); len(e) > 0 {
		errs = append(errs, e...)
	} else {
		_, e = CheckSources(one, s.sources)
		errs = append(errs, e...)
	}
	_, e := CheckActions(one, s.actions)
	errs = append(errs, e...)
	if s.roles != nil {
		_, e = CheckRunAs(one, s.roles)
		errs = append(errs, e...)
	}
	_, e = CheckWebhooks(one, s.cfg.WebhookNames())
	errs = append(errs, e...)
	defs := []*Definition{d}
	for _, o := range s.Definitions() {
		if o.Name != name {
			defs = append(defs, o)
		}
	}
	_, e = CheckCalls(defs, false)
	for _, err := range e {
		if strings.HasPrefix(err.Error(), d.File+": ") {
			errs = append(errs, err)
		}
	}
	return d, errs
}
