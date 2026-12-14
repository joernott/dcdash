// SPDX-License-Identifier: GPL-3.0-or-later

package form

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
)

const vmForm = `
elements:
  kind:
    type: radiogroup
    items: {vm: VM, ct: Container}
    rules: [required]
  name:
    type: text
    rules: [required, hostname, "max:20"]
  memory:
    type: text
    input-type: number
    rules: [required, integer, "between:512,65536"]
    conditions: [[kind, vm]]
  swap:
    type: text
    input-type: number
    conditions: [[memory, not_empty]]
  cluster:
    type: select
    items: {source: proxmox.clusters}
    rules: [required]
  node:
    type: select
    items: {source: proxmox.nodes, params: {cluster: cluster}}
  tags:
    type: tags
    rules: ["min:1", "max:3", alpha_dash]
  disks:
    type: checkboxgroup
    items: [{value: 1, label: One}, {value: 2, label: Two}]
  backup:
    type: toggle
  agree:
    type: checkbox
    rules: [required]
  owner:
    type: hidden
    default: ops
  zone:
    type: text
    disabled: true
    default: example.net
  pin:
    type: text
    rules: ["digits:4", "different:name"]
  pin2:
    type: text
    rules: ["same:pin"]
  mail:
    type: text
    rules: [email]
  site:
    type: text
    rules: [url]
  addr:
    type: text
    rules: [ip]
  since:
    type: date
  intro:
    type: static
    content: Hello
`

func sources(calls *[]string) Sources {
	return func(_ context.Context, source string, params map[string]string) ([]any, error) {
		*calls = append(*calls, source+"?"+params["cluster"])
		switch source {
		case "proxmox.clusters":
			return []any{"c1", "c2"}, nil
		case "proxmox.nodes":
			if params["cluster"] == "c1" {
				return []any{"n1"}, nil
			}
			return nil, nil
		}
		return nil, errors.New("down")
	}
}

func valid() map[string]any {
	return map[string]any{
		"kind": "vm", "name": "web01", "memory": "2048", "swap": 512.0, "cluster": "c1", "node": "n1",
		"tags": []any{"a-b"}, "disks": []any{2.0}, "backup": true, "agree": true, "owner": "attacker",
		"zone": "evil.net", "pin": "1234", "pin2": "1234", "mail": "Ops@Example.net", "site": "http://10.1.2.3/",
		"addr": "2001:db8::1", "since": "2026-12-11",
	}
}

func TestValidate(t *testing.T) {
	f, err := Parse("vm", []byte(vmForm))
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	out, err := f.Validate(context.Background(), valid(), Options{Sources: sources(&calls)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"kind": "vm", "name": "web01", "memory": int64(2048), "swap": int64(512), "cluster": "c1", "node": "n1",
		"tags": []any{"a-b"}, "disks": []any{2.0}, "backup": true, "agree": true, "owner": "ops",
		"zone": "example.net", "pin": "1234", "pin2": "1234", "mail": "Ops@Example.net", "site": "http://10.1.2.3/",
		"addr": "2001:db8::1", "since": "2026-12-11",
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("values\n got %v\nwant %v", out, want)
	}
	if !slices.Equal(calls, []string{"proxmox.clusters?", "proxmox.nodes?c1"}) {
		t.Errorf("source calls %v", calls)
	}

	// A container has no memory, so swap is hidden too; optional fields may be missing.
	v := valid()
	v["kind"] = "ct"
	for _, k := range []string{"swap", "node", "tags", "disks", "backup", "pin", "pin2", "mail", "site", "addr", "since"} {
		delete(v, k)
	}
	out, err = f.Validate(context.Background(), v, Options{Sources: sources(&calls), Defaults: map[string]any{"zone": "lab.net"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := out["memory"]; ok || out["zone"] != "lab.net" || out["kind"] != "ct" {
		t.Errorf("container: %v", out)
	}
	if _, ok := out["swap"]; ok {
		t.Errorf("swap should be hidden: %v", out)
	}
}

func TestValidateErrors(t *testing.T) {
	f, err := Parse("vm", []byte(vmForm))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		set   map[string]any
		drop  []string
		field string
		code  string
		rule  string
	}{
		{"required", nil, []string{"name"}, "name", CodeRequired, ""},
		{"blank", map[string]any{"name": "  "}, nil, "name", CodeRequired, ""},
		{"unchecked", map[string]any{"agree": false}, nil, "agree", CodeRequired, ""},
		{"hostname", map[string]any{"name": "web_01"}, nil, "name", CodeInvalid, "hostname"},
		{"max length", map[string]any{"name": "a123456789012345678901"}, nil, "name", CodeInvalid, "max"},
		{"between", map[string]any{"memory": 128.0}, nil, "memory", CodeInvalid, "between"},
		{"integer", map[string]any{"memory": 1024.5}, nil, "memory", CodeInvalid, "integer"},
		{"number type", map[string]any{"memory": "lots"}, nil, "memory", CodeType, ""},
		{"option", map[string]any{"kind": "lxc"}, nil, "kind", CodeOption, ""},
		{"source option", map[string]any{"cluster": "c9"}, nil, "cluster", CodeOption, ""},
		{"dependent option", map[string]any{"node": "n2"}, nil, "node", CodeOption, ""},
		{"list option", map[string]any{"disks": []any{1.0, 3.0}}, nil, "disks", CodeOption, ""},
		{"list type", map[string]any{"disks": 1.0}, nil, "disks", CodeType, ""},
		{"list min", map[string]any{"tags": []any{}}, nil, "", "", ""},
		{"list max", map[string]any{"tags": []any{"a", "b", "c", "d"}}, nil, "tags", CodeInvalid, "max"},
		{"list elements", map[string]any{"tags": []any{"a b"}}, nil, "tags", CodeInvalid, "alpha_dash"},
		{"bool type", map[string]any{"backup": "yes"}, nil, "backup", CodeType, ""},
		{"digits", map[string]any{"pin": "123", "pin2": "123"}, nil, "pin", CodeInvalid, "digits"},
		{"same", map[string]any{"pin2": "4321"}, nil, "pin2", CodeInvalid, "same"},
		{"different", map[string]any{"name": "1234", "pin": "1234", "pin2": "1234"}, nil, "pin", CodeInvalid, "different"},
		{"email", map[string]any{"mail": "ops@"}, nil, "mail", CodeInvalid, "email"},
		{"url", map[string]any{"site": "example.net"}, nil, "site", CodeInvalid, "url"},
		{"ip", map[string]any{"addr": "999.1.1.1"}, nil, "addr", CodeInvalid, "ip"},
		{"date", map[string]any{"since": "2026-13-01"}, nil, "since", CodeType, ""},
		{"unknown", map[string]any{"extra": 1.0}, nil, "extra", CodeUnknown, ""},
		{"static", map[string]any{"intro": "x"}, nil, "intro", CodeUnknown, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := valid()
			for k, x := range c.set {
				v[k] = x
			}
			for _, k := range c.drop {
				delete(v, k)
			}
			var calls []string
			_, err := f.Validate(context.Background(), v, Options{Sources: sources(&calls)})
			if c.field == "" {
				if err != nil {
					t.Errorf("unexpected error %v", err)
				}
				return
			}
			var errs Errors
			if !errors.As(err, &errs) || len(errs) != 1 || errs[0] != (FieldError{Field: c.field, Code: c.code, Rule: c.rule}) {
				t.Errorf("error %v, want %s %s %s", err, c.field, c.code, c.rule)
			}
		})
	}

	// A failing data source is an error, not a problem of the values.
	g, err := Parse("g", []byte("elements:\n  x: {type: select, items: {source: broken}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	_, err = g.Validate(context.Background(), map[string]any{"x": "a"}, Options{Sources: sources(&calls)})
	var errs Errors
	if err == nil || errors.As(err, &errs) {
		t.Errorf("source error: %v", err)
	}
	if _, err := g.Validate(context.Background(), map[string]any{"x": "a"}, Options{}); err == nil {
		t.Error("no sources accepted")
	}
}

func TestConditions(t *testing.T) {
	for _, c := range []struct {
		cond   Condition
		actual any
		want   bool
	}{
		{Condition{"a", "=", "x"}, "x", true},
		{Condition{"a", "=", 1.0}, "1", true},
		{Condition{"a", "=", "x"}, "y", false},
		{Condition{"a", "=", []any{"x", "y"}}, "y", true},
		{Condition{"a", "in", []any{"x"}}, []any{"z", "x"}, true},
		{Condition{"a", "=", []any{}}, []any{}, true},
		{Condition{"a", "=", "x"}, []any{"x"}, true},
		{Condition{"a", "!=", "x"}, "y", true},
		{Condition{"a", "not_in", []any{"x"}}, "x", false},
		{Condition{"a", "not_in", []any{}}, []any{"x"}, true},
		{Condition{"a", "!=", "x"}, []any{"x"}, false},
		{Condition{"a", "empty", nil}, nil, true},
		{Condition{"a", "empty", nil}, "", true},
		{Condition{"a", "empty", nil}, []any{}, true},
		{Condition{"a", "empty", nil}, false, false},
		{Condition{"a", "not_empty", nil}, "x", true},
		{Condition{"a", "=", true}, true, true},
	} {
		if got := c.cond.holds(c.actual); got != c.want {
			t.Errorf("%v on %v = %v", c.cond, c.actual, got)
		}
	}

	// Conditions on hidden fields and cycles hide the fields.
	f, err := Parse("c", []byte("elements:\n  a: {type: text}\n  b: {type: text, conditions: [[a, x]]}\n"+
		"  c: {type: text, conditions: [[b, not_empty]]}\n  d: {type: text, conditions: [[e, not_empty]]}\n"+
		"  e: {type: text, conditions: [[d, not_empty]]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.Validate(context.Background(), map[string]any{"a": "y", "b": "1", "c": "2", "d": "3", "e": "4"}, Options{})
	if err != nil || !reflect.DeepEqual(out, map[string]any{"a": "y"}) {
		t.Errorf("hidden: %v, %v", out, err)
	}
}

// The rule vmid:<field> checks the ID against the ranges of the cluster on the server
// (task 28.8.7).
func TestValidateVMIDRange(t *testing.T) {
	f, err := Parse("guest", []byte(`
elements:
  cluster:
    type: select
    items: {lab: Lab, prod: Prod}
  vmid:
    type: text
    input-type: number
    rules: [integer, "vmid:cluster"]
`))
	if err != nil {
		t.Fatal(err)
	}
	var asked map[string]string
	sources := func(_ context.Context, source string, params map[string]string) ([]any, error) {
		if source != VMIDSource {
			return []any{"lab", "prod"}, nil
		}
		asked = params
		return []any{"1001-1099", "5000"}, nil
	}
	for _, c := range []struct {
		vmid    any
		allowed string
	}{
		{1050, ""}, {"5000", ""}, {1001, ""}, {1099, ""},
		{777, "1001-1099, 5000"}, {1100, "1001-1099, 5000"}, {5001, "1001-1099, 5000"},
	} {
		_, err := f.Validate(context.Background(), map[string]any{"cluster": "lab", "vmid": c.vmid}, Options{Sources: sources})
		var fe Errors
		switch {
		case c.allowed == "" && err != nil:
			t.Errorf("%v: %v", c.vmid, err)
		case c.allowed != "" && (!errors.As(err, &fe) || len(fe) != 1 || fe[0].Code != CodeRange || fe[0].Allowed != c.allowed):
			t.Errorf("%v: %v", c.vmid, err)
		}
	}
	if asked["cluster"] != "lab" {
		t.Errorf("params %v", asked)
	}
	// Below 100 the rule itself fails; without data sources only the number is checked.
	if _, err := f.Validate(context.Background(), map[string]any{"cluster": "lab", "vmid": 99}, Options{Sources: sources}); err == nil {
		t.Error("99 accepted")
	}
	if _, err := f.Validate(context.Background(), map[string]any{"cluster": "lab", "vmid": 777}, Options{}); err != nil {
		t.Errorf("without sources: %v", err)
	}
	if _, err := Parse("bad", []byte("elements:\n  vmid: {type: text, rules: [\"vmid:nothing\"]}\n")); err == nil {
		t.Error("vmid with an unknown field accepted")
	}
}

// Large whole numbers keep their digits: canon wrote 1234567890 as 1.23456789e+09, which
// integer and digits refused (found with vmid, task 28.8.7).
func TestValidateLargeIntegers(t *testing.T) {
	f, err := Parse("n", []byte("elements:\n  n: {type: text, input-type: number, rules: [integer, \"digits:10\"]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{1234567890, 1234567890.0, "1234567890"} {
		if _, err := f.Validate(context.Background(), map[string]any{"n": v}, Options{}); err != nil {
			t.Errorf("%v (%T): %v", v, v, err)
		}
	}
}
