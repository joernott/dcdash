// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/directories"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/firewalls"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/project"
	"github.com/joernott/dcdash/internal/proxmox"
	"github.com/joernott/dcdash/internal/switches"
)

// exampleCalls records the calls of the stub actions of the example workflows.
type exampleCalls struct {
	mu    sync.Mutex
	calls []string
	in    map[string][]any
	fail  string
}

// stub registers an action with the real spec and input type of the module, recording its
// calls; the action named in fail fails with a conflict (no retries).
func stub[I, O any](t *testing.T, ec *exampleCalls, specs []action.Spec, id string, run func(I) O, undo func(I, O) any) action.Action {
	t.Helper()
	a := action.Bind(specOf(t, specs, id), func(_ context.Context, _ action.RunContext, in I) (O, error) {
		ec.mu.Lock()
		defer ec.mu.Unlock()
		ec.calls = append(ec.calls, id)
		ec.in[id] = append(ec.in[id], in)
		var zero O
		if ec.fail == id {
			return zero, action.Errorf(action.ErrConflict, "%s failed", id)
		}
		return run(in), nil
	})
	if undo != nil {
		a = action.WithUndo(a, func(in I, out O) (any, error) { return undo(in, out), nil })
	}
	return a
}

func exampleSources(_ context.Context, source string, params map[string]string) ([]any, error) {
	if source == "firewall.aliases" && params["firewall"] != "fw1" {
		return nil, nil
	}
	return map[string][]any{
		"proxmox.clusters": {"lab"}, "dhcp.servers": {"kea4"}, "dhcp.subnets": {1}, "dns.providers": {"cf"},
		"dns.zones": {"example.net", "2.0.192.in-addr.arpa"}, "dns.reversezones": {"2.0.192.in-addr.arpa"}, "dns.forwardzones": {"example.net"}, "directories": {"ad"}, "switches": {"sw1", "sw2"},
		"firewalls": {"fw1"}, "firewall.aliases": {"cameras", "servers"},
	}[source], nil
}

// TestExampleWorkflows runs the example workflows of configs/examples (task 26.3) with the
// values of their start forms.
func TestExampleWorkflows(t *testing.T) {
	pve, dh, dn, nb := proxmox.ActionSpecs(), dhcp.ActionSpecs(), dns.ActionSpecs(), netbox.ActionSpecs()
	sw, fw, dir := switches.ActionSpecs(), firewalls.ActionSpecs(), directories.ActionSpecs()
	catalog := action.Specs(slices.Concat(pve, dh, dn, nb, sw, fw, dir))
	sources := slices.Concat(proxmox.FormSourceSpecs(), dhcp.FormSourceSpecs(), dns.FormSourceSpecs(), project.FormSourceSpecs(),
		netbox.FormSourceSpecs(), switches.FormSourceSpecs(), firewalls.FormSourceSpecs(), directories.FormSourceSpecs())
	defs, errs := Load("../../configs/examples/workflows", "../../configs/examples/forms", catalog, sources)
	if len(errs) > 0 || len(defs) != 3 {
		t.Fatalf("%d examples loaded: %v", len(defs), errs)
	}

	// found is the answer of switch.mac.find: not seen on the first call.
	var finds int
	register := func(t *testing.T, ec *exampleCalls, reg *action.Registry) {
		zones := map[string][]dns.Record{
			"example.net":          {{ID: "a1", Name: "app1.example.net", Type: "A"}, {ID: "t1", Name: "app1.example.net", Type: "TXT"}},
			"2.0.192.in-addr.arpa": {{ID: "p1", Name: "10.2.0.192.in-addr.arpa", Type: "PTR"}},
		}
		reg.Register(
			stub(t, ec, pve, proxmox.ActionGuestGet, func(in proxmox.GuestRef) proxmox.GuestOutput {
				return proxmox.GuestOutput{Cluster: in.Cluster, Type: in.Type, VMID: in.VMID, Name: "app1.example.net",
					Networks: []proxmox.GuestNetwork{{Name: "net0", MAC: "BC:24:11:00:00:00"}, {Name: "net1", MAC: "BC:24:11:00:00:01"}}}
			}, nil),
			stub(t, ec, pve, proxmox.ActionGuestDelete, func(proxmox.DeleteInput) proxmox.DeleteOutput { return proxmox.DeleteOutput{Deleted: true} }, nil),
			stub(t, ec, dn, dns.ActionRecordFind, func(in dns.FindInput) dns.FindOutput {
				return dns.FindOutput{Provider: in.Provider, Zone: in.Zone, Records: zones[in.Zone]}
			}, nil),
			stub(t, ec, dn, "dns.record.create", func(in dns.RecordInput) dns.RecordOutput {
				out := dns.RecordOutput{Provider: in.Provider, Zone: in.Zone}
				out.ID = "new"
				return out
			}, func(_ dns.RecordInput, out dns.RecordOutput) any {
				return dns.RecordRef{Provider: out.Provider, Zone: out.Zone, ID: out.ID}
			}),
			stub(t, ec, dn, "dns.record.delete", func(dns.RecordRef) dns.DeleteOutput { return dns.DeleteOutput{Deleted: true} }, nil),
			stub(t, ec, dh, "dhcp.reservation.create", func(in dhcp.ReservationInput) dhcp.ReservationOutput {
				return dhcp.ReservationOutput{Server: in.Server, SubnetID: in.SubnetID, IdentifierType: in.IdentifierType, Identifier: in.Identifier}
			}, func(_ dhcp.ReservationInput, out dhcp.ReservationOutput) any {
				return dhcp.ReservationRef{Server: out.Server, SubnetID: out.SubnetID, IdentifierType: out.IdentifierType, Identifier: out.Identifier}
			}),
			stub(t, ec, dh, "dhcp.reservation.delete", func(dhcp.ReservationRef) dhcp.DeleteOutput { return dhcp.DeleteOutput{Deleted: true} }, nil),
			stub(t, ec, dir, directories.ActionGroupCreate, func(in directories.GroupInput) directories.GroupOutput {
				return directories.GroupOutput{Directory: in.Directory, Name: in.Name}
			}, func(_ directories.GroupInput, out directories.GroupOutput) any {
				return directories.GroupRef{Directory: out.Directory, Name: out.Name}
			}),
			stub(t, ec, dir, directories.ActionGroupDelete, func(directories.GroupRef) directories.DeleteOutput { return directories.DeleteOutput{Deleted: true} }, nil),
			stub(t, ec, dir, directories.ActionGroupMembers, func(in directories.MembersInput) directories.GroupOutput {
				return directories.GroupOutput{Directory: in.Directory, Name: in.Group, Members: in.Add}
			}, nil),
			stub(t, ec, nb, netbox.ActionTagCreate, func(in netbox.TagInput) netbox.TagOutput { return netbox.TagOutput{Slug: in.Slug, Changed: true} },
				func(_ netbox.TagInput, out netbox.TagOutput) any { return netbox.TagRef{Slug: out.Slug} }),
			stub(t, ec, nb, netbox.ActionTagDelete, func(in netbox.TagRef) netbox.TagOutput { return netbox.TagOutput{Slug: in.Slug, Changed: true} }, nil),
			stub(t, ec, sw, switches.ActionVLANCreate, func(in switches.VLANInput) switches.VLANOutput {
				return switches.VLANOutput{Switch: in.Switch, ID: in.ID, Name: in.Name, Changed: true}
			}, func(_ switches.VLANInput, out switches.VLANOutput) any {
				return switches.VLANRef{Switch: out.Switch, ID: out.ID}
			}),
			stub(t, ec, sw, switches.ActionVLANDelete, func(in switches.VLANRef) switches.VLANOutput {
				return switches.VLANOutput{Switch: in.Switch, ID: in.ID, Changed: true}
			}, nil),
			stub(t, ec, sw, switches.ActionMACFind, func(in switches.MACFindInput) switches.MACFindOutput {
				finds++
				if finds == 1 {
					return switches.MACFindOutput{Query: in.MAC}
				}
				return switches.MACFindOutput{Query: in.MAC, Found: true, Switch: "sw2", Port: "1/1/5", VLAN: 1}
			}, nil),
			stub(t, ec, sw, switches.ActionPortConfigure, func(switches.PortConfigureInput) switches.PortConfigureOutput {
				return switches.PortConfigureOutput{Saved: true}
			}, func(in switches.PortConfigureInput, _ switches.PortConfigureOutput) any {
				return switches.PortConfigureInput{Switch: in.Switch, Port: in.Port, VLAN: new(1)}
			}),
			stub(t, ec, fw, firewalls.ActionAliasAdd, func(in firewalls.AliasEntries) firewalls.AliasChange {
				return firewalls.AliasChange{Firewall: in.Firewall, Alias: in.Alias, Changed: in.Entries}
			}, func(_ firewalls.AliasEntries, out firewalls.AliasChange) any {
				return firewalls.AliasEntries{Firewall: out.Firewall, Alias: out.Alias, Entries: out.Changed}
			}),
			stub(t, ec, fw, firewalls.ActionAliasRemove, func(in firewalls.AliasEntries) firewalls.AliasChange {
				return firewalls.AliasChange{Firewall: in.Firewall, Alias: in.Alias, Changed: in.Entries}
			}, nil),
		)
	}
	run := func(t *testing.T, name string, input map[string]any, fail string, wait time.Duration) (*exampleCalls, string) {
		t.Helper()
		env := newTestEnv(t)
		for _, d := range defs {
			env.defs[d.Name] = d
		}
		ec := &exampleCalls{in: map[string][]any{}, fail: fail}
		finds = 0
		register(t, ec, env.acts.reg)
		inst, err := env.e.Start(context.Background(), StartRequest{Workflow: name, Input: input, Starter: testStarter,
			Sources: exampleSources, Audit: audit.Entry{Actor: "alice", ActorSource: "ldap"}})
		if err != nil {
			t.Fatal(err)
		}
		env.settle()
		if wait > 0 {
			env.advance(wait)
		}
		wantState(t, env.get(t, inst.ID), StateCompleted)
		return ec, env.path(t, inst.ID)
	}
	wantCalls := func(t *testing.T, ec *exampleCalls, want ...string) {
		t.Helper()
		if !slices.Equal(ec.calls, want) {
			t.Fatalf("calls %v, want %v", ec.calls, want)
		}
	}

	t.Run("delete-guest with records and reservations", func(t *testing.T) {
		ec, path := run(t, "delete-guest", map[string]any{"cluster": "lab", "type": "qemu", "vmid": "5000",
			"dns": true, "dnsProvider": "cf", "dnsZone": "example.net", "ptr": true, "ptrZone": "2.0.192.in-addr.arpa",
			"dhcp": true, "dhcpServer": "kea4", "dhcpSubnet": float64(1), "confirm": true}, "", 0)
		wantCalls(t, ec, proxmox.ActionGuestGet, proxmox.ActionGuestDelete, dns.ActionRecordFind, "dns.record.delete", "dns.record.delete",
			dns.ActionRecordFind, "dns.record.delete", "dhcp.reservation.delete", "dhcp.reservation.delete")
		if d := ec.in[proxmox.ActionGuestDelete][0].(proxmox.DeleteInput); d != (proxmox.DeleteInput{Cluster: "lab", Type: "qemu", VMID: 5000, Stop: true, Purge: true}) {
			t.Errorf("delete: %+v", d)
		}
		f := ec.in[dns.ActionRecordFind]
		if a, p := f[0].(dns.FindInput), f[1].(dns.FindInput); a.Name != "app1" || a.Zone != "example.net" ||
			p.Content != "app1.example.net." || p.Type != "PTR" || p.Zone != "2.0.192.in-addr.arpa" {
			t.Errorf("find: %+v", f)
		}
		var ids []string
		for _, r := range ec.in["dns.record.delete"] {
			ids = append(ids, r.(dns.RecordRef).Zone+"/"+r.(dns.RecordRef).ID)
		}
		if !slices.Equal(ids, []string{"example.net/a1", "example.net/t1", "2.0.192.in-addr.arpa/p1"}) {
			t.Errorf("deleted records %v", ids)
		}
		r := ec.in["dhcp.reservation.delete"]
		if r[0].(dhcp.ReservationRef).Identifier != "BC:24:11:00:00:00" || r[1].(dhcp.ReservationRef).Identifier != "BC:24:11:00:00:01" ||
			r[1].(dhcp.ReservationRef).SubnetID != 1 {
			t.Errorf("reservations %+v", r)
		}
		if !strings.Contains(path, "done:") {
			t.Errorf("path %s", path)
		}
	})

	t.Run("delete-guest without records", func(t *testing.T) {
		ec, _ := run(t, "delete-guest", map[string]any{"cluster": "lab", "type": "lxc", "vmid": "5001", "dns": false, "dhcp": false,
			"confirm": true}, "", 0)
		wantCalls(t, ec, proxmox.ActionGuestGet, proxmox.ActionGuestDelete)
	})

	t.Run("delete-guest needs the confirmation", func(t *testing.T) {
		env := newTestEnv(t)
		env.defs["delete-guest"] = defs[slices.IndexFunc(defs, func(d *Definition) bool { return d.Name == "delete-guest" })]
		_, err := env.e.Start(context.Background(), StartRequest{Workflow: "delete-guest", Starter: testStarter, Sources: exampleSources,
			Input: map[string]any{"cluster": "lab", "type": "qemu", "vmid": "5000", "dns": false, "dhcp": false}})
		if err == nil || !strings.Contains(err.Error(), "confirm") {
			t.Errorf("without confirmation: %v", err)
		}
	})

	projectIn := map[string]any{"project": "webshop", "description": "The web shop", "directory": "ad",
		"ou": "OU=Projects,DC=example,DC=net", "members": "alice  bob", "color": "ff5722", "vlan": true, "switch": "sw1", "vlanId": "210"}

	t.Run("new-project", func(t *testing.T) {
		ec, _ := run(t, "new-project", projectIn, "", 0)
		wantCalls(t, ec, directories.ActionGroupCreate, directories.ActionGroupMembers, netbox.ActionTagCreate, switches.ActionVLANCreate)
		g := ec.in[directories.ActionGroupCreate][0].(directories.GroupInput)
		if g.Name != "prj-webshop" || g.OU != "OU=Projects,DC=example,DC=net" || !g.Security || g.Scope != "global" || g.Description != "The web shop" {
			t.Errorf("group: %+v", g)
		}
		if m := ec.in[directories.ActionGroupMembers][0].(directories.MembersInput); m.Group != "prj-webshop" || !slices.Equal(m.Add, []string{"alice", "bob"}) {
			t.Errorf("members: %+v", m)
		}
		if tag := ec.in[netbox.ActionTagCreate][0].(netbox.TagInput); tag.Slug != "webshop" || tag.Color != "ff5722" {
			t.Errorf("tag: %+v", tag)
		}
		if v := ec.in[switches.ActionVLANCreate][0].(switches.VLANInput); v != (switches.VLANInput{Switch: "sw1", ID: 210, Name: "prj-webshop"}) {
			t.Errorf("vlan: %+v", v)
		}
	})

	t.Run("a failed VLAN undoes the tag and the group", func(t *testing.T) {
		ec, path := run(t, "new-project", projectIn, switches.ActionVLANCreate, 0)
		wantCalls(t, ec, directories.ActionGroupCreate, directories.ActionGroupMembers, netbox.ActionTagCreate, switches.ActionVLANCreate,
			netbox.ActionTagDelete, directories.ActionGroupDelete)
		if !strings.Contains(path, "rolled-back:") {
			t.Errorf("path %s", path)
		}
	})

	device := map[string]any{"mac": "00:11:22:33:44:55", "purpose": "camera", "hostname": "cam1", "address": "192.0.2.40",
		"dhcpServer": "kea4", "dhcpSubnet": float64(1), "dnsProvider": "cf", "dnsZone": "example.net", "firewall": "fw1", "alias": "cameras"}

	t.Run("onboard-hardware waits for the device", func(t *testing.T) {
		ec, path := run(t, "onboard-hardware", device, "", 30*time.Second)
		wantCalls(t, ec, switches.ActionMACFind, switches.ActionMACFind, switches.ActionPortConfigure, "dhcp.reservation.create",
			"dns.record.create", firewalls.ActionAliasAdd)
		p := ec.in[switches.ActionPortConfigure][0].(switches.PortConfigureInput)
		if p.Switch != "sw2" || p.Port != "1/1/5" || p.VLAN == nil || *p.VLAN != 40 || p.Mode == nil || *p.Mode != "access" ||
			p.Description == nil || *p.Description != "cam1" {
			t.Errorf("port: %+v", p)
		}
		if r := ec.in["dhcp.reservation.create"][0].(dhcp.ReservationInput); r.Identifier != "00:11:22:33:44:55" ||
			!slices.Equal(r.IPAddresses, []string{"192.0.2.40"}) || r.Hostname != "cam1.example.net" {
			t.Errorf("reservation: %+v", r)
		}
		if a := ec.in[firewalls.ActionAliasAdd][0].(firewalls.AliasEntries); a.Alias != "cameras" || !slices.Equal(a.Entries, []string{"192.0.2.40"}) {
			t.Errorf("alias: %+v", a)
		}
		if !strings.Contains(path, "done:") {
			t.Errorf("path %s", path)
		}
	})

	t.Run("a failed alias undoes the record, the reservation and the port", func(t *testing.T) {
		ec, path := run(t, "onboard-hardware", device, firewalls.ActionAliasAdd, 30*time.Second)
		wantCalls(t, ec, switches.ActionMACFind, switches.ActionMACFind, switches.ActionPortConfigure, "dhcp.reservation.create",
			"dns.record.create", firewalls.ActionAliasAdd, "dns.record.delete", "dhcp.reservation.delete", switches.ActionPortConfigure)
		if p := ec.in[switches.ActionPortConfigure][1].(switches.PortConfigureInput); p.VLAN == nil || *p.VLAN != 1 {
			t.Errorf("undo of the port: %+v", p)
		}
		if !strings.Contains(path, "rolled-back:") {
			t.Errorf("path %s", path)
		}
	})

	t.Run("onboard-hardware without firewall", func(t *testing.T) {
		in := maps.Clone(device)
		delete(in, "firewall")
		delete(in, "alias")
		ec, _ := run(t, "onboard-hardware", in, "", 30*time.Second)
		wantCalls(t, ec, switches.ActionMACFind, switches.ActionMACFind, switches.ActionPortConfigure, "dhcp.reservation.create",
			"dns.record.create")
	})
}
