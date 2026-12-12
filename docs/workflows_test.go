// SPDX-License-Identifier: GPL-3.0-or-later

package docs

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/directories"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/firewalls"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/proxmox"
	"github.com/joernott/dcdash/internal/switches"
	"github.com/joernott/dcdash/internal/workflow"
)

func actionSpecs() action.Specs {
	var specs action.Specs
	for _, s := range [][]action.Spec{dns.ActionSpecs(), dhcp.ActionSpecs(), switches.ActionSpecs(),
		firewalls.ActionSpecs(), netbox.ActionSpecs(), proxmox.ActionSpecs(), directories.ActionSpecs()} {
		specs = append(specs, s...)
	}
	return specs
}

// inputFields returns the JSON names of the top-level fields of an input type.
func inputFields(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case f.Anonymous && name == "":
			out = append(out, inputFields(f.Type)...)
		case name != "-" && name != "" && f.IsExported():
			out = append(out, name)
		}
	}
	return out
}

var actionHeading = regexp.MustCompile("(?m)^\\*\\*`([a-z.]+)`\\*\\* — ")

// TestWorkflowReference keeps docs/workflows.md complete: every action is described with
// all of its input fields, and the example is a valid workflow.
func TestWorkflowReference(t *testing.T) {
	data, err := os.ReadFile("workflows.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	sections := map[string]string{}
	matches := actionHeading.FindAllStringSubmatchIndex(doc, -1)
	for i, m := range matches {
		end := len(doc)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		if h := strings.Index(doc[m[1]:end], "\n#"); h >= 0 {
			end = m[1] + h
		}
		sections[doc[m[2]:m[3]]] = doc[m[0]:end]
	}
	specs := actionSpecs()
	for _, s := range specs {
		sec, ok := sections[s.ID]
		if !ok {
			t.Errorf("%s: not described", s.ID)
			continue
		}
		for _, f := range inputFields(reflect.TypeOf(s.Input)) {
			if !strings.Contains(sec, "`"+f+"`") {
				t.Errorf("%s: input field %s not described", s.ID, f)
			}
		}
		if s.Undo != "" && s.Undo != s.ID && !strings.Contains(sec, "`"+s.Undo+"`") {
			t.Errorf("%s: undo action %s not named", s.ID, s.Undo)
		}
		if idem := strings.Contains(sec, "Idempotent"); idem != s.Idempotent {
			t.Errorf("%s: idempotent is %v, the reference says %v", s.ID, s.Idempotent, idem)
		}
	}
	for id := range sections {
		if _, ok := specs.Spec(id); !ok {
			t.Errorf("%s: described, but there is no such action", id)
		}
	}

	// The example at the end.
	i := strings.LastIndex(doc, "```yaml\n# /etc/dcdash/workflows/")
	if i < 0 {
		t.Fatal("example not found")
	}
	src := doc[i+len("```yaml\n"):]
	src = src[:strings.Index(src, "```")]
	d, err := workflow.Parse("new-server", []byte(src))
	if err != nil {
		t.Fatalf("example: %v", err)
	}
	if _, errs := workflow.CheckActions([]*workflow.Definition{d}, specs); len(errs) > 0 {
		t.Errorf("example: %v", errs)
	}
}
