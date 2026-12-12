// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/status"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// caller is a workflow that calls the workflow callee.
func caller(callee string) string {
	return "title: T\nelements:\n  - {id: start, type: startEvent, next: c}\n" +
		"  - {id: c, type: callActivity, workflow: " + callee + ", next: end}\n  - {id: end, type: endEvent}\n"
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a.yaml":        minimal,
		"b.json":        `{"title": "B", "elements": [{"id": "start", "type": "startEvent", "next": "end"}, {"id": "end", "type": "endEvent"}]}`,
		"a.json":        `{"title": "A again", "elements": [{"id": "start", "type": "startEvent", "next": "end"}, {"id": "end", "type": "endEvent"}]}`,
		"broken.yaml":   "title: [\n",
		"calls-a.yaml":  caller("a"),
		"calls-x.yaml":  caller("x"),
		"calls-cx.yaml": caller("calls-x"),
		".hidden.yaml":  "not read",
		"notes.txt":     "not read",
		"sub/c.yaml":    minimal,
	})
	defs, errs := Load(dir, filepath.Join(dir, "forms"), action.Specs{}, nil)
	var names []string
	for _, d := range defs {
		names = append(names, d.Name)
	}
	if strings.Join(names, ",") != "a,b,calls-a" {
		t.Errorf("loaded %v", names)
	}
	msgs := errors.Join(errs...).Error()
	for _, want := range []string{
		"a.yaml: the workflow \"a\" is already defined by", // a.json comes first
		"broken.yaml: ",
		"calls-x.yaml: calls the workflow x,",
		"calls-cx.yaml: calls the workflow calls-x,",
	} {
		if !strings.Contains(msgs, want) {
			t.Errorf("errors %q lack %q", msgs, want)
		}
	}
	if len(errs) != 4 {
		t.Errorf("%d errors: %v", len(errs), msgs)
	}
}

func TestLoadMissingDirectory(t *testing.T) {
	defs, errs := Load(filepath.Join(t.TempDir(), "none"), "", action.Specs{}, nil)
	if defs != nil || errs != nil {
		t.Errorf("got %v, %v", defs, errs)
	}
}

func TestCheckCallsWithoutDrop(t *testing.T) {
	d, err := Parse("calls-x", []byte(caller("x")))
	if err != nil {
		t.Fatal(err)
	}
	defs, errs := CheckCalls([]*Definition{d}, false)
	if len(defs) != 1 || len(errs) != 1 {
		t.Errorf("got %d definitions, %v", len(defs), errs)
	}
}

func TestService(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.yaml": minimal})
	s := New(config.Workflows{Dir: dir}, action.Specs{}, nil, nil, zerolog.Nop())
	if d, ok := s.Get("a"); !ok || d.Title.In("en") != "T" {
		t.Fatalf("a: %v %v", d, ok)
	}
	if _, ok := s.Get("b"); ok {
		t.Error("b exists")
	}
	check := s.StatusChecks()[0]
	if check.Name != "workflows" || check.Kind != "system" {
		t.Errorf("check %+v", check)
	}
	det, err := check.Detail(context.Background())
	if err != nil || det.Code != "workflows.loaded" || det.Params["count"] != "1" {
		t.Errorf("detail %+v, %v", det, err)
	}

	// A reload picks up changed and invalid files; the old version stays with its holders.
	old, _ := s.Get("a")
	writeFiles(t, dir, map[string]string{"a.yaml": strings.Replace(minimal, "title: T", "title: T2", 1), "b.yaml": "x: 1\n"})
	s.Reload()
	if d, _ := s.Get("a"); d.Title.In("en") != "T2" || d.Hash == old.Hash || old.Title.In("en") != "T" {
		t.Errorf("reloaded %v, old %v", d.Title, old.Title)
	}
	if len(s.Definitions()) != 1 || len(s.Errors()) != 1 {
		t.Errorf("definitions %d, errors %v", len(s.Definitions()), s.Errors())
	}
	_, err = check.Detail(context.Background())
	var se *status.Error
	if !errors.As(err, &se) || se.Code != "workflows.invalid" || se.Params["count"] != "1" || !strings.Contains(se.Params["first"], "b.yaml") {
		t.Errorf("invalid: %v", err)
	}
}

func TestServiceRunStops(t *testing.T) {
	s := New(config.Workflows{Dir: t.TempDir(), ReloadInterval: config.Duration(1)}, action.Specs{}, nil, nil, zerolog.Nop())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Run(ctx); err != nil {
		t.Error(err)
	}
}

func TestCheckActions(t *testing.T) {
	cat := action.Specs{
		{ID: "switch.port.get", Idempotent: true},
		{ID: "switch.port.configure"},
		{ID: "dns.record.create", Undo: "dns.record.delete"},
	}
	task := func(name, act, poll string) *Definition {
		t.Helper()
		next, throw := "end", ""
		if poll == "throw" {
			poll, next = "", "undo"
			throw = "  - {id: undo, type: intermediateThrowEvent, compensate: true, task: t, next: end}\n"
		}
		src := "title: T\nelements:\n  - {id: start, type: startEvent, next: t}\n" +
			"  - {id: t, type: serviceTask, action: " + act + poll + ", next: " + next + "}\n" + throw + "  - {id: end, type: endEvent}\n"
		d, err := Parse(name, []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		d.File = name + ".yaml"
		return d
	}
	poll := ", poll: {until: result.up, every: 1s, timeout: 1m}"
	defs, errs := CheckActions([]*Definition{
		task("ok", "switch.port.configure", ""),
		task("polled", "switch.port.get", poll),
		task("unknown", "switch.port.reboot", ""),
		task("not-idempotent", "switch.port.configure", poll),
		task("undoable", "dns.record.create", "throw"),
		task("no-undo", "switch.port.configure", "throw"),
	}, cat)
	if len(defs) != 3 || defs[0].Name != "ok" || defs[1].Name != "polled" || defs[2].Name != "undoable" {
		t.Errorf("kept %v", defs)
	}
	msgs := errors.Join(errs...).Error()
	for _, want := range []string{
		`unknown.yaml: element "t" (line 4): action: switch.port.reboot doesn't exist`,
		`not-idempotent.yaml: element "t" (line 4): poll: switch.port.configure can't be repeated safely`,
		`no-undo.yaml: element "undo" (line 5): task: t has no compensation task and switch.port.configure no undo action`,
	} {
		if !strings.Contains(msgs, want) {
			t.Errorf("errors %q lack %q", msgs, want)
		}
	}
}

// TestCheckRunAs checks that run_as names a configured role (task 27.1).
func TestCheckRunAs(t *testing.T) {
	ops, err := Parse("ops", []byte("title: T\nrun_as: ops\nelements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: endEvent}\n"))
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := Parse("plain", []byte(minimal))
	kept, errs := CheckRunAs([]*Definition{ops, plain}, []string{"root", "ops"})
	if len(kept) != 2 || len(errs) != 0 {
		t.Errorf("configured role: %d %v", len(kept), errs)
	}
	kept, errs = CheckRunAs([]*Definition{ops, plain}, []string{"root"})
	if len(kept) != 1 || kept[0] != plain || len(errs) != 1 || !strings.Contains(errs[0].Error(), `the role "ops" isn't configured`) {
		t.Errorf("unknown role: %d %v", len(kept), errs)
	}
}
