// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestShippedWorkflowsMatchSchema checks the shipped and example workflows against the
// published schema, as the workflow editor does when it opens them (task 28.8.3).
func TestShippedWorkflowsMatchSchema(t *testing.T) {
	e := newTestEditor(t)
	files, err := filepath.Glob("../../configs/workflows/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	examples, err := filepath.Glob("../../configs/examples/workflows/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, examples...)
	if len(files) < 4 {
		t.Fatalf("workflow files: %v", files)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var root yaml.Node
		if err := yaml.Unmarshal(data, &root); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, p := range e.schemaProblems(&root) {
			t.Errorf("%s:%d: %s", filepath.Base(f), p.Line, p.Message)
		}
	}
}
