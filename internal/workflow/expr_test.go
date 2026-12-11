// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplitTemplate(t *testing.T) {
	tests := []struct {
		in   string
		want []templatePart
		err  string
	}{
		{in: "plain", want: []templatePart{{text: "plain"}}},
		{in: "${a}", want: []templatePart{{text: "a", expr: true}}},
		{in: "x-${ a + 1 }.y", want: []templatePart{{text: "x-"}, {text: "a + 1", expr: true}, {text: ".y"}}},
		{in: "$${a} ${b}", want: []templatePart{{text: "${a} "}, {text: "b", expr: true}}},
		{in: `${ {"k": "}"}.k }`, want: []templatePart{{text: `{"k": "}"}.k`, expr: true}}},
		{in: `${ 'a\'}' }`, want: []templatePart{{text: `'a\'}'`, expr: true}}},
		{in: "${a", err: "unterminated ${...}"},
		{in: `${ "a }`, err: "unterminated string"},
		{in: "${ }", err: "empty ${}"},
	}
	for _, tt := range tests {
		got, err := splitTemplate(tt.in)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%q: error %v, want %q", tt.in, err, tt.err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: %#v, %v", tt.in, got, err)
		}
	}
}

// exprWorkflow is a workflow without forms whose task "t" has the given input, output and
// gateway conditions.
func exprWorkflow(input, output, when string) string {
	return "title: T\nelements:\n  - {id: start, type: startEvent, next: t}\n" +
		"  - {id: t, type: serviceTask, action: test.thing.do, input: " + input + ", output: " + output + ", next: g}\n" +
		"  - {id: g, type: exclusiveGateway, flows: [{when: '" + when + "', to: end}, {default: true, to: end}]}\n" +
		"  - {id: end, type: endEvent}\n"
}

func TestExpressions(t *testing.T) {
	d, err := Parse("wf", []byte(exprWorkflow(
		`{vlan: "${input.vlan}", name: "host-${input.n}.${vars.zone}", tags: ["a", "${input.n * 2}"], fixed: 7, `+
			`nested: {list: "${input.list}", none: "${input.missing}"}, esc: "$${x}"}`,
		`{port: "${result.port}", text: "port ${result.port.name}", ip: "${cidrHost(result.prefix, 5)}"}`,
		`port.name == "1/1/5" && ip == "10.0.0.5"`)))
	if err != nil {
		t.Fatal(err)
	}
	env := Scope{
		Input: map[string]any{"vlan": 40, "n": 3, "list": []any{1, "b"}},
		Vars:  map[string]any{"zone": "example.org"},
	}.Env()
	task, _ := d.Element("t")
	in, err := task.EvalInput(env)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"vlan": 40, "name": "host-3.example.org", "tags": []any{"a", 6}, "fixed": 7,
		"nested": map[string]any{"list": []any{1, "b"}, "none": nil}, "esc": "${x}",
	}
	if !reflect.DeepEqual(in, want) {
		t.Errorf("input\n got %#v\nwant %#v", in, want)
	}

	out, err := task.EvalOutput(env, map[string]any{"port": map[string]any{"name": "1/1/5"}, "prefix": "10.0.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, map[string]any{"port": map[string]any{"name": "1/1/5"}, "text": `port 1/1/5`, "ip": "10.0.0.5"}) {
		t.Errorf("output %#v", out)
	}

	g, _ := d.Element("g")
	vars := map[string]any{"zone": "example.org"}
	for k, v := range out {
		vars[k] = v
	}
	if ok, err := g.Flows[0].Taken(Scope{Vars: vars}.Env()); !ok || err != nil {
		t.Errorf("when: %v, %v", ok, err)
	}
	if ok, err := g.Flows[1].Taken(env); ok || err != nil {
		t.Errorf("default flow taken by condition: %v, %v", ok, err)
	}
	// A variable that isn't set yet is nil; using its fields is an error at run time.
	if _, err := g.Flows[0].Taken(env); err == nil || !strings.Contains(err.Error(), `port.name == "1/1/5"`) {
		t.Errorf("unset variable: %v", err)
	}
}

func TestExpressionErrors(t *testing.T) {
	tests := []struct {
		name, input, output, when, want string
	}{
		{"unknown variable", `{a: "${host}"}`, `{x: "${result}"}`, "true", `expression "host": unknown name host`},
		{"result in input", `{a: "${result.x}"}`, `{x: "${result}"}`, "true", "unknown name result"},
		{"syntax", `{a: "${input.}"}`, `{x: "${result}"}`, "true", `input: a: expression "input."`},
		{"condition not bool", `{}`, `{x: "${result}"}`, `\"yes\"`, "flows[0].when"},
		{"unknown function", `{a: "${shell(\"ls\")}"}`, `{x: "${result}"}`, "true", "unknown name shell"},
		{"reserved output", `{}`, `{input: "${result}"}`, "true", "output input: input is reserved"},
		{"function output", `{}`, `{len: "${result}"}`, "true", "len is the name of a function"},
		{"bad output name", `{}`, `{Port: "${result}"}`, "true", "output Port: a lower-case letter"},
		{"bad template", `{a: "${input"}`, `{x: "${result}"}`, "true", "unterminated"},
		{"too long", `{a: "${` + strings.Repeat("1+", 600) + `1}"}`, `{x: "${result}"}`, "true", "exceeds maximum allowed nodes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse("wf", []byte(exprWorkflow(tt.input, tt.output, tt.when)))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestExpressionsWithForm(t *testing.T) {
	// Variables of forms are not known yet: any name is accepted.
	src := strings.Replace(exprWorkflow(`{a: "${hostname}"}`, `{x: "${result}"}`, "true"),
		"type: startEvent,", "type: startEvent, form: new-host,", 1)
	d, err := Parse("wf", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	task, _ := d.Element("t")
	in, err := task.EvalInput(Scope{Vars: map[string]any{"hostname": "web1"}}.Env())
	if err != nil || in["a"] != "web1" {
		t.Errorf("got %v, %v", in, err)
	}
}

func TestMemoryBudget(t *testing.T) {
	d, err := Parse("wf", []byte(exprWorkflow(`{a: "${map(1..10000000, # * 2)}"}`, `{x: "${result}"}`, "true")))
	if err != nil {
		t.Fatal(err)
	}
	task, _ := d.Element("t")
	if _, err := task.EvalInput(Scope{}.Env()); err == nil || !strings.Contains(err.Error(), "memory budget exceeded") {
		t.Errorf("got %v", err)
	}
}

func TestPoll(t *testing.T) {
	src := "title: T\nelements:\n  - {id: start, type: startEvent, next: w}\n" +
		"  - {id: w, type: serviceTask, action: test.port.get, poll: {until: 'result.up && input.ok', every: 1s, timeout: 1m}, next: end}\n" +
		"  - {id: end, type: endEvent}\n"
	d, err := Parse("wf", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	w, _ := d.Element("w")
	env := Scope{Input: map[string]any{"ok": true}}.Env()
	if ok, err := w.EvalPoll(env, map[string]any{"up": true}); !ok || err != nil {
		t.Errorf("up: %v, %v", ok, err)
	}
	if ok, err := w.EvalPoll(env, map[string]any{"up": false}); ok || err != nil {
		t.Errorf("down: %v, %v", ok, err)
	}
	if _, err := w.EvalPoll(env, nil); err == nil || !strings.Contains(err.Error(), "w: poll.until") {
		t.Errorf("no result: %v", err)
	}
	if _, ok := env[VarResult]; ok {
		t.Error("the result leaked into the environment")
	}
	start, _ := d.Element("start")
	if ok, err := start.EvalPoll(env, nil); !ok || err != nil {
		t.Errorf("no poll: %v, %v", ok, err)
	}
}

func TestFunctions(t *testing.T) {
	tests := []struct{ src, want string }{
		{`cidrHost("10.1.2.0/24", 5)`, "10.1.2.5"},
		{`cidrHost("10.1.2.7/24", -1)`, "10.1.2.255"},
		{`cidrHost("2001:db8::/64", 16)`, "2001:db8::10"},
		{`cidrHost("2001:db8::/64", -2)`, "2001:db8::ffff:ffff:ffff:fffe"},
		{`inPrefix("10.1.2.5", "10.1.2.0/24")`, "true"},
		{`inPrefix("10.1.3.5", "10.1.2.0/24")`, "false"},
		{`ipFamily("10.1.2.5")`, "4"},
		{`ipFamily("2001:db8::1")`, "6"},
		{`reverseName("10.1.2.5")`, "5.2.1.10.in-addr.arpa."},
		{`lower("ABC")`, "abc"},
	}
	for _, tt := range tests {
		d, err := Parse("wf", []byte(exprWorkflow(`{v: "${`+strings.ReplaceAll(tt.src, `"`, `\"`)+`}"}`, `{x: "${result}"}`, "true")))
		if err != nil {
			t.Fatalf("%s: %v", tt.src, err)
		}
		task, _ := d.Element("t")
		in, err := task.EvalInput(Scope{}.Env())
		if err != nil {
			t.Errorf("%s: %v", tt.src, err)
			continue
		}
		if got, _ := toText(in["v"]); got != tt.want {
			t.Errorf("%s = %q, want %q", tt.src, got, tt.want)
		}
	}
	for _, src := range []string{`cidrHost("10.1.2.0/24", 256)`, `cidrHost("10.1.2.0/24", -257)`, `cidrHost("x", 1)`,
		`inPrefix("x", "10.0.0.0/8")`, `ipFamily("x")`, `reverseName("x")`} {
		d, err := Parse("wf", []byte(exprWorkflow(`{v: "${`+strings.ReplaceAll(src, `"`, `\"`)+`}"}`, `{x: "${result}"}`, "true")))
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		task, _ := d.Element("t")
		if _, err := task.EvalInput(Scope{}.Env()); err == nil {
			t.Errorf("%s: no error", src)
		}
	}
}

func TestNormalize(t *testing.T) {
	v, err := normalize(map[string]int64{"a": 1})
	if err != nil || !reflect.DeepEqual(v, map[string]any{"a": 1}) {
		t.Errorf("map: %#v, %v", v, err)
	}
	if v, _ := normalize([]float64{1.5, 2}); !reflect.DeepEqual(v, []any{1.5, 2}) {
		t.Errorf("list: %#v", v)
	}
	if _, err := normalize(func() {}); err == nil {
		t.Error("a function is not JSON")
	}
	if s, _ := toText(map[string]any{"a": 1}); s != `{"a":1}` {
		t.Errorf("text %q", s)
	}
	if s, _ := toText(nil); s != "" {
		t.Errorf("nil %q", s)
	}
}

func TestScopeEnv(t *testing.T) {
	env := Scope{Vars: map[string]any{"a": 1}, Starter: map[string]any{"name": "jo"}}.Env()
	if env["a"] != 1 || !reflect.DeepEqual(env[VarVars], map[string]any{"a": 1}) ||
		!reflect.DeepEqual(env[VarInput], map[string]any{}) || env[VarStarter].(map[string]any)["name"] != "jo" {
		t.Errorf("env %#v", env)
	}
	if _, ok := env[VarResult]; ok {
		t.Error("result is set only for output mappings")
	}
}
