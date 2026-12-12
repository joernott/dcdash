// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseTestdata(t *testing.T) {
	d, err := LoadFile(filepath.Join("testdata", "onboard-hardware.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "onboard-hardware" || len(d.Hash) != 64 || d.ModTime.IsZero() {
		t.Errorf("name %q, hash %q, mtime %v", d.Name, d.Hash, d.ModTime)
	}
	if d.Title.In("de") != "Neue Hardware anbinden" || d.Description.In("de") != "Connects a device to its VLAN and firewall aliases" {
		t.Errorf("title %v, description %v", d.Title, d.Description)
	}
	if d.InputSchema() == nil {
		t.Error("input schema not compiled")
	}
	if u, ok := d.UIFor("switches.port.actions"); !ok || u.Icon != "add" || u.Label.In("de") != "Gerät anbinden" {
		t.Errorf("ui %+v", d.UI)
	}
	e, ok := d.Element("by-purpose")
	if !ok || e.Line != 36 || len(e.Flows) != 2 || !e.Flows[1].Default {
		t.Errorf("by-purpose: %+v", e)
	}
	if e, _ := d.Element("wait-link"); e.Poll == nil || e.Poll.Every.D() != 10*time.Second || e.Poll.Timeout.D() != 5*time.Minute {
		t.Errorf("wait-link: %+v", e)
	}
	if e, _ := d.Element("camera-vlan"); e.Input["accessVlan"] != 40 || e.Compensation != "reset-port" {
		t.Errorf("camera-vlan: %+v", e)
	}

	j, err := LoadFile(filepath.Join("testdata", "parallel.json"))
	if err != nil {
		t.Fatal(err)
	}
	if j.Title.In("de") != "Parallel DNS and DHCP" || j.InputSchema() != nil {
		t.Errorf("parallel: title %v", j.Title)
	}
	if e, _ := j.Element("fork"); len(e.Next) != 2 || e.Line != 5 {
		t.Errorf("fork: %+v", e)
	}
}

// minimal is the smallest valid workflow.
const minimal = `title: T
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
`

func TestParseMinimal(t *testing.T) {
	d, err := Parse("minimal", []byte(minimal))
	if err != nil {
		t.Fatal(err)
	}
	same, _ := Parse("minimal", []byte(minimal))
	other, _ := Parse("minimal", []byte(minimal+"\n"))
	if d.Hash != same.Hash || d.Hash == other.Hash {
		t.Error("the hash must identify the content")
	}
}

func TestParseErrors(t *testing.T) {
	// elements builds a workflow around the given elements.
	elements := func(s string) string { return "title: T\nelements:\n" + s }
	start := "  - {id: start, type: startEvent, next: a}\n"
	end := "  - {id: end, type: endEvent}\n"
	tests := []struct {
		name, name2, src, want string
	}{
		{"bad file name", "Bad_Name", minimal, "file name"},
		{"empty", "", "", "empty"},
		{"two documents", "", minimal + "---\ntitle: x\n", "one document"},
		{"unknown field", "", minimal + "owner: me\n", "field owner not found at the top level"},
		{"run_as root", "", minimal + "run_as: root\n", "run_as: root can't be used"},
		{"run_as with a user task", "", "title: T\nrun_as: ops\nelements:\n" + start +
			"  - {id: a, type: userTask, form: f, next: end}\n" + end, "can't have user tasks"},
		{"unknown element field", "", elements("  - {id: start, type: startEvent, nxt: end}\n" + end), "field nxt not found in an element"},
		{"no title", "", "elements:\n  - {id: start, type: startEvent, next: end}\n" + end, "title: required"},
		{"title language", "", strings.Replace(minimal, "title: T", "title: {fr: T}", 1), `unknown language "fr"`},
		{"title without en", "", strings.Replace(minimal, "title: T", "title: {de: T}", 1), "English text"},
		{"no elements", "", "title: T\n", "elements: required"},
		{"bad id", "", elements("  - {id: 1st, type: startEvent, next: end}\n" + end), "id: a letter"},
		{"duplicate id", "", elements(start + "  - {id: a, type: endEvent}\n  - {id: a, type: endEvent}\n"), `element "a" (line 5): id: used twice (line 4)`},
		{"unknown type", "", elements(start + "  - {id: a, type: task}\n"), `type: "task" is not one of`},
		{"field of another type", "", elements(start + "  - {id: a, type: endEvent, action: dns.record.create}\n"), "action: not allowed on a endEvent"},
		{"two next", "", elements("  - {id: start, type: startEvent, next: [a, end]}\n  - {id: a, type: endEvent}\n" + end), "use a parallelGateway"},
		{"no action", "", elements(start + "  - {id: a, type: serviceTask, next: end}\n" + end), "action: required"},
		{"bad action", "", elements(start + "  - {id: a, type: serviceTask, action: DNS, next: end}\n" + end), "action: required"},
		{"retries", "", elements(start + "  - {id: a, type: serviceTask, action: dns.record.create, retries: 11, next: end}\n" + end), "retries: 0 to 10"},
		{"user task without form", "", elements(start + "  - {id: a, type: userTask, next: end}\n" + end), "form: required"},
		{"bad form", "", elements(start + "  - {id: a, type: userTask, form: My Form, next: end}\n" + end), "not a form name"},
		{"gateway without flows", "", elements(start + "  - {id: a, type: exclusiveGateway}\n" + end), "flows: required"},
		{"flow without condition", "", elements(start + "  - {id: a, type: exclusiveGateway, flows: [{to: end}]}\n" + end), "flows[0].when: required"},
		{"default with condition", "", elements(start + "  - {id: a, type: exclusiveGateway, flows: [{to: end, when: x, default: true}]}\n" + end), "default flow has no condition"},
		{"two defaults", "", elements(start + "  - {id: a, type: exclusiveGateway, flows: [{to: end, default: true}, {to: end, default: true}]}\n" + end), "at most one default"},
		{"timer without wait", "", elements(start + "  - {id: a, type: intermediateTimerEvent, next: end}\n" + end), "wait: required"},
		{"timer with until", "", elements(start + "  - {id: a, type: intermediateTimerEvent, wait: 1m, until: x, next: end}\n" + end), "field until not found"},
		{"poll on a timer", "", elements(start + "  - {id: a, type: intermediateTimerEvent, wait: 1m, poll: {until: x, every: 1s, timeout: 1m}, next: end}\n" + end), "poll: not allowed on a intermediateTimerEvent"},
		{"poll without until", "", elements(start + "  - {id: a, type: serviceTask, action: test.port.get, poll: {every: 1s, timeout: 1m}, next: end}\n" + end), "poll.until: required"},
		{"poll too often", "", elements(start + "  - {id: a, type: serviceTask, action: test.port.get, poll: {until: result, every: 100ms, timeout: 1m}, next: end}\n" + end), "poll.every: required, at least 1s"},
		{"poll without timeout", "", elements(start + "  - {id: a, type: serviceTask, action: test.port.get, poll: {until: result, every: 1s}, next: end}\n" + end), "poll.timeout: required"},
		{"poll every > timeout", "", elements(start + "  - {id: a, type: serviceTask, action: test.port.get, poll: {until: result, every: 2m, timeout: 1m}, next: end}\n" + end), "longer than poll.timeout"},
		{"poll unknown name", "", elements(start + "  - {id: a, type: serviceTask, action: test.port.get, poll: {until: up, every: 1s, timeout: 1m}, next: end}\n" + end), "poll.until: expression \"up\": unknown name up"},
		{"wait too long", "", elements(start + "  - {id: a, type: intermediateTimerEvent, wait: 31d, next: end}\n" + end), "wait: required, at most 720h"},
		{"bad duration", "", elements(start + "  - {id: a, type: intermediateTimerEvent, wait: soon, next: end}\n" + end), `invalid duration "soon"`},
		{"boundary event kind", "", elements(start + "  - {id: a, type: userTask, form: f, next: end}\n  - {id: b, type: boundaryEvent, attached_to: a, event: signal, next: end}\n" + end), "event: error or timer"},
		{"boundary timer without after", "", elements(start + "  - {id: a, type: userTask, form: f, next: end}\n  - {id: b, type: boundaryEvent, attached_to: a, event: timer, next: end}\n" + end), "after: required"},
		{"boundary error with after", "", elements(start + "  - {id: a, type: userTask, form: f, next: end}\n  - {id: b, type: boundaryEvent, attached_to: a, event: error, after: 1m, next: end}\n" + end), "after: only for timer"},
		{"boundary on gateway", "", elements(start + "  - {id: a, type: parallelGateway, next: end}\n  - {id: b, type: boundaryEvent, attached_to: a, event: error, next: end}\n" + end), "is a parallelGateway, not a task"},
		{"boundary unknown task", "", elements(start + "  - {id: a, type: parallelGateway, next: end}\n  - {id: b, type: boundaryEvent, attached_to: x, event: error, next: end}\n" + end), `attached_to: "x": no such element`},
		{"throw without compensate", "", elements(start + "  - {id: a, type: intermediateThrowEvent, next: end}\n" + end), "compensate: required"},
		{"call without workflow", "", elements(start + "  - {id: a, type: callActivity, next: end}\n" + end), "workflow: required"},
		{"unknown target", "", elements(start + end), `"a": no such element`},
		{"flow into start", "", elements(start + "  - {id: a, type: parallelGateway, next: start}\n" + end), "a startEvent has no incoming flow"},
		{"two starts", "", elements(start + "  - {id: a, type: startEvent, next: end}\n" + end), "only one startEvent"},
		{"no start", "", elements("  - {id: a, type: parallelGateway, next: end}\n" + end), "a startEvent is required"},
		{"no end", "", elements(start + "  - {id: a, type: parallelGateway, next: a}\n"), "an endEvent is required"},
		{"missing next", "", elements(start + "  - {id: a, type: serviceTask, action: dns.record.create}\n" + end), `element "a" (line 4): next: required`},
		{"unreachable", "", elements("  - {id: start, type: startEvent, next: end}\n  - {id: a, type: parallelGateway, next: end}\n" + end), `element "a" (line 4): not reachable`},
		{"endless loop", "", elements(start + "  - {id: a, type: parallelGateway, next: b}\n  - {id: b, type: parallelGateway, next: a}\n" + end), `element "a" (line 4): no path to an end event`},
		{"compensation not a task", "", elements(start + "  - {id: a, type: serviceTask, action: dns.record.create, compensation: end, next: end}\n" + end), "must be a serviceTask"},
		{"compensation in the flow", "", elements(start + "  - {id: a, type: serviceTask, action: dns.record.create, compensation: b, next: b}\n  - {id: b, type: serviceTask, action: dns.record.delete, next: end}\n" + end), "a compensation task has no incoming"},
		{"self compensation", "", elements(start + "  - {id: a, type: serviceTask, action: dns.record.create, compensation: a, next: end}\n" + end), "can't compensate itself"},
		{"throw for task without compensation", "", elements(start + "  - {id: a, type: intermediateThrowEvent, compensate: true, task: end, next: end}\n" + end), "is not a serviceTask"},
		{"input not an object", "", strings.Replace(minimal, "title: T", "title: T\ninput: {type: string}", 1), "type: object"},
		{"bad input schema", "", strings.Replace(minimal, "title: T", "title: T\ninput: {type: object, properties: {a: {type: nothing}}}", 1), "input:"},
		{"input schema reference", "", strings.Replace(minimal, "title: T", "title: T\ninput: {type: object, properties: {a: {$ref: 'file:///etc/passwd'}}}", 1), "references to other files or URLs are not allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := "wf"
			if tt.name2 != "" {
				name = tt.name2
			}
			_, err := Parse(name, []byte(tt.src))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseReportsAllProblems(t *testing.T) {
	src := "title: T\nelements:\n  - {id: start, type: startEvent, next: end}\n" +
		"  - {id: a, type: serviceTask, retries: 20, next: end}\n  - {id: end, type: endEvent}\n"
	_, err := Parse("wf", []byte(src))
	if err == nil || !strings.Contains(err.Error(), "action: required") || !strings.Contains(err.Error(), "retries: 0 to 10") {
		t.Errorf("got %v", err)
	}
}

func TestParseFileTooLarge(t *testing.T) {
	big := minimal + "# " + strings.Repeat("x", maxFileSize) + "\n"
	path := filepath.Join(t.TempDir(), "big.yaml")
	if err := os.WriteFile(path, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("got %v", err)
	}
}
