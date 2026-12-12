// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/proxmox/pvefake"
	"github.com/joernott/dcdash/internal/rbac"
)

func actionContext(t *testing.T, user string) action.RunContext {
	t.Helper()
	set, err := rbac.ParseSet(provUsers[user])
	if err != nil {
		t.Fatal(err)
	}
	return action.RunContext{
		Subject: &rbac.Subject{Username: user, Permissions: set},
		Audit:   audit.Entry{Actor: user, ActorSource: "ldap", Details: map[string]any{"workflowInstance": "wf-1"}},
	}
}

func (e *provEnv) actions(t *testing.T) map[string]action.Action {
	t.Helper()
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	out := map[string]action.Action{}
	for _, s := range ActionSpecs() {
		a, ok := reg.Get(s.ID)
		if !ok {
			t.Fatalf("%s not registered", s.ID)
		}
		out[s.ID] = a
	}
	return out
}

func TestPowerActions(t *testing.T) {
	ctx := context.Background()
	e := newProvEnv(t)
	acts := e.actions(t)
	start, stop := acts[ActionGuestStart], acts[ActionGuestStop]
	rc := actionContext(t, "creator")
	guest := map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5100}

	out, err := start.Run(ctx, rc, guest)
	if err != nil || !out.(PowerOutput).Changed || out.(PowerOutput).Node != "pve1" {
		t.Fatalf("start: %+v %v", out, err)
	}
	if g, _ := e.fake.Guest("qemu", 5100); g.Status != "running" {
		t.Errorf("status %s", g.Status)
	}
	if out, err := start.Run(ctx, rc, guest); err != nil || out.(PowerOutput).Changed {
		t.Errorf("start again: %+v %v", out, err)
	}
	l := e.entries(t, "proxmox.guest.start")
	if len(l) != 1 || l[0].Actor != "creator" || l[0].Details["workflowInstance"] != "wf-1" || l[0].Target != "lab/qemu/5100" {
		t.Errorf("audit: %+v", l)
	}
	if out, err := stop.Run(ctx, rc, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5100, "shutdown": true}); err != nil ||
		!out.(PowerOutput).Changed {
		t.Errorf("shutdown: %+v %v", out, err)
	}
	if len(e.entries(t, "proxmox.guest.shutdown")) != 1 {
		t.Error("shutdown not audited")
	}
	if out, err := stop.Run(ctx, rc, guest); err != nil || out.(PowerOutput).Changed {
		t.Errorf("stop stopped: %+v %v", out, err)
	}

	for _, c := range []struct {
		name, user string
		input      map[string]any
		code       string
	}{
		{"read only", "viewer", guest, action.ErrForbidden},
		{"unknown cluster", "admin", map[string]any{"cluster": "nope", "type": "qemu", "vmid": 5100}, action.ErrNotFound},
		{"invisible cluster", "viewer", map[string]any{"cluster": "off", "type": "qemu", "vmid": 5100}, action.ErrNotFound},
		{"bad type", "admin", map[string]any{"cluster": "lab", "type": "vm", "vmid": 5100}, action.ErrInvalid},
		{"missing guest", "admin", map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5999}, action.ErrNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := start.Run(ctx, actionContext(t, c.user), c.input); action.Code(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}

	// Proxmox refuses the action.
	e.fake.Set(func(s *pvefake.Settings) { s.Denied = map[string]bool{"qemu/5100": true} })
	if _, err := start.Run(ctx, rc, guest); action.Code(err) != action.ErrBackend || !strings.Contains(err.Error(), "Permission check failed") {
		t.Errorf("refused: %v", err)
	}
}

func TestCreateAndDeleteActions(t *testing.T) {
	ctx := context.Background()
	e := newProvEnv(t)
	acts := e.actions(t)
	create, del := acts[ActionGuestCreate], acts[ActionGuestDelete]
	if s, _ := action.Specs(ActionSpecs()).Spec(ActionGuestCreate); !slices.Equal(s.Secrets, []string{"password"}) {
		t.Errorf("secrets: %v", s.Secrets)
	}
	rc := actionContext(t, "creator")
	in := map[string]any{"cluster": "lab", "type": "qemu", "source": "template", "template": 9000, "full": true, "storage": "local-lvm",
		"name": "app1", "cores": 2, "memory": 2048, "networks": []map[string]any{{"bridge": "vmbr0", "vlan": 100}},
		"password": "s3cret-pw", "start": true}
	out, err := create.Run(ctx, rc, in)
	if err != nil {
		t.Fatal(err)
	}
	g := out.(CreateOutput)
	if g.Cluster != "lab" || g.VMID < 5000 || g.VMID > 5999 || g.Name != "app1" || len(g.Networks) != 1 ||
		g.Networks[0].MAC == "" || g.Networks[0].VLAN != 100 || g.NetBox != "" {
		t.Fatalf("created: %+v", g)
	}
	l := e.entries(t, "proxmox.guest.create")
	if len(l) != 1 || l[0].Result != audit.ResultSuccess || l[0].Details["workflowInstance"] != "wf-1" || l[0].Details["passwordSet"] != true {
		t.Errorf("audit: %+v", l)
	}
	if fg, _ := e.fake.Guest("qemu", g.VMID); fg.Status != "running" {
		t.Errorf("not started: %+v", fg)
	}

	// The undo stops and deletes the guest; deleting it again finds nothing.
	undo, err := create.UndoInput(in, out)
	if err != nil || undo != (DeleteInput{Cluster: "lab", Type: "qemu", VMID: g.VMID, Stop: true, Purge: true}) {
		t.Fatalf("undo: %+v %v", undo, err)
	}
	res, err := del.Run(ctx, rc, undo)
	if err != nil || !res.(DeleteOutput).Deleted {
		t.Fatalf("delete: %+v %v", res, err)
	}
	if _, ok := e.fake.Guest("qemu", g.VMID); ok {
		t.Error("guest not deleted")
	}
	if res, err := del.Run(ctx, rc, undo); err != nil || res.(DeleteOutput).Deleted {
		t.Errorf("delete again: %+v %v", res, err)
	}
	if l := e.entries(t, "proxmox.guest.delete"); len(l) != 1 || l[0].Details["workflowInstance"] != "wf-1" {
		t.Errorf("delete audit: %+v", l)
	}

	for _, c := range []struct {
		name, user string
		act        action.Action
		input      map[string]any
		code       string
	}{
		{"running", "admin", del, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 101}, action.ErrConflict},
		{"delete read only", "viewer", del, map[string]any{"cluster": "lab", "type": "qemu", "vmid": 5100}, action.ErrForbidden},
		{"delete disabled", "other", del, map[string]any{"cluster": "off", "type": "qemu", "vmid": 5100}, action.ErrInvalid},
		{"create disabled", "other", create, map[string]any{"cluster": "off", "type": "lxc", "name": "x", "cores": 1, "memory": 512,
			"networks": []map[string]any{{"bridge": "vmbr0"}}}, action.ErrInvalid},
		{"create read only", "viewer", create, in, action.ErrForbidden},
		{"no networks", "creator", create, map[string]any{"cluster": "lab", "type": "qemu", "source": "template", "template": 9000,
			"name": "x", "cores": 1, "memory": 512}, action.ErrInvalid},
		{"invalid request", "creator", create, map[string]any{"cluster": "lab", "type": "qemu", "source": "template", "template": 9000,
			"name": "x", "cores": 99, "memory": 512, "networks": []map[string]any{{"bridge": "vmbr0"}}}, action.ErrInvalid},
		{"reservations are no input", "creator", create, map[string]any{"cluster": "lab", "type": "lxc", "name": "x",
			"reservations": []any{}}, action.ErrInvalid},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := c.act.Run(ctx, actionContext(t, c.user), c.input); action.Code(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}

	// A failed creation job is an error of the action.
	e.fake.Set(func(s *pvefake.Settings) { s.FailTasks = map[string]string{"resize": "disk full"} })
	in["disk"] = 20
	if _, err := create.Run(ctx, rc, in); action.Code(err) != action.ErrBackend || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("failed job: %v", err)
	}
}

func TestActionError(t *testing.T) {
	for _, c := range []struct {
		err  error
		code string
	}{
		{&TaskError{UPID: "x", ExitStatus: "boom"}, action.ErrBackend},
		{context.DeadlineExceeded, action.ErrUnavailable},
		{&requestError{429, "too_many_jobs", "too many"}, action.ErrUnavailable},
		{errGuestRunning, action.ErrConflict},
		{ErrUnavailable, action.ErrUnavailable},
	} {
		if got := action.Code(actionError(c.err)); got != c.code {
			t.Errorf("%v: %s, want %s", c.err, got, c.code)
		}
	}
	if actionError(nil) != nil {
		t.Error("nil")
	}
}

func TestGetAction(t *testing.T) {
	ctx := context.Background()
	e := newProvEnv(t)
	get := e.actions(t)[ActionGuestGet]
	out, err := get.Run(ctx, actionContext(t, "viewer"), map[string]any{"cluster": "lab", "type": "qemu", "vmid": 9000})
	g, _ := out.(GuestOutput)
	if err != nil || g.Name != "debian-ci" || g.Node != "pve2" || g.Status != "stopped" || len(g.Networks) != 1 ||
		g.Networks[0].MAC != "BC:24:11:00:00:09" || g.Networks[0].Name != "net0" {
		t.Fatalf("get: %+v %v", out, err)
	}
	for _, c := range []struct {
		user  string
		input map[string]any
		code  string
	}{
		{"other", map[string]any{"cluster": "lab", "type": "qemu", "vmid": 9000}, action.ErrNotFound},
		{"creator", map[string]any{"cluster": "lab", "type": "qemu", "vmid": 101}, action.ErrForbidden},
		{"viewer", map[string]any{"cluster": "lab", "type": "qemu", "vmid": 4242}, action.ErrNotFound},
	} {
		if _, err := get.Run(ctx, actionContext(t, c.user), c.input); action.Code(err) != c.code {
			t.Errorf("%s %v: %v, want %s", c.user, c.input, err, c.code)
		}
	}
}
