// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/workflow/form"
)

const formsWorkflow = `
title: Ask
input:
  type: object
  required: [host]
  properties:
    host: {type: string}
    note: {type: string}
elements:
  - {id: start, type: startEvent, form: start, next: ask}
  - {id: ask, type: userTask, form: details, next: check}
  - id: check
    type: exclusiveGateway
    flows:
      - {when: 'size > 2 && input.host != ""', to: end}
      - {default: true, to: end}
  - {id: end, type: endEvent}
`

const plainWorkflow = "title: P\nelements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: endEvent}\n"

func parseForms(t *testing.T, srcs map[string]string) map[string]*form.Form {
	t.Helper()
	out := map[string]*form.Form{}
	for name, src := range srcs {
		f, err := form.Parse(name, []byte(src))
		if err != nil {
			t.Fatalf("form %s: %v", name, err)
		}
		out[name] = f
	}
	return out
}

func TestCheckForms(t *testing.T) {
	d, err := Parse("ask", []byte(formsWorkflow))
	if err != nil {
		t.Fatal(err)
	}
	fileHash := d.Hash
	forms := parseForms(t, map[string]string{
		"start":   "elements:\n  host: {type: text, rules: [required, hostname]}\n  note: {type: textarea}\n",
		"details": "elements:\n  size: {type: text, default: '${input.host == \"big\" ? 4 : 1}'}\n  info: {type: static, content: Hi}\n",
	})
	defs, errs := CheckForms([]*Definition{d}, forms)
	if len(defs) != 1 || len(errs) != 0 {
		t.Fatalf("defs %d, errors %v", len(defs), errs)
	}
	if f, ok := d.StartForm(); !ok || f.Name != "start" {
		t.Errorf("start form %v", f)
	}
	if _, ok := d.Form("details"); !ok {
		t.Error("no form details")
	}
	if d.Hash == fileHash || !bytes.HasPrefix(d.Content(), []byte(bundleMagic)) {
		t.Errorf("the version doesn't include the forms: %s", d.Content())
	}
	ev := d.defaults["ask"]["size"]
	if v, err := ev(Scope{Input: map[string]any{"host": "big"}}.Env()); err != nil || v != 4 {
		t.Errorf("default = %v, %v", v, err)
	}

	// The stored version is parsed again with its forms.
	v, err := ParseVersion("ask", d.Content())
	if err != nil || v.Hash != d.Hash {
		t.Fatalf("version: %v (hash %s, want %s)", err, v.Hash, d.Hash)
	}
	if f, ok := v.Form("details"); !ok || f.Fields()[0] != "size" {
		t.Errorf("version form %v", f)
	}
	if _, err := ParseVersion("ask", []byte(bundleMagic+"{")); err == nil {
		t.Error("a broken bundle was accepted")
	}
	// A workflow without forms keeps its file as version.
	plain, err := ParseVersion("plain", []byte(plainWorkflow))
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := CheckForms([]*Definition{plain}, nil); len(errs) != 0 || !bytes.Equal(plain.Content(), []byte(plainWorkflow)) {
		t.Errorf("plain: %v", errs)
	}
}

func TestCheckFormsErrors(t *testing.T) {
	start := "elements:\n  host: {type: text}\n  note: {type: textarea}\n"
	for _, c := range []struct {
		name  string
		forms map[string]string
		want  string
	}{
		{"missing", map[string]string{"start": start}, `ask: element "ask" (line 11): form: details doesn't exist or is invalid`},
		{"unknown name", map[string]string{"start": start, "details": "elements:\n  amount: {type: text}\n"},
			"unknown name size"},
		{"reserved", map[string]string{"start": start, "details": "elements:\n  size: {type: text}\n  input: {type: text}\n"},
			"form details: field input: input is reserved"},
		{"function", map[string]string{"start": start, "details": "elements:\n  size: {type: text}\n  len: {type: text}\n"},
			"field len: len is the name of a function"},
		{"not in schema", map[string]string{"start": start + "  other: {type: text}\n", "details": "elements:\n  size: {type: text}\n"},
			"form start: field other is not a property of the input schema"},
		{"required missing", map[string]string{"start": "elements:\n  note: {type: text}\n", "details": "elements:\n  size: {type: text}\n"},
			"form start: the required start variables host have no field"},
		{"start template", map[string]string{"start": "elements:\n  host: {type: text, default: '${starter.name}'}\n", "details": "elements:\n  size: {type: text}\n"},
			"form start: host: default: a start form can't use expressions"},
		{"default", map[string]string{"start": start, "details": "elements:\n  size: {type: text, default: '${nope}'}\n"},
			`form details: size: default: expression "nope": unknown name nope`},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := Parse("ask", []byte(formsWorkflow))
			if err != nil {
				t.Fatal(err)
			}
			defs, errs := CheckForms([]*Definition{d}, parseForms(t, c.forms))
			if len(defs) != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), c.want) {
				t.Errorf("defs %d, errors %v, want %q", len(defs), errs, c.want)
			}
		})
	}
}

func TestCheckSources(t *testing.T) {
	specs := []formsource.Spec{{Name: "switches"}, {Name: "switch.ports", Params: []string{"switch"}}}
	start := "elements:\n  host: {type: text}\n"
	for _, c := range []struct {
		name, details, want string
	}{
		{"ok", "elements:\n  sw: {type: select, items: {source: switches}}\n" +
			"  size: {type: select, items: {source: switch.ports, params: {switch: sw}}}\n", ""},
		{"unknown", "elements:\n  size: {type: select, items: {source: nope}}\n", "form details: size: the data source nope doesn't exist"},
		{"missing param", "elements:\n  size: {type: select, items: {source: switch.ports}}\n",
			"form details: size: switch.ports needs the parameters switch"},
		{"extra param", "elements:\n  sw: {type: text}\n  size: {type: select, items: {source: switches, params: {switch: sw}}}\n",
			"form details: size: switches has no parameters"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := Parse("ask", []byte(formsWorkflow))
			if err != nil {
				t.Fatal(err)
			}
			defs, errs := CheckForms([]*Definition{d}, parseForms(t, map[string]string{"start": start, "details": c.details}))
			if len(errs) != 0 {
				t.Fatal(errs)
			}
			defs, errs = CheckSources(defs, specs)
			switch {
			case c.want == "" && (len(defs) != 1 || len(errs) != 0):
				t.Errorf("defs %d, errors %v", len(defs), errs)
			case c.want != "" && (len(defs) != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), c.want)):
				t.Errorf("defs %d, errors %v, want %q", len(defs), errs, c.want)
			}
		})
	}
}
