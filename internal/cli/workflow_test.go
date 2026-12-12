// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testWorkflow = "title: T\nelements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: endEvent}\n"

const testCaller = "title: C\nelements:\n  - {id: start, type: startEvent, next: c}\n" +
	"  - {id: c, type: callActivity, workflow: base, next: end}\n  - {id: end, type: endEvent}\n"

func TestWorkflowValidate(t *testing.T) {
	dir := t.TempDir()
	wf := filepath.Join(dir, "workflows")
	if err := os.Mkdir(wf, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"base.yaml": testWorkflow, "caller.yaml": testCaller} {
		if err := os.WriteFile(filepath.Join(wf, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(dir, "config.yaml")
	cfg := "server:\n  tls: {mode: none}\nsecurity:\n  encryption_key: \"MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\"\n" +
		"workflows:\n  dir: " + filepath.ToSlash(wf) + "\n"
	if err := os.WriteFile(config, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	// The directory of the configuration.
	out, errOut, err := run(t, "-c", config, "workflow", "validate")
	if err != nil || strings.Count(out, "is valid") != 2 || errOut != "" {
		t.Errorf("configured directory: %q, %q, %v", out, errOut, err)
	}

	// A single file whose called workflow isn't given: a warning.
	out, errOut, err = run(t, "workflow", "validate", filepath.Join(wf, "caller.yaml"))
	if err != nil || !strings.Contains(out, `workflow "caller" with 3 elements is valid`) || !strings.Contains(errOut, "Warning:") {
		t.Errorf("single file: %q, %q, %v", out, errOut, err)
	}

	// In a directory, the missing workflow is an error; so is an invalid file.
	if err := os.Remove(filepath.Join(wf, "base.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wf, "bad.yaml"), []byte("title: T\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, err = run(t, "workflow", "validate", wf)
	if err == nil || err.Error() != "2 invalid workflow or form files" ||
		!strings.Contains(errOut, "bad.yaml: elements: required") || !strings.Contains(errOut, "calls the workflow base") {
		t.Errorf("directory: %q, %v", errOut, err)
	}

	// An action that no module offers.
	task := filepath.Join(dir, "task.yaml")
	src := "title: T\nelements:\n  - {id: start, type: startEvent, next: t}\n" +
		"  - {id: t, type: serviceTask, action: test.nothing.do, next: end}\n  - {id: end, type: endEvent}\n"
	if err := os.WriteFile(task, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errOut, err := run(t, "workflow", "validate", task); err == nil || !strings.Contains(errOut, "action: test.nothing.do doesn't exist") {
		t.Errorf("unknown action: %q, %v", errOut, err)
	}

	// An empty directory, and a path that doesn't exist.
	empty := t.TempDir()
	if out, _, err := run(t, "workflow", "validate", empty); err != nil || !strings.Contains(out, "no workflow files found") {
		t.Errorf("empty: %q, %v", out, err)
	}
	if _, _, err := run(t, "workflow", "validate", filepath.Join(empty, "none")); err == nil {
		t.Error("missing path accepted")
	}
}

// TestActionSpecs checks the actions of all modules: unique IDs, and undo actions that exist
// and can run again (an interrupted compensation is repeated).
func TestActionSpecs(t *testing.T) {
	specs := actionSpecs()
	seen := map[string]bool{}
	for _, s := range specs {
		if seen[s.ID] {
			t.Errorf("%s: duplicate", s.ID)
		}
		seen[s.ID] = true
		if s.Undo == "" {
			continue
		}
		if u, ok := specs.Spec(s.Undo); !ok || !u.Idempotent {
			t.Errorf("%s: undo %s missing or not idempotent", s.ID, s.Undo)
		}
	}
	if len(specs) < 14 {
		t.Errorf("only %d actions", len(specs))
	}
}

func TestWorkflowValidateForms(t *testing.T) {
	dir := t.TempDir()
	wf, forms := filepath.Join(dir, "workflows"), filepath.Join(dir, "forms")
	for _, d := range []string{wf, forms} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(wf, "ask.yaml"), "title: T\nelements:\n  - {id: start, type: startEvent, form: start, next: ask}\n"+
		"  - {id: ask, type: userTask, form: details, next: check}\n"+
		"  - {id: check, type: exclusiveGateway, flows: [{when: 'size > 2', to: end}, {default: true, to: end}]}\n"+
		"  - {id: end, type: endEvent}\n")
	write(filepath.Join(forms, "start.yaml"), "elements:\n  name: {type: text, rules: [required]}\n")
	write(filepath.Join(forms, "details.yaml"), "elements:\n  size: {type: text, input-type: number}\n  note: {type: static, content: Hi}\n")
	config := filepath.Join(dir, "config.yaml")
	write(config, "server:\n  tls: {mode: none}\nsecurity:\n  encryption_key: \"MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\"\n"+
		"workflows:\n  dir: "+filepath.ToSlash(wf)+"\n  forms_dir: "+filepath.ToSlash(forms)+"\n")

	out, errOut, err := run(t, "-c", config, "workflow", "validate")
	if err != nil || errOut != "" || !strings.Contains(out, `form "details" with 1 fields is valid`) ||
		!strings.Contains(out, `workflow "ask" with 4 elements is valid`) {
		t.Errorf("configured directories: %q, %q, %v", out, errOut, err)
	}

	// Without the forms, the workflow is checked alone, with a warning.
	out, errOut, err = run(t, "workflow", "validate", wf)
	if err != nil || !strings.Contains(errOut, "Warning: forms not checked") || !strings.Contains(out, `workflow "ask"`) {
		t.Errorf("without forms: %q, %q, %v", out, errOut, err)
	}

	// The expressions may only use the fields of the forms; an invalid form is an error.
	write(filepath.Join(forms, "details.yaml"), "elements:\n  amount: {type: text}\n")
	write(filepath.Join(forms, "broken.yaml"), "elements:\n  x: {type: file}\n")
	_, errOut, err = run(t, "workflow", "validate", "--forms", forms, wf)
	if err == nil || !strings.Contains(errOut, "broken.yaml: element \"x\" (line 2): type: one of") ||
		!strings.Contains(errOut, "unknown name size") {
		t.Errorf("invalid: %q, %v", errOut, err)
	}
}

// The shipped workflows and forms (task 26.2), which the packages install, are valid with the
// actions and data sources of all modules.
func TestShippedWorkflowsValid(t *testing.T) {
	out, errOut, err := run(t, "workflow", "validate", "--forms", filepath.Join("..", "..", "configs", "forms"),
		filepath.Join("..", "..", "configs", "workflows"))
	if err != nil || !strings.Contains(out, `workflow "create-guest"`) {
		t.Errorf("%v: %s %s", err, out, errOut)
	}
}

// TestExampleWorkflowsValid checks the example workflows of configs/examples (task 26.3)
// with the actions and data sources of all modules.
func TestExampleWorkflowsValid(t *testing.T) {
	dir := filepath.Join("..", "..", "configs", "examples")
	out, errOut, err := run(t, "workflow", "validate", "--forms", filepath.Join(dir, "forms"), filepath.Join(dir, "workflows"))
	for _, name := range []string{"delete-guest", "new-project", "onboard-hardware"} {
		if err != nil || !strings.Contains(out, `workflow "`+name+`"`) {
			t.Errorf("%s: %v: %s %s", name, err, out, errOut)
		}
	}
}
