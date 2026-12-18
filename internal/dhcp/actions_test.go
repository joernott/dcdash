// SPDX-License-Identifier: GPL-3.0-or-later

package dhcp_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/rbac"
)

func runContext(t *testing.T, user string) action.RunContext {
	t.Helper()
	set, err := rbac.ParseSet(testUsers[user])
	if err != nil {
		t.Fatal(err)
	}
	return action.RunContext{
		Subject: &rbac.Subject{Username: user, Permissions: set},
		Audit:   audit.Entry{Actor: user, ActorSource: "ldap", Details: map[string]any{"workflowInstance": "wf-1"}},
	}
}

func TestReservationActions(t *testing.T) {
	e := newAPIEnv(t, nil)
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	create, _ := reg.Get("dhcp.reservation.create")
	del, _ := reg.Get("dhcp.reservation.delete")
	ctx := context.Background()
	rc := runContext(t, "netops")

	// The subnet by its prefix; the identifier in another notation.
	in := map[string]any{"server": "kea4-a", "subnet": "192.0.2.0/24", "identifierType": "hw-address",
		"identifier": "AA-BB-CC-00-00-09", "ipAddresses": []any{"192.0.2.19"}, "hostname": "Cam1"}
	out, err := create.Run(ctx, rc, in)
	if err != nil {
		t.Fatal(err)
	}
	want := dhcp.ReservationOutput{Server: "kea4-a", SubnetID: 1, Subnet: "192.0.2.0/24", IdentifierType: "hw-address",
		Identifier: "aa:bb:cc:00:00:09", IPAddresses: []string{"192.0.2.19"}, Hostname: "cam1", StoredOn: "kea4-a"}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("created\n got %+v\nwant %+v", out, want)
	}
	entries := e.entries(t, "dhcp.reservation.create")
	if len(entries) != 1 || entries[0].Actor != "netops" || entries[0].Details["workflowInstance"] != "wf-1" ||
		entries[0].Target != "kea4-a/192.0.2.0/24" {
		t.Errorf("audit %+v", entries)
	}

	undo, err := create.UndoInput(in, out)
	if err != nil || undo != (dhcp.ReservationRef{Server: "kea4-a", SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:09"}) {
		t.Fatalf("undo %+v, %v", undo, err)
	}
	if res, err := del.Run(ctx, rc, undo); err != nil || !res.(dhcp.DeleteOutput).Deleted {
		t.Errorf("delete: %+v, %v", res, err)
	}
	if res, err := del.Run(ctx, rc, undo); err != nil || res.(dhcp.DeleteOutput).Deleted {
		t.Errorf("delete again: %+v, %v", res, err)
	}
	if n := len(e.entries(t, "dhcp.reservation.delete")); n != 1 {
		t.Errorf("%d delete entries, want 1", n)
	}
}

func TestReservationActionErrors(t *testing.T) {
	e := newAPIEnv(t, nil)
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	create, _ := reg.Get("dhcp.reservation.create")
	del, _ := reg.Get("dhcp.reservation.delete")
	ctx := context.Background()
	mac := map[string]any{"identifierType": "hw-address", "identifier": "aa:bb:cc:00:00:07"}
	with := func(m map[string]any) map[string]any {
		out := map[string]any{}
		for _, src := range []map[string]any{mac, m} {
			for k, v := range src {
				out[k] = v
			}
		}
		return out
	}
	tests := []struct {
		name, user string
		act        action.Action
		input      map[string]any
		code, msg  string
	}{
		{"other subnet", "netops", create, with(map[string]any{"server": "kea4-a", "subnetId": 2, "ipAddresses": []any{"198.51.100.7"}}), action.ErrForbidden, "dhcp:kea4-a:198.51.100.0/24:write"},
		{"viewer delete", "viewer", del, with(map[string]any{"server": "kea4-a", "subnetId": 1}), action.ErrForbidden, ""},
		{"unknown server", "admin", create, with(map[string]any{"server": "nope", "subnetId": 1}), action.ErrInvalid, "unknown DHCP server"},
		{"unknown subnet", "admin", create, with(map[string]any{"server": "kea4-a", "subnet": "10.0.0.0/8", "ipAddresses": []any{"10.0.0.1"}}), action.ErrInvalid, "has no subnet 10.0.0.0/8"},
		{"unknown subnet ID", "admin", del, with(map[string]any{"server": "kea4-a", "subnetId": 9}), action.ErrInvalid, "unknown subnet 9"},
		{"both subnet forms", "admin", create, with(map[string]any{"server": "kea4-a", "subnetId": 1, "subnet": "192.0.2.0/24"}), action.ErrInvalid, "not both"},
		{"bad prefix", "admin", create, with(map[string]any{"server": "kea4-a", "subnet": "x"}), action.ErrInvalid, "not a prefix"},
		{"address outside", "admin", create, with(map[string]any{"server": "kea4-a", "subnetId": 1, "ipAddresses": []any{"198.51.100.5"}}), action.ErrInvalid, "not in subnet"},
		{"bad identifier", "admin", del, map[string]any{"server": "kea4-a", "subnetId": 1, "identifierType": "hw-address", "identifier": "zz"}, action.ErrInvalid, "hex bytes"},
		{"config file", "admin", del, map[string]any{"server": "kea4-a", "subnetId": 1, "identifierType": "hw-address", "identifier": "aa:bb:cc:00:00:01"}, action.ErrConflict, "configuration file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.act.Run(ctx, runContext(t, tt.user), tt.input)
			if err == nil || action.Code(err) != tt.code || !strings.Contains(err.Error(), tt.msg) {
				t.Errorf("got %v (code %s), want %s %q", err, action.Code(err), tt.code, tt.msg)
			}
		})
	}
}

func TestDHCPActionSpecs(t *testing.T) {
	e := newAPIEnv(t, nil)
	specs, actions := dhcp.ActionSpecs(), e.svc.Actions()
	if len(specs) != len(actions) {
		t.Fatalf("%d specs, %d actions", len(specs), len(actions))
	}
	for i, s := range specs {
		if actions[i].ID != s.ID {
			t.Errorf("action %d: %s, spec %s", i, actions[i].ID, s.ID)
		}
	}
}

func TestReservationActionBootFields(t *testing.T) {
	e := newAPIEnv(t, nil)
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	create, _ := reg.Get("dhcp.reservation.create")
	in := map[string]any{"server": "kea4-a", "subnetId": 1, "identifierType": "hw-address", "identifier": "aa:bb:cc:00:00:0a",
		"ipAddresses": []any{"192.0.2.20"}, "nextServer": "192.0.2.5", "bootFileName": "pxelinux.0"}
	out, err := create.Run(context.Background(), runContext(t, "netops"), in)
	if err != nil {
		t.Fatal(err)
	}
	if o := out.(dhcp.ReservationOutput); o.NextServer != "192.0.2.5" || o.BootFileName != "pxelinux.0" {
		t.Errorf("boot fields: %+v", o)
	}
	in["identifier"], in["ipAddresses"], in["bootFileName"] = "aa:bb:cc:00:00:0c", []any{"192.0.2.22"}, ""
	in["bootFileOption"] = "http://192.0.2.5:8000/httpboot/grub2/grubx64.efi"
	out, err = create.Run(context.Background(), runContext(t, "netops"), in)
	if err != nil {
		t.Fatal(err)
	}
	if o := out.(dhcp.ReservationOutput); o.BootFileOption != "http://192.0.2.5:8000/httpboot/grub2/grubx64.efi" || o.BootFileName != "" {
		t.Errorf("boot file option: %+v", o)
	}
	delete(in, "bootFileOption")
	in["nextServer"], in["identifier"] = "pxe.example.com", "aa:bb:cc:00:00:0b"
	if _, err := create.Run(context.Background(), runContext(t, "netops"), in); err == nil || !strings.Contains(err.Error(), "next server") {
		t.Errorf("invalid next server: %v", err)
	}
}
