// SPDX-License-Identifier: GPL-3.0-or-later

package form

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The cases of the rules dcdash implements itself, shared with the browser (web/src/forms).
func TestCustomRules(t *testing.T) {
	data, err := os.ReadFile("testdata/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Rule  string `json:"rule"`
		Value string `json:"value"`
		Valid bool   `json:"valid"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := SharedRules[c.Rule](c.Value); got != c.Valid {
			t.Errorf("%s(%q) = %v, want %v", c.Rule, c.Value, got, c.Valid)
		}
	}

	// Through a form, as the browser runs them in DcForm.spec.ts: an empty optional field is
	// not checked, in both.
	var src strings.Builder
	src.WriteString("elements:\n")
	for _, r := range slices.Sorted(maps.Keys(SharedRules)) {
		rule := r
		if r == "vmid" {
			rule = "\"vmid:mac\"" // the cluster field; without data sources only the number is checked
		}
		fmt.Fprintf(&src, "  %s: {type: text, rules: [%s]}\n", r, rule)
	}
	f, err := Parse("rules", []byte(src.String()))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		_, err := f.Validate(context.Background(), map[string]any{c.Rule: c.Value}, Options{})
		want := c.Valid || strings.TrimSpace(c.Value) == ""
		if got := err == nil; got != want {
			t.Errorf("form %s(%q): %v, want valid %v", c.Rule, c.Value, err, want)
		}
	}
}

const onboard = `
title: {en: Onboard hardware, de: Hardware anbinden}
elements:
  intro:
    type: static
    tag: h2
    content: {en: The device, de: Das Gerät}
  purpose:
    type: radiogroup
    label: {en: Purpose, de: Zweck}
    items: {server: {en: Server}, camera: {en: Camera, de: Kamera}}
    rules: [required]
  switch:
    type: select
    label: Switch
    items: {source: switches}
    rules: [required]
  port:
    type: select
    label: Port
    items: {source: switch.ports, params: {switch: switch}}
    conditions: [[switch, not_empty]]
  mac:
    type: text
    rules: [required, mac]
    columns: {container: 6}
  tier:
    type: select
    items:
      - {value: 1, label: Gold}
      - {value: 2, label: {en: Silver, de: Silber}}
    conditions: [[purpose, server], [purpose, in, [server]]]
  password:
    type: text
    input-type: password
    secret: true
    rules: ["regex:^[^:]{12,}$", "different:mac"]
  agree:
    type: checkbox
    text: I checked the cabling
    rules: [accepted]
`

func TestParse(t *testing.T) {
	f, err := Parse("onboard", []byte(onboard))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.Fields(), ","); got != "purpose,switch,port,mac,tier,password,agree" {
		t.Errorf("fields = %s", got)
	}
	if got := f.SecretFields(); len(got) != 1 || got[0] != "password" {
		t.Errorf("secret fields = %v", got)
	}
	port, _ := f.Element("port")
	if port.Items.Source != "switch.ports" || port.Items.Params["switch"] != "switch" || port.Line != 18 {
		t.Errorf("port = %+v (line %d)", port.Items, port.Line)
	}
	tier, _ := f.Element("tier")
	if tier.Conditions[0] != (Condition{"purpose", "=", "server"}) || tier.Conditions[1].Operator != "in" {
		t.Errorf("conditions = %+v", tier.Conditions)
	}
	pw, _ := f.Element("password")
	if r := pw.ParsedRules(); len(r) != 2 || r[0].Name != "regex" || r[0].Args[0] != "^[^:]{12,}$" || r[1].Args[0] != "mac" {
		t.Errorf("rules = %+v", r)
	}

	// The JSON keeps the order of the elements and has the options as lists.
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{
		`{"name":"onboard","title":{"de":"Hardware anbinden","en":"Onboard hardware"},"elements":{"intro":`,
		`"items":[{"value":"server","label":{"en":"Server"}},{"value":"camera","label":{"de":"Kamera","en":"Camera"}}]`,
		`"items":{"source":"switch.ports","params":{"switch":"switch"}},"conditions":[["switch","not_empty"]]`,
		`"conditions":[["purpose","=","server"],["purpose","in",["server"]]]`,
		`"items":[{"value":1,"label":{"en":"Gold"}}`,
		`"columns":{"container":6}`,
		`"text":{"en":"I checked the cabling"}`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("JSON misses %s:\n%s", want, s)
		}
	}
	if !strings.Contains(s, `"intro":{"type":"static","content":{"de":"Das Gerät","en":"The device"},"tag":"h2"}`) ||
		strings.Index(s, `"agree"`) < strings.Index(s, `"password"`) {
		t.Errorf("JSON order: %s", s)
	}
}

func TestParseErrors(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"empty", ``, "the file is empty"},
		{"no elements", `title: X`, "elements: required"},
		{"elements list", "elements: [a]", "elements: a mapping"},
		{"unknown top", "foo: 1\nelements: {a: {type: text}}", "field foo not found at the top level"},
		{"unknown field", "elements:\n  a: {type: text, size: 3}", `element "a" (line 2): unknown field size`},
		{"field for other type", "elements:\n  a: {type: text, items: {x: X}}", `element "a" (line 2): items: not allowed for text`},
		{"type", "elements:\n  a: {type: file}", "type: one of checkbox, checkboxgroup"},
		{"name", "elements:\n  A-b: {type: text}", "name: a lower-case letter"},
		{"twice", "elements:\n  a: {type: text}\n  a: {type: text}", ""},
		{"input type", "elements:\n  a: {type: text, input-type: color}", "input-type: one of text, email"},
		{"static content", "elements:\n  a: {type: static}", "content: required"},
		{"static tag", "elements:\n  a: {type: static, content: x, tag: div}", "tag: one of p, h1"},
		{"static rules", "elements:\n  a: {type: static, content: x, rules: [required]}", "rules: not allowed for static"},
		{"items missing", "elements:\n  a: {type: select}", "items: required for select"},
		{"items empty", "elements:\n  a: {type: select, items: []}", "items: at least one option"},
		{"items twice", "elements:\n  a: {type: select, items: [{value: 1, label: A}, {value: 1, label: B}]}", "the value 1 is used twice"},
		{"items label", "elements:\n  a: {type: select, items: [{value: 1}]}", "items[0].label: required"},
		{"source name", "elements:\n  a: {type: select, items: {source: Switches}}", "items.source: a name like"},
		{"source extra", "elements:\n  a: {type: select, items: {source: s, foo: 1}}", "field foo not found"},
		{"source param", "elements:\n  a: {type: select, items: {source: s, params: {x: b}}}", "items.params.x: b is not another field"},
		{"secret type", "elements:\n  a: {type: select, secret: true, items: {x: X}}", "secret: only text"},
		{"rule unknown", "elements:\n  a: {type: text, rules: [foo]}", "rules: foo: unknown rule"},
		{"rule args", "elements:\n  a: {type: text, rules: [min]}", "rules: min: needs 1 arguments"},
		{"rule number", "elements:\n  a: {type: text, rules: [\"max:x\"]}", "rules: max:x: x is not a number"},
		{"rule in", "elements:\n  a: {type: text, rules: [in]}", "rules: in: needs at least one value"},
		{"regex", "elements:\n  a: {type: text, rules: [\"regex:(\"]}", "invalid regular expression"},
		{"regex js", "elements:\n  a: {type: text, rules: [\"regex:(?i)abc\"]}", "use only syntax that Go and JavaScript share"},
		{"same", "elements:\n  a: {type: text, rules: [\"same:b\"]}", "rules: same: b is not another field"},
		{"condition op", "elements:\n  a: {type: text}\n  b: {type: text, conditions: [[a, '>', 1]]}", "conditions[0]: the operator is one of"},
		{"condition field", "elements:\n  a: {type: text, conditions: [[a, x]]}", "conditions[0]: a is not another field"},
		{"condition in", "elements:\n  a: {type: text}\n  b: {type: text, conditions: [[a, in, x]]}", "conditions[0]: in needs a list"},
		{"condition form", "elements:\n  a: {type: text, conditions: [a]}", "a condition is [field, value]"},
		{"columns", "elements:\n  a: {type: text, columns: 13}", "columns: sizes are 1 to 12"},
		{"columns key", "elements:\n  a: {type: text, columns: {xxl: 3}}", "columns: unknown key xxl"},
		{"hidden default", "elements:\n  a: {type: hidden}", "default: required for hidden"},
		{"text language", "elements:\n  a: {type: text, label: {fr: Nom}}", `label: unknown language "fr"`},
		{"text english", "elements:\n  a: {type: text, label: {de: Name}}", "label: the English text (en) is required"},
		{"two documents", "elements: {a: {type: text}}\n---\nelements: {}", "only one document"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse("f", []byte(c.src))
			if err == nil {
				t.Fatal("no error")
			}
			if c.want != "" && !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q, want %q", err, c.want)
			}
		})
	}
	if _, err := Parse("Bad_Name", []byte("elements: {a: {type: text}}")); err == nil {
		t.Error("a bad file name was accepted")
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.yaml", "elements: {x: {type: text}}")
	write("b.json", `{"elements": {"y": {"type": "toggle"}}}`)
	write("a.json", `{"elements": {"z": {"type": "text"}}}`)
	write("broken.yaml", "elements: [")
	write(".hidden.yaml", "x")
	write("notes.txt", "x")
	forms, errs := Load(dir)
	if len(forms) != 2 || forms["a"] == nil || forms["b"] == nil || len(errs) != 2 {
		t.Fatalf("forms %v, errors %v", forms, errs)
	}
	if forms["a"].File != filepath.Join(dir, "a.json") && forms["a"].File != filepath.Join(dir, "a.yaml") {
		t.Errorf("file %s", forms["a"].File)
	}
	if forms["a"].Hash == "" || len(forms["a"].Content()) == 0 {
		t.Error("no hash or content")
	}
	if forms, errs := Load(filepath.Join(dir, "missing")); len(forms) != 0 || errs != nil {
		t.Errorf("missing dir: %v %v", forms, errs)
	}
}
