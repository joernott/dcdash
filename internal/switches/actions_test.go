// SPDX-License-Identifier: GPL-3.0-or-later

package switches_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/switches"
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

func (e *apiEnv) actions(t *testing.T) map[string]action.Action {
	t.Helper()
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	out := map[string]action.Action{}
	for _, s := range switches.ActionSpecs() {
		a, ok := reg.Get(s.ID)
		if !ok {
			t.Fatalf("%s not registered", s.ID)
		}
		out[s.ID] = a
	}
	return out
}

func TestPortActions(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	acts := e.actions(t)
	rc := runContext(t, "netops")

	out, err := acts[switches.ActionPortGet].Run(ctx, rc, switches.PortRef{Switch: "sw1", Port: "1/1/5"})
	if err != nil {
		t.Fatal(err)
	}
	before := out.(switches.PortOutput)
	if before.Switch != "sw1" || before.Name != "1/1/5" || before.Mode != "access" || before.VLAN != 10 {
		t.Fatalf("get: %+v", before)
	}

	in := map[string]any{"switch": "sw1", "port": "1/1/5", "description": "esx1", "mode": "trunk", "vlan": 10, "trunkVlans": []int{10, 20}}
	out, err = acts[switches.ActionPortConfigure].Run(ctx, rc, in)
	if err != nil {
		t.Fatal(err)
	}
	res := out.(switches.PortConfigureOutput)
	if !res.Saved || res.Port.Mode != "trunk" || len(res.Port.TrunkVLANs) != 2 || res.Before.Mode != "access" || !res.Port.Uplink {
		t.Errorf("configure: %+v", res)
	}
	l, _ := e.audit.Query(ctx, audit.Filter{Action: switches.AuditPortUpdate})
	if len(l) != 1 || l[0].Actor != "netops" || l[0].Details["workflowInstance"] != "wf-1" || l[0].Result != audit.ResultSuccess {
		t.Errorf("audit: %+v", l)
	}

	// The undo restores mode, VLAN and description.
	undo, err := acts[switches.ActionPortConfigure].UndoInput(in, out)
	if err != nil {
		t.Fatal(err)
	}
	u := undo.(switches.PortConfigureInput)
	if u.Enabled != nil || u.Description == nil || *u.Description != before.Description || *u.Mode != "access" || *u.VLAN != 10 || u.TrunkVLANs != nil {
		t.Errorf("undo: %+v", u)
	}
	if _, err := acts[switches.ActionPortConfigure].Run(ctx, rc, undo); err != nil {
		t.Fatal(err)
	}
	out, _ = acts[switches.ActionPortGet].Run(ctx, rc, switches.PortRef{Switch: "sw1", Port: "1/1/5"})
	if p := out.(switches.PortOutput); p.Mode != "access" || p.VLAN != 10 || p.Description != before.Description {
		t.Errorf("after undo: %+v", p)
	}

	// The undo of a trunk change restores the allowed VLANs; all VLANs is an empty list.
	trunk := switches.PortConfigureOutput{Before: switches.PortOutput{}}
	trunk.Before.Mode, trunk.Before.VLAN, trunk.Before.AllVLANs = "trunk", 1, true
	undo, _ = acts[switches.ActionPortConfigure].UndoInput(map[string]any{"switch": "sw1", "port": "1/1/1", "enabled": false, "vlan": 10}, trunk)
	if u := undo.(switches.PortConfigureInput); u.Enabled == nil || *u.Enabled || u.TrunkVLANs == nil || len(*u.TrunkVLANs) != 0 || u.Description != nil {
		t.Errorf("trunk undo: %+v", u)
	}
}

func TestPortActionErrors(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	acts := e.actions(t)
	get, configure := acts[switches.ActionPortGet], acts[switches.ActionPortConfigure]
	tests := []struct {
		name, user string
		act        action.Action
		input      map[string]any
		code       string
	}{
		{"unknown switch", "admin", get, map[string]any{"switch": "sw9", "port": "1/1/1"}, action.ErrNotFound},
		{"invisible switch", "viewer", get, map[string]any{"switch": "sw2", "port": "1/1/1"}, action.ErrNotFound},
		{"unknown port", "admin", get, map[string]any{"switch": "sw1", "port": "9/9/9"}, action.ErrNotFound},
		{"unreadable port", "ports", get, map[string]any{"switch": "sw1", "port": "1/1/2"}, action.ErrForbidden},
		{"login fails", "admin", get, map[string]any{"switch": "sw2", "port": "1/1/1"}, action.ErrUnavailable},
		{"unknown field", "admin", get, map[string]any{"switch": "sw1", "port": "1/1/1", "vlan": 3}, action.ErrInvalid},
		{"nothing", "admin", configure, map[string]any{"switch": "sw1", "port": "1/1/5"}, action.ErrInvalid},
		{"operate only", "operator", configure, map[string]any{"switch": "sw1", "port": "1/1/3", "description": "x"}, action.ErrForbidden},
		{"unknown vlan", "admin", configure, map[string]any{"switch": "sw1", "port": "1/1/5", "vlan": 99}, action.ErrInvalid},
		{"configure unknown port", "admin", configure, map[string]any{"switch": "sw1", "port": "9/9/9", "enabled": true}, action.ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.act.Run(ctx, runContext(t, tc.user), tc.input)
			if code := action.Code(err); err == nil || code != tc.code {
				t.Errorf("error %v (%s), want %s", err, code, tc.code)
			}
		})
	}

	// Enabling needs only operate.
	if _, err := configure.Run(ctx, runContext(t, "operator"), map[string]any{"switch": "sw1", "port": "1/1/3", "enabled": false}); err != nil {
		t.Errorf("operator: %v", err)
	}
	// A change the switch rejects.
	e.sw1.FailNext("PUT", "/system/interfaces/1/1/5", 400)
	_, err := configure.Run(ctx, runContext(t, "admin"), map[string]any{"switch": "sw1", "port": "1/1/5", "description": "x"})
	if action.Code(err) != action.ErrInvalid || !strings.Contains(err.Error(), "rejected") {
		t.Errorf("rejected: %v", err)
	}
	e.sw1.FailNext("GET", "/system/interfaces/1/1/5", 500)
	if _, err := get.Run(ctx, runContext(t, "admin"), map[string]any{"switch": "sw1", "port": "1/1/5"}); action.Code(err) != action.ErrBackend {
		t.Errorf("backend: %v", err)
	}
}

func TestMACFindAction(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	find := e.actions(t)[switches.ActionMACFind]

	out, err := find.Run(ctx, runContext(t, "admin"), map[string]any{"mac": "BC-24-11"})
	if err != nil {
		t.Fatal(err)
	}
	res := out.(switches.MACFindOutput)
	// The access port is the result; sw2 can't log in.
	if !res.Found || res.Switch != "sw1" || res.Port != "1/1/2" || res.VLAN == 0 || len(res.Results) != 2 || len(res.Errors) != 1 {
		t.Errorf("%+v", res)
	}
	out, err = find.Run(ctx, runContext(t, "admin"), map[string]any{"mac": "bc2411", "switch": "sw1"})
	if err != nil || len(out.(switches.MACFindOutput).Errors) != 0 {
		t.Errorf("sw1: %+v %v", out, err)
	}
	out, err = find.Run(ctx, runContext(t, "admin"), map[string]any{"mac": "00:00:5e:00:53:99"})
	if err != nil || out.(switches.MACFindOutput).Found {
		t.Errorf("not found: %+v %v", out, err)
	}
	for _, c := range []struct {
		user  string
		input map[string]any
		code  string
	}{
		{"admin", map[string]any{"mac": "bc2"}, action.ErrInvalid},
		{"admin", map[string]any{"mac": "xyz1"}, action.ErrInvalid},
		{"admin", map[string]any{"mac": "bc2411", "switch": "sw2"}, action.ErrUnavailable},
		{"viewer", map[string]any{"mac": "bc2411", "switch": "sw2"}, action.ErrNotFound},
	} {
		if _, err := find.Run(ctx, runContext(t, c.user), c.input); action.Code(err) != c.code {
			t.Errorf("%v: %v, want %s", c.input, err, c.code)
		}
	}
}

func TestVLANActions(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	acts := e.actions(t)
	create, del := acts[switches.ActionVLANCreate], acts[switches.ActionVLANDelete]
	rc := runContext(t, "netops")
	in := map[string]any{"switch": "sw1", "id": 4001, "name": "lab net"}
	out, err := create.Run(ctx, rc, in)
	if v := out.(switches.VLANOutput); err != nil || !v.Changed || !v.Saved || v.Name != "lab net" {
		t.Fatalf("create: %+v %v", out, err)
	}
	// Again: nothing changes, and there is nothing to undo.
	again, err := create.Run(ctx, rc, in)
	if err != nil || again.(switches.VLANOutput).Changed {
		t.Errorf("create again: %+v %v", again, err)
	}
	if _, err := create.UndoInput(in, again); !errors.Is(err, action.ErrNothingToUndo) {
		t.Errorf("undo of nothing: %v", err)
	}
	undo, err := create.UndoInput(in, out)
	if err != nil || undo != (switches.VLANRef{Switch: "sw1", ID: 4001}) {
		t.Fatalf("undo: %+v %v", undo, err)
	}
	for _, want := range []bool{true, false} {
		if res, err := del.Run(ctx, rc, undo); err != nil || res.(switches.VLANOutput).Changed != want {
			t.Errorf("delete: %+v %v, want changed %v", res, err, want)
		}
	}
	for _, a := range []string{switches.AuditVLANCreate, switches.AuditVLANDelete} {
		if l, _ := e.audit.Query(ctx, audit.Filter{Action: a}); len(l) != 1 || l[0].Details["workflowInstance"] != "wf-1" {
			t.Errorf("%s: %+v", a, l)
		}
	}
	for _, c := range []struct {
		name, user string
		act        action.Action
		input      map[string]any
		code       string
	}{
		{"other name", "admin", create, map[string]any{"switch": "sw1", "id": 20, "name": "other"}, action.ErrConflict},
		{"no permission", "netops", create, map[string]any{"switch": "sw1", "id": 30, "name": "x"}, action.ErrForbidden},
		{"invalid name", "netops", create, map[string]any{"switch": "sw1", "id": 4002, "name": "a;b"}, action.ErrInvalid},
		{"vlan 1", "admin", del, map[string]any{"switch": "sw1", "id": 1}, action.ErrInvalid},
		{"in use", "admin", del, map[string]any{"switch": "sw1", "id": 20}, action.ErrConflict},
		{"unknown switch", "admin", del, map[string]any{"switch": "nope", "id": 20}, action.ErrNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := c.act.Run(ctx, runContext(t, c.user), c.input); action.Code(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}
}
