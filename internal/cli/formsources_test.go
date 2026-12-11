// SPDX-License-Identifier: GPL-3.0-or-later

package cli

import (
	"slices"
	"testing"
)

func TestFormSourceSpecs(t *testing.T) {
	var names []string
	for _, s := range formSourceSpecs() {
		if s.Description == "" {
			t.Errorf("%s has no description", s.Name)
		}
		names = append(names, s.Name)
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Errorf("names not sorted or not unique: %v", names)
	}
	for _, want := range []string{"dhcp.subnets", "directory.groups", "dns.zones", "firewall.aliases", "netbox.prefixes",
		"projects", "proxmox.nodes", "proxmox.templates", "switch.ports", "switches"} {
		if !slices.Contains(names, want) {
			t.Errorf("no source %s in %v", want, names)
		}
	}
}
