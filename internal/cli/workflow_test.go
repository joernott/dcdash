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
	if err == nil || err.Error() != "2 invalid workflow files" ||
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
