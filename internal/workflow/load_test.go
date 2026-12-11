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
	defs, errs := Load(dir)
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
	defs, errs := Load(filepath.Join(t.TempDir(), "none"))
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
	s := New(config.Workflows{Dir: dir}, zerolog.Nop())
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
	s := New(config.Workflows{Dir: t.TempDir(), ReloadInterval: config.Duration(1)}, zerolog.Nop())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Run(ctx); err != nil {
		t.Error(err)
	}
}
