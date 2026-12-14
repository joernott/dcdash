// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/audit"
)

// The icons a button can have are those of the web interface.
func TestIconsOfTheWebInterface(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "components", "ui", "icons.ts"))
	if err != nil {
		t.Fatal(err)
	}
	block := string(src)[strings.Index(string(src), "export const icons = {"):]
	block = block[:strings.Index(block, "} satisfies")]
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^  (\w+)[,:]`).FindAllStringSubmatch(block, -1) {
		names = append(names, m[1])
	}
	slices.Sort(names)
	if !slices.Equal(names, Icons) {
		t.Errorf("icons.ts has %v, Icons %v", names, Icons)
	}
}

// The published schema lists the slots and icons of dcdash.
func TestSchemaSlotsAndIcons(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "workflow.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs struct {
			UI struct {
				Properties struct {
					Slot struct{ Enum []string } `json:"slot"`
					Icon struct{ Enum []string } `json:"icon"`
				} `json:"properties"`
			} `json:"ui"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var slots []string
	for _, s := range Slots {
		slots = append(slots, s.Name)
	}
	if !slices.Equal(doc.Defs.UI.Properties.Slot.Enum, slots) || !slices.Equal(doc.Defs.UI.Properties.Icon.Enum, Icons) {
		t.Errorf("schema: slots %v, icons %v", doc.Defs.UI.Properties.Slot.Enum, doc.Defs.UI.Properties.Icon.Enum)
	}
}

func TestUIErrors(t *testing.T) {
	const tail = "elements:\n  - {id: start, type: startEvent, next: end}\n  - {id: end, type: endEvent}\n"
	for _, c := range []struct{ ui, want string }{
		{"ui: [{slot: nope, label: L}]\n", `ui[0]: slot: "nope" is not a slot of dcdash`},
		{"ui: [{slot: dns.zone.toolbar, label: L}, {slot: dns.zone.toolbar, label: M}]\n", "ui[1]: slot: dns.zone.toolbar is used twice"},
		{"ui: [{slot: dns.zone.toolbar, label: {de: L}}]\n", "ui[0]: label:"},
		{"ui: [{slot: dns.zone.toolbar, label: L, icon: rocket}]\n", `ui[0]: icon: "rocket" is not one of`},
		{"ui: [{slot: dns.zone.toolbar, label: L, when: 'context.cluster == \"x\"'}]\n", "ui[0]: when:"},
		{"ui: [{slot: dns.zone.toolbar, label: L, when: 'context.zone +'}]\n", "ui[0]: when:"},
		{"ui: [{slot: dns.zone.toolbar, label: L, shade: red}]\n", "shade"},
	} {
		_, err := Parse("w", []byte("title: T\n"+c.ui+tail))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.ui, err, c.want)
		}
	}
	d, err := Parse("w", []byte("title: T\nui: [{slot: dns.zone.toolbar, label: L, icon: add, when: 'context.zone endsWith \".net\" && starter.username != \"\"'}]\n"+tail))
	if err != nil {
		t.Fatal(err)
	}
	u, ok := d.UIFor("dns.zone.toolbar")
	if !ok {
		t.Fatal("no entry")
	}
	alice := Starter{Username: "alice"}
	for _, c := range []struct {
		ctx  map[string]any
		want bool
		err  string
	}{
		{map[string]any{"provider": "cf", "zone": "example.net"}, true, ""},
		{map[string]any{"provider": "cf", "zone": "example.org"}, false, ""},
		{map[string]any{"zone": "example.net"}, false, "provider is missing"},
		{map[string]any{"provider": "cf", "zone": "example.net", "x": 1.0}, false, "x is not a key"},
		{map[string]any{"provider": []any{}, "zone": "example.net"}, false, "provider must be"},
	} {
		got, err := u.Shown(c.ctx, alice)
		if got != c.want || (c.err == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%v: %v %v", c.ctx, got, err)
		}
	}
}

const wfSlot = `
title: Zone task
ui:
  - slot: dns.zone.toolbar
    label: {en: Check zone, de: Zone prüfen}
    icon: search
    when: 'context.zone != "secret.example"'
input:
  type: object
  properties:
    zone: {type: string}
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
`

func TestStartFromSlot(t *testing.T) {
	env := newTestEnv(t, "zone", wfSlot)
	start := func(slot string, ctx map[string]any) (Instance, error) {
		return env.e.Start(context.Background(), StartRequest{Workflow: "zone", Input: map[string]any{"zone": "example.net"},
			Slot: slot, Context: ctx, Starter: testStarter, Audit: audit.Entry{Actor: "alice", ActorSource: "ldap"}})
	}
	inst, err := start("dns.zone.toolbar", map[string]any{"provider": "cf", "zone": "example.net"})
	if err != nil || inst.Context["zone"] != "example.net" {
		t.Fatalf("%+v %v", inst, err)
	}
	env.settle()
	for _, c := range []struct {
		slot string
		ctx  map[string]any
		want string
	}{
		{"", map[string]any{"zone": "x"}, "context: only with a slot"},
		{"proxmox.cluster.toolbar", map[string]any{"cluster": "lab"}, "no button in proxmox.cluster.toolbar"},
		{"dns.zone.toolbar", map[string]any{"provider": "cf", "zone": "secret.example"}, "not shown"},
		{"dns.zone.toolbar", map[string]any{"zone": "example.net"}, "provider is missing"},
	} {
		_, err := start(c.slot, c.ctx)
		var ie *InputError
		if !errors.As(err, &ie) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: %v, want %q", c.slot, c.ctx, err, c.want)
		}
	}
}

// Every slot is on a page of the web interface, and the pages use only these slots.
func TestSlotsOfTheWebInterface(t *testing.T) {
	used := map[string]bool{}
	// A page names a slot in a WorkflowButtons element (at="...") or a constant
	// (const DELETE_SLOT = '...') for a button of its own, such as Delete of a guest.
	re := regexp.MustCompile(`(?:at="|_SLOT = ')([a-z.]+)["']`)
	root := filepath.Join("..", "..", "web", "src")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".vue") || strings.Contains(path, "__tests__") {
			return err
		}
		src, err := os.ReadFile(path) // #nosec G304 -- test data
		if err != nil {
			return err
		}
		if !strings.Contains(string(src), "<WorkflowButtons") {
			return nil
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			used[m[1]] = true
			if _, ok := SlotByName(m[1]); !ok {
				t.Errorf("%s: unknown slot %s", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range Slots {
		if !used[s.Name] {
			t.Errorf("slot %s is on no page", s.Name)
		}
	}
}

// docs/workflows.md lists every slot with its context keys.
func TestSlotsDocumented(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "workflows.md"))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, line := range strings.Split(string(doc), "\n") {
		if m := regexp.MustCompile("^\\| `([a-z.]+)` \\|").FindStringSubmatch(line); m != nil {
			rows[m[1]] = line
		}
	}
	for _, s := range Slots {
		row, ok := rows[s.Name]
		if !ok {
			t.Errorf("%s is not documented", s.Name)
			continue
		}
		for _, k := range s.Context {
			if !strings.Contains(row, "`"+k+"`") {
				t.Errorf("%s: context %s is not documented", s.Name, k)
			}
		}
	}
}
