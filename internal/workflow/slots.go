// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"fmt"
	"slices"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/types"
	"github.com/expr-lang/expr/vm"
)

// Slot is a place on a dcdash page where workflows can put buttons (ADR 0011, W5). The page
// passes its context: the objects it shows, by the names in Context. The context becomes
// the start variables of the same names and is available to expressions as context.
type Slot struct {
	Name string `json:"name"`
	// Context are the keys of the context the page passes, all set.
	Context     []string `json:"context"`
	Description string   `json:"description"`
}

// Slots are the slots of the dcdash pages; the web interface uses exactly these.
var Slots = []Slot{
	{Name: "proxmox.cluster.toolbar", Context: []string{"cluster"},
		Description: "Proxmox page, above the guests of a cluster"},
	{Name: "proxmox.guest.actions", Context: []string{"cluster", "node", "type", "vmid", "name"},
		Description: "Page of a Proxmox guest (type qemu or lxc, vmid a number), next to its actions"},
	{Name: "proxmox.guest.delete", Context: []string{"cluster", "node", "type", "vmid", "name"},
		Description: "Page of a Proxmox guest: the Delete button (only for a stopped guest) starts the workflow instead of deleting the guest"},
	{Name: "dns.zone.toolbar", Context: []string{"provider", "zone"},
		Description: "Page of a DNS zone, above its records"},
	{Name: "dhcp.subnet.actions", Context: []string{"server", "subnet", "prefix"},
		Description: "DHCP page, next to the actions of a subnet (subnet is its ID, prefix e.g. 192.0.2.0/24)"},
	{Name: "netbox.toolbar", Context: []string{"netbox"},
		Description: "NetBox page (netbox is the name of the NetBox instance)"},
	{Name: "switches.switch.toolbar", Context: []string{"switch"},
		Description: "Switches page, above the ports of a switch"},
	{Name: "switches.port.actions", Context: []string{"switch", "port"},
		Description: "Switches page, in the row of a port"},
	{Name: "firewalls.firewall.toolbar", Context: []string{"firewall"},
		Description: "Firewalls page, at the top of a firewall"},
	{Name: "directories.directory.toolbar", Context: []string{"directory"},
		Description: "Directories page, at the top of a directory"},
	{Name: "projects.project.toolbar", Context: []string{"project"},
		Description: "Page of a project, at the top"},
}

// SlotByName returns a slot.
func SlotByName(name string) (Slot, bool) {
	i := slices.IndexFunc(Slots, func(s Slot) bool { return s.Name == name })
	if i < 0 {
		return Slot{}, false
	}
	return Slots[i], true
}

// Icons are the icons a button can have: the names of web/src/components/ui/icons.ts.
var Icons = []string{
	"add", "back", "backup", "close", "console", "ctrlAltDel", "definition", "delete", "download", "edit",
	"exitFullscreen", "file", "fit", "folder", "formEditor", "fullscreen", "leases", "members", "password",
	"power", "reboot", "refresh", "restore", "search", "send", "snapshot", "stop", "suspend", "tree",
	"unlock", "unsaved", "workflowEditor", "zoomIn", "zoomOut",
}

// UIEntry puts a button that starts the workflow into a slot.
type UIEntry struct {
	Slot  string `yaml:"slot" json:"slot"`
	Label Text   `yaml:"label" json:"label"`
	// Icon is one of Icons; empty for none.
	Icon string `yaml:"icon" json:"icon,omitempty"`
	// When is a condition on the context (and the starter): the button is shown if it
	// holds. Empty: always.
	When string `yaml:"when" json:"when,omitempty"`

	when *vm.Program
}

// validateUI checks the ui entries and compiles their conditions.
func (d *Definition) validateUI(p *problems) {
	seen := map[string]bool{}
	for i := range d.UI {
		u := &d.UI[i]
		where := fmt.Sprintf("ui[%d]", i)
		s, ok := SlotByName(u.Slot)
		switch {
		case !ok:
			p.add(nil, "%s: slot: %q is not a slot of dcdash (see docs/workflows.md)", where, u.Slot)
		case seen[u.Slot]:
			p.add(nil, "%s: slot: %s is used twice", where, u.Slot)
		}
		seen[u.Slot] = true
		if err := u.Label.Validate(true); err != nil {
			p.add(nil, "%s: label: %v", where, err)
		}
		if u.Icon != "" && !slices.Contains(Icons, u.Icon) {
			p.add(nil, "%s: icon: %q is not one of %v", where, u.Icon, Icons)
		}
		if u.When != "" && ok {
			prog, err := compileUICondition(u.When, s)
			if err != nil {
				p.add(nil, "%s: when: %v", where, err)
			}
			u.when = prog
		}
	}
}

// compileUICondition compiles the condition of a button: it sees context (with the keys of
// the slot) and starter.
func compileUICondition(src string, s Slot) (*vm.Program, error) {
	ctx := types.Map{}
	for _, k := range s.Context {
		ctx[k] = types.Any
	}
	starter := types.Map{"username": types.String, "displayName": types.String}
	env := types.Map{VarContext: ctx, VarStarter: starter}
	opts := append([]expr.Option{expr.Env(env), expr.MaxNodes(maxExprNodes), expr.Optimize(true), expr.AsBool()},
		functions...)
	prog, err := expr.Compile(src, opts...)
	if err != nil {
		return nil, exprError(src, err)
	}
	return prog, nil
}

// UIFor returns the entry of the definition for a slot.
func (d *Definition) UIFor(slot string) (*UIEntry, bool) {
	for i := range d.UI {
		if d.UI[i].Slot == slot {
			return &d.UI[i], true
		}
	}
	return nil, false
}

// Shown reports whether the button is shown for a context and the user who would start the
// workflow: the context has exactly the keys of the slot, with plain values, and the
// condition holds.
func (u *UIEntry) Shown(context map[string]any, starter Starter) (bool, error) {
	if err := checkContext(u.Slot, context); err != nil {
		return false, err
	}
	if u.when == nil {
		return true, nil
	}
	v, err := run(u.when, Env{VarContext: context, VarStarter: starterVars(starter)})
	if err != nil {
		return false, err
	}
	b, _ := v.(bool)
	return b, nil
}

// checkContext checks that a context has exactly the keys of the slot, with plain values
// (text, numbers, booleans).
func checkContext(slot string, context map[string]any) error {
	s, ok := SlotByName(slot)
	if !ok {
		return fmt.Errorf("unknown slot %q", slot)
	}
	for _, k := range s.Context {
		if _, ok := context[k]; !ok {
			return fmt.Errorf("context: %s is missing (slot %s)", k, slot)
		}
	}
	for k, v := range context {
		if !slices.Contains(s.Context, k) {
			return fmt.Errorf("context: %s is not a key of the slot %s", k, slot)
		}
		switch v.(type) {
		case string, bool, float64, int, int64:
		default:
			return fmt.Errorf("context: %s must be text, a number or a boolean", k)
		}
	}
	return nil
}

// starterVars is the starter as expressions see it.
func starterVars(s Starter) map[string]any {
	return map[string]any{"username": s.Username, "displayName": s.DisplayName}
}
