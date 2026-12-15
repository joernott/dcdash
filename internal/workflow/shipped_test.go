// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/project"
	"github.com/joernott/dcdash/internal/proxmox"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// shippedActions stands in for the actions of the shipped workflows: the real specs and
// input types (unknown fields fail), recording the inputs.
type shippedActions struct {
	mu    sync.Mutex
	calls []string
	in    map[string][]any
	// fail makes the action with this ID fail.
	fail string
}

func (sa *shippedActions) record(id string, in any) error {
	sa.mu.Lock()
	defer sa.mu.Unlock()
	sa.calls = append(sa.calls, id)
	sa.in[id] = append(sa.in[id], in)
	if sa.fail == id {
		return action.Errorf(action.ErrConflict, "%s failed", id)
	}
	return nil
}

func specOf(t *testing.T, specs []action.Spec, id string) action.Spec {
	t.Helper()
	i := slices.IndexFunc(specs, func(s action.Spec) bool { return s.ID == id })
	if i < 0 {
		t.Fatalf("no spec %s", id)
	}
	return specs[i]
}

func (sa *shippedActions) register(t *testing.T, reg *action.Registry) {
	pve, dh, dn := proxmox.ActionSpecs(), dhcp.ActionSpecs(), dns.ActionSpecs()
	create := action.Bind(specOf(t, pve, proxmox.ActionGuestCreate), func(_ context.Context, _ action.RunContext, in proxmox.CreateInput) (proxmox.CreateOutput, error) {
		if err := sa.record(proxmox.ActionGuestCreate, in); err != nil {
			return proxmox.CreateOutput{}, err
		}
		out := proxmox.CreateOutput{Cluster: in.Cluster, Type: in.Type, VMID: 5000, Node: "pve1", Name: in.Name}
		for i, n := range in.Networks {
			out.Networks = append(out.Networks, proxmox.GuestNetwork{Name: fmt.Sprintf("net%d", i), MAC: fmt.Sprintf("BC:24:11:00:00:0%d", i), VLAN: n.VLAN})
		}
		return out, nil
	})
	create = action.WithUndo(create, func(_ proxmox.CreateInput, out proxmox.CreateOutput) (any, error) {
		return proxmox.DeleteInput{Cluster: out.Cluster, Type: out.Type, VMID: out.VMID, Stop: true, Purge: true}, nil
	})
	reserve := action.Bind(specOf(t, dh, "dhcp.reservation.create"), func(_ context.Context, _ action.RunContext, in dhcp.ReservationInput) (dhcp.ReservationOutput, error) {
		return dhcp.ReservationOutput{Server: in.Server, SubnetID: in.SubnetID, IdentifierType: in.IdentifierType, Identifier: in.Identifier,
			IPAddresses: in.IPAddresses}, sa.record("dhcp.reservation.create", in)
	})
	reserve = action.WithUndo(reserve, func(_ dhcp.ReservationInput, out dhcp.ReservationOutput) (any, error) {
		return dhcp.ReservationRef{Server: out.Server, SubnetID: out.SubnetID, IdentifierType: out.IdentifierType, Identifier: out.Identifier}, nil
	})
	record := action.Bind(specOf(t, dn, "dns.record.create"), func(_ context.Context, _ action.RunContext, in dns.RecordInput) (dns.RecordOutput, error) {
		out := dns.RecordOutput{Provider: in.Provider, Zone: in.Zone}
		out.ID = in.Type + ":" + in.Name
		return out, sa.record("dns.record.create:"+in.Type, in)
	})
	record = action.WithUndo(record, func(_ dns.RecordInput, out dns.RecordOutput) (any, error) {
		return dns.RecordRef{Provider: out.Provider, Zone: out.Zone, ID: out.ID}, nil
	})
	reg.Register(create, reserve, record,
		action.Bind(specOf(t, pve, proxmox.ActionGuestDelete), func(_ context.Context, _ action.RunContext, in proxmox.DeleteInput) (proxmox.DeleteOutput, error) {
			return proxmox.DeleteOutput{Deleted: true}, sa.record(proxmox.ActionGuestDelete, in)
		}),
		action.Bind(specOf(t, pve, proxmox.ActionGuestStart), func(_ context.Context, _ action.RunContext, in proxmox.GuestRef) (proxmox.PowerOutput, error) {
			return proxmox.PowerOutput{Changed: true}, sa.record(proxmox.ActionGuestStart, in)
		}),
		action.Bind(specOf(t, dh, "dhcp.reservation.delete"), func(_ context.Context, _ action.RunContext, in dhcp.ReservationRef) (dhcp.DeleteOutput, error) {
			return dhcp.DeleteOutput{Deleted: true}, sa.record("dhcp.reservation.delete", in)
		}),
		action.Bind(specOf(t, dn, "dns.record.delete"), func(_ context.Context, _ action.RunContext, in dns.RecordRef) (dns.DeleteOutput, error) {
			return dns.DeleteOutput{Deleted: true}, sa.record("dns.record.delete:"+in.ID, in)
		}),
	)
}

// shippedSources are the options of the data sources the shipped forms use.
func shippedSources(_ context.Context, source string, _ map[string]string) ([]any, error) {
	return map[string][]any{
		"proxmox.clusters": {"lab"}, "proxmox.nodes": {"pve1"}, "proxmox.templates": {9000}, "proxmox.storages": {"local-lvm"},
		"proxmox.bridges": {"vmbr0"}, "proxmox.isos": {"local:iso/debian.iso"}, "proxmox.ostemplates": {"local:vztmpl/debian.tar.zst"},
		"dhcp.servers": {"kea4"}, "dhcp.subnets": {1}, "dns.providers": {"cf"}, "dns.zones": {"example.net", "2.0.192.in-addr.arpa"}, "dns.reversezones": {"2.0.192.in-addr.arpa"}, "dns.forwardzones": {"example.net"},
		"projects": {"webshop"},
	}[source], nil
}

// TestShippedCreateGuest runs the shipped workflow create-guest (task 26.2) with the values
// of its start form as the browser sends them.
func TestShippedCreateGuest(t *testing.T) {
	catalog := action.Specs(slices.Concat(proxmox.ActionSpecs(), dhcp.ActionSpecs(), dns.ActionSpecs(), netbox.ActionSpecs()))
	sources := slices.Concat(proxmox.FormSourceSpecs(), dhcp.FormSourceSpecs(), dns.FormSourceSpecs(), project.FormSourceSpecs())
	defs, errs := Load("../../configs/workflows", "../../configs/forms", catalog, sources)
	defs = slices.DeleteFunc(defs, func(d *Definition) bool { return d.Name != "create-guest" })
	if len(defs) != 1 {
		t.Fatalf("create-guest not loaded: %v", errs)
	}
	full := map[string]any{
		"cluster": "lab", "kind": "clone", "node": "pve1", "template": float64(9000), "full": true, "name": "app1.example.net",
		"cores": "2", "memory": "2048", "disk": "20", "storage": "local-lvm",
		"bridge": "vmbr0", "vlan": "100", "ipv4mode": "static", "ipv4": "192.0.2.10/24", "gateway4": "192.0.2.1", "ipv6mode": "auto",
		"nameservers": "192.0.2.53 192.0.2.54", "searchDomain": "example.net",
		"nic2": true, "bridge2": "vmbr0", "vlan2": "150", "ipv4mode2": "dhcp", "ipv6mode2": "none",
		"user": "ops", "password": "s3cret-pw", "sshKeys": "ssh-ed25519 AAAA x",
		"dhcp": true, "dhcpServer": "kea4", "dhcpSubnet": float64(1), "dhcpAddress": "192.0.2.10",
		"dns": true, "dnsProvider": "cf", "dnsZone": "example.net", "ptr": true, "ptrZone": "2.0.192.in-addr.arpa",
		"projects": []any{"webshop"}, "tags": "dev web", "description": "test", "start": true,
	}
	run := func(t *testing.T, input map[string]any, fail string) (*shippedActions, Snapshot, *testEnv) {
		t.Helper()
		env := newTestEnv(t)
		env.defs["create-guest"] = defs[0]
		sa := &shippedActions{in: map[string][]any{}, fail: fail}
		sa.register(t, env.acts.reg)
		inst, err := env.e.Start(context.Background(), StartRequest{Workflow: "create-guest", Input: input, Starter: testStarter,
			Sources: shippedSources, Audit: audit.Entry{Actor: "alice", ActorSource: "ldap"}})
		if err != nil {
			t.Fatal(err)
		}
		env.settle()
		return sa, env.get(t, inst.ID), env
	}

	t.Run("everything", func(t *testing.T) {
		sa, s, _ := run(t, full, "")
		wantState(t, s, StateCompleted)
		want := []string{proxmox.ActionGuestCreate, "dhcp.reservation.create", "dns.record.create:A", "dns.record.create:PTR", proxmox.ActionGuestStart}
		if !slices.Equal(sa.calls, want) {
			t.Fatalf("calls %v, want %v", sa.calls, want)
		}
		c := sa.in[proxmox.ActionGuestCreate][0].(proxmox.CreateInput)
		if c.Type != "qemu" || c.Source != "template" || c.Template != 9000 || !c.Full || c.Cores != 2 || c.Memory != 2048 ||
			c.Disk != 20 || c.Start || c.User != "ops" || c.Password != "s3cret-pw" || !slices.Equal(c.Tags, []string{"dev", "web"}) ||
			!slices.Equal(c.Projects, []string{"webshop"}) || c.VMID != 0 || c.Description != "test" {
			t.Errorf("create: %+v", c)
		}
		if len(c.Networks) != 2 {
			t.Fatalf("networks: %+v", c.Networks)
		}
		n0, n1 := c.Networks[0], c.Networks[1]
		if n0.Bridge != "vmbr0" || n0.VLAN != 100 || n0.IPv4 != "192.0.2.10/24" || n0.Gateway4 != "192.0.2.1" || n0.IPv6 != "auto" ||
			!slices.Equal(n0.Nameservers, []string{"192.0.2.53", "192.0.2.54"}) || n0.SearchDomain != "example.net" {
			t.Errorf("net0: %+v", n0)
		}
		if n1.VLAN != 150 || n1.IPv4 != "dhcp" || n1.IPv6 != "" || n1.Gateway4 != "" {
			t.Errorf("net1: %+v", n1)
		}
		r := sa.in["dhcp.reservation.create"][0].(dhcp.ReservationInput)
		if r.Identifier != "BC:24:11:00:00:00" || r.SubnetID != 1 || r.IdentifierType != "hw-address" ||
			!slices.Equal(r.IPAddresses, []string{"192.0.2.10"}) || r.Hostname != "app1.example.net" {
			t.Errorf("reservation: %+v", r)
		}
		a := sa.in["dns.record.create:A"][0].(dns.RecordInput)
		if a.Name != "app1" || a.Zone != "example.net" || a.Content != "192.0.2.10" {
			t.Errorf("A: %+v", a)
		}
		p := sa.in["dns.record.create:PTR"][0].(dns.RecordInput)
		if p.Name != "10.2.0.192.in-addr.arpa." || p.Zone != "2.0.192.in-addr.arpa" || p.Content != "app1.example.net." {
			t.Errorf("PTR: %+v", p)
		}
		if g := sa.in[proxmox.ActionGuestStart][0].(proxmox.GuestRef); g != (proxmox.GuestRef{Cluster: "lab", Type: "qemu", VMID: 5000}) {
			t.Errorf("start: %+v", g)
		}
	})

	t.Run("container without extras", func(t *testing.T) {
		sa, s, env := run(t, map[string]any{"cluster": "lab", "kind": "lxc", "node": "pve1", "osTemplate": "local:vztmpl/debian.tar.zst",
			"name": "ct1", "cores": float64(1), "memory": float64(512), "disk": float64(8), "storage": "local-lvm", "bridge": "vmbr0",
			"ipv4mode": "dhcp", "ipv6mode": "none", "password": "rootpw1", "start": false}, "")
		wantState(t, s, StateCompleted)
		if !slices.Equal(sa.calls, []string{proxmox.ActionGuestCreate}) {
			t.Fatalf("calls %v", sa.calls)
		}
		c := sa.in[proxmox.ActionGuestCreate][0].(proxmox.CreateInput)
		if c.Type != "lxc" || c.Source != "" || c.OSTemplate != "local:vztmpl/debian.tar.zst" || len(c.Networks) != 1 ||
			c.Networks[0].IPv4 != "dhcp" || c.Networks[0].VLAN != 0 || len(c.Networks[0].Nameservers) != 0 || len(c.Tags) != 0 {
			t.Errorf("create: %+v", c)
		}
		if p := env.path(t, s.Instance.ID); !strings.Contains(p, "done:") {
			t.Errorf("path %s", p)
		}
	})

	t.Run("a failed record undoes the reservation and the guest", func(t *testing.T) {
		sa, s, env := run(t, full, "dns.record.create:PTR")
		wantState(t, s, StateCompleted)
		want := []string{proxmox.ActionGuestCreate, "dhcp.reservation.create", "dns.record.create:A", "dns.record.create:PTR",
			"dns.record.delete:A:app1", "dhcp.reservation.delete", proxmox.ActionGuestDelete}
		if !slices.Equal(sa.calls, want) {
			t.Fatalf("calls %v, want %v", sa.calls, want)
		}
		if d := sa.in[proxmox.ActionGuestDelete][0].(proxmox.DeleteInput); d != (proxmox.DeleteInput{Cluster: "lab", Type: "qemu", VMID: 5000, Stop: true, Purge: true}) {
			t.Errorf("delete: %+v", d)
		}
		if p := env.path(t, s.Instance.ID); !strings.Contains(p, "rolled-back:") {
			t.Errorf("path %s", p)
		}
	})

	t.Run("a failed creation ends", func(t *testing.T) {
		sa, s, env := run(t, full, proxmox.ActionGuestCreate)
		wantState(t, s, StateCompleted)
		if !slices.Equal(sa.calls, []string{proxmox.ActionGuestCreate}) {
			t.Fatalf("calls %v", sa.calls)
		}
		if p := env.path(t, s.Instance.ID); !strings.Contains(p, "failed:") {
			t.Errorf("path %s", p)
		}
	})

	t.Run("the form refuses an unknown ISO image", func(t *testing.T) {
		env := newTestEnv(t)
		env.defs["create-guest"] = defs[0]
		in := map[string]any{"cluster": "lab", "kind": "iso", "node": "pve1", "iso": "local:iso/other.iso", "osType": "linux",
			"name": "win", "cores": 2, "memory": 4096, "disk": 64, "storage": "local-lvm", "bridge": "vmbr0", "start": false}
		_, err := env.e.Start(context.Background(), StartRequest{Workflow: "create-guest", Input: in, Starter: testStarter, Sources: shippedSources})
		var fe form.Errors
		if !errors.As(err, &fe) || !strings.Contains(err.Error(), "iso") {
			t.Errorf("unknown ISO: %v", err)
		}
	})
}
