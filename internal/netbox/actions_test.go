// SPDX-License-Identifier: GPL-3.0-or-later

package netbox_test

import (
	"context"
	"errors"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/netbox/nbfake"
	"github.com/joernott/dcdash/internal/rbac"
)

func runContext(t *testing.T, perms ...string) action.RunContext {
	t.Helper()
	set, err := rbac.ParseSet(perms)
	if err != nil {
		t.Fatal(err)
	}
	return action.RunContext{
		Subject: &rbac.Subject{Username: "wf-user", Permissions: set},
		Audit:   audit.Entry{Actor: "wf-user", ActorSource: "ldap", Details: map[string]any{"workflowInstance": "wf-1"}},
	}
}

func TestGuestSyncAction(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t, nil)
	src := &sources{guests: []netbox.Guest{guest(), {Cluster: "lab", VMID: 5001, Name: "db1", MemoryMiB: 1024},
		{Cluster: "lab", VMID: 9001, Name: "tpl", Template: true}}}
	e.svc.SetSources(src, src, src)
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	sync, ok := reg.Get(netbox.ActionGuestSync)
	if !ok {
		t.Fatal("not registered")
	}

	// Write on the guest is enough, as is sync:write.
	writer := runContext(t, "proxmox:lab:qemu/5001:read", "proxmox:lab:qemu/5001:write")
	out, err := sync.Run(ctx, writer, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5001})
	if err != nil || out.(netbox.Result).Status != netbox.StatusOK {
		t.Fatalf("%+v %v", out, err)
	}
	l, _ := e.audit.Query(ctx, audit.Filter{Action: netbox.AuditApply})
	if len(l) != 1 || l[0].Target != "lab/qemu/5001" || l[0].Actor != "wf-user" || l[0].Details["workflowInstance"] != "wf-1" {
		t.Errorf("audit: %+v", l)
	}
	syncer := runContext(t, "netbox:netbox:sync:write", "proxmox:lab:*:read")
	if _, err := sync.Run(ctx, syncer, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5001}); err != nil {
		t.Errorf("sync:write: %v", err)
	}

	for _, c := range []struct {
		name  string
		rc    action.RunContext
		input map[string]any
		code  string
	}{
		{"bad type", syncer, map[string]any{"cluster": "lab", "type": "vm", "vmid": 5001}, action.ErrInvalid},
		{"unknown cluster", syncer, map[string]any{"cluster": "prod", "type": "qemu", "vmid": 5001}, action.ErrNotFound},
		{"unreadable guest", writer, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5000}, action.ErrNotFound},
		{"read only", runContext(t, "proxmox:lab:*:read"), map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5001}, action.ErrForbidden},
		{"missing guest", syncer, map[string]any{"cluster": "lab", "type": "lxc", "vmid": 5001}, action.ErrNotFound},
		{"template", syncer, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 9001}, action.ErrInvalid},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := sync.Run(ctx, c.rc, c.input); action.Code(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}

	// A failed write-back is an error of the action.
	e.fake.FailNext("PATCH", nbfake.VMs, 500)
	if _, err := sync.Run(ctx, syncer, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5001}); action.Code(err) != action.ErrBackend {
		t.Errorf("failed write-back: %v", err)
	}
}

func TestTagActions(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t, nil)
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	create, _ := reg.Get(netbox.ActionTagCreate)
	del, _ := reg.Get(netbox.ActionTagDelete)
	rc := runContext(t, "netbox:netbox:sync:write")
	in := map[string]any{"slug": "webshop-2", "name": "Webshop 2", "color": "2196f3"}
	out, err := create.Run(ctx, rc, in)
	if tag := out.(netbox.TagOutput); err != nil || !tag.Changed || tag.ID == 0 {
		t.Fatalf("create: %+v %v", out, err)
	}
	again, err := create.Run(ctx, rc, in)
	if err != nil || again.(netbox.TagOutput).Changed {
		t.Errorf("again: %+v %v", again, err)
	}
	if _, err := create.UndoInput(in, again); !errors.Is(err, action.ErrNothingToUndo) {
		t.Errorf("undo of an existing tag: %v", err)
	}
	undo, err := create.UndoInput(in, out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if res, err := del.Run(ctx, rc, undo); err != nil || res.(netbox.TagOutput).Changed != want {
			t.Errorf("delete: %+v %v, want changed %v", res, err, want)
		}
	}
	for _, a := range []string{netbox.ActionTagCreate, netbox.ActionTagDelete} {
		if l, _ := e.audit.Query(ctx, audit.Filter{Action: a}); len(l) != 1 || l[0].Target != "netbox/tag/webshop-2" ||
			l[0].Details["workflowInstance"] != "wf-1" {
			t.Errorf("%s: %+v", a, l)
		}
	}
	for name, c := range map[string]struct {
		perms []string
		input map[string]any
		code  string
	}{
		"read only":   {[]string{"netbox:netbox:sync:read"}, in, action.ErrForbidden},
		"invisible":   {[]string{"dns:*:*:admin"}, in, action.ErrNotFound},
		"invalid":     {[]string{"netbox:netbox:sync:write"}, map[string]any{"slug": "Web Shop"}, action.ErrInvalid},
		"dcdash tag":  {[]string{"netbox:netbox:sync:write"}, map[string]any{"slug": "dcdash"}, action.ErrInvalid},
		"wrong color": {[]string{"netbox:netbox:sync:write"}, map[string]any{"slug": "x", "color": "red"}, action.ErrInvalid},
	} {
		if _, err := create.Run(ctx, runContext(t, c.perms...), c.input); action.Code(err) != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	off := newAPIEnv(t, func(c *config.NetBox) { c.WriteBack = false })
	reg = action.NewRegistry()
	reg.Register(off.svc.Actions()...)
	create, _ = reg.Get(netbox.ActionTagCreate)
	if _, err := create.Run(ctx, rc, in); action.Code(err) != action.ErrInvalid {
		t.Errorf("without write-back: %v", err)
	}
}
