// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

// TestPublishedSchema keeps docs/workflow.schema.json in step with the format: the test
// workflows are valid, and a field that isn't allowed on an element type is rejected.
func TestPublishedSchema(t *testing.T) {
	c := jsonschema.NewCompiler()
	c.UseLoader(noLoader{})
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "workflow.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddResource("workflow.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile("workflow.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	asJSON := func(t *testing.T, src []byte) any {
		t.Helper()
		var v any
		if err := yaml.Unmarshal(src, &v); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	files, err := Files("testdata")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	triggers := map[string]string{"scheduled": wfScheduled, "hooked": wfHooked, "hooked-all": wfHookedAll, "on-record": wfOnRecord, "looper": wfLooper}
	for _, f := range append(files, "minimal", "scheduled", "hooked", "hooked-all", "on-record", "looper") {
		src := []byte(minimal)
		if s, ok := triggers[f]; ok {
			src = []byte(s)
		} else if f != "minimal" {
			if src, err = os.ReadFile(f); err != nil { // #nosec G304 -- test data
				t.Fatal(err)
			}
		}
		if err := schema.Validate(asJSON(t, src)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	for name, src := range map[string]string{
		"field of another type": "title: T\nelements:\n  - {id: a, type: endEvent, action: dns.record.create}\n",
		"unknown type":          "title: T\nelements:\n  - {id: a, type: task}\n",
		"poll on a timer":       "title: T\nelements:\n  - {id: a, type: intermediateTimerEvent, wait: 1m, poll: {until: x, every: 1m, timeout: 1m}, next: b}\n",
		"poll without timeout":  "title: T\nelements:\n  - {id: a, type: serviceTask, action: a.b.c, poll: {until: x, every: 1m}, next: b}\n",
		"bad duration":          "title: T\nelements:\n  - {id: a, type: intermediateTimerEvent, wait: soon, next: b}\n",
		"title without en":      "title: {de: T}\nelements:\n  - {id: a, type: endEvent}\n",
		"unknown slot":          "title: T\nui: [{slot: nope, label: L}]\nelements:\n  - {id: a, type: endEvent}\n",
		"schedule and webhook":  "title: T\ntriggers: [{schedule: '@daily', webhook: x}]\nelements:\n  - {id: a, type: endEvent}\n",
		"webhook with overlap":  "title: T\ntriggers: [{webhook: x, overlap: true}]\nelements:\n  - {id: a, type: endEvent}\n",
		"event and webhook":     "title: T\ntriggers: [{event: dns.record.create, webhook: x}]\nelements:\n  - {id: a, type: endEvent}\n",
		"bad event":             "title: T\ntriggers: [{event: 'dns.*.create'}]\nelements:\n  - {id: a, type: endEvent}\n",
	} {
		if err := schema.Validate(asJSON(t, []byte(src))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
