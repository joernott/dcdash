// SPDX-License-Identifier: GPL-3.0-or-later

package dns_test

import (
	"context"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/dns"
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

func TestRecordActions(t *testing.T) {
	env := newAPIEnv(t)
	reg := action.NewRegistry()
	reg.Register(env.svc.Actions()...)
	create, _ := reg.Get("dns.record.create")
	del, _ := reg.Get("dns.record.delete")
	ctx := context.Background()
	rc := runContext(t, "editor")

	out, err := create.Run(ctx, rc, map[string]any{"provider": "cf", "zone": "example.org", "name": "app", "type": "A", "content": "192.0.2.7", "ttl": 300})
	if err != nil {
		t.Fatal(err)
	}
	rec := out.(dns.RecordOutput)
	if rec.Provider != "cf" || rec.Zone != "example.org" || rec.Name != "app.example.org" || rec.ID == "" {
		t.Errorf("created %+v", rec)
	}
	entries := env.entries(t, "dns.record.create")
	if len(entries) != 1 || entries[0].Actor != "editor" || entries[0].Details["workflowInstance"] != "wf-1" ||
		entries[0].Details["name"] != "app.example.org" || entries[0].Result != audit.ResultSuccess {
		t.Errorf("audit %+v", entries)
	}

	// The undo deletes the record; deleting it again finds nothing to delete.
	undo, err := create.UndoInput(map[string]any{"provider": "cf", "zone": "example.org", "name": "app", "type": "A", "content": "192.0.2.7"}, out)
	if err != nil || undo != (dns.RecordRef{Provider: "cf", Zone: "example.org", ID: rec.ID}) {
		t.Fatalf("undo %+v, %v", undo, err)
	}
	res, err := del.Run(ctx, rc, undo)
	if err != nil || !res.(dns.DeleteOutput).Deleted {
		t.Errorf("delete: %+v, %v", res, err)
	}
	res, err = del.Run(ctx, rc, undo)
	if err != nil || res.(dns.DeleteOutput).Deleted {
		t.Errorf("delete again: %+v, %v", res, err)
	}
	if n := len(env.entries(t, "dns.record.delete")); n != 1 {
		t.Errorf("%d delete entries, want 1 (nothing to delete the second time)", n)
	}
}

func TestRecordActionErrors(t *testing.T) {
	env := newAPIEnv(t)
	reg := action.NewRegistry()
	reg.Register(env.svc.Actions()...)
	create, _ := reg.Get("dns.record.create")
	del, _ := reg.Get("dns.record.delete")
	ctx := context.Background()
	tests := []struct {
		name, user string
		act        action.Action
		input      map[string]any
		code, msg  string
	}{
		{"forbidden zone", "editor", create, map[string]any{"provider": "cf", "zone": "example.net", "name": "a", "type": "A", "content": "192.0.2.1"}, action.ErrForbidden, "dns:cf:example.net:write"},
		{"read only", "viewer", del, map[string]any{"provider": "cf", "zone": "example.org", "id": "x"}, action.ErrForbidden, ""},
		{"unknown provider", "admin", create, map[string]any{"provider": "nope", "zone": "example.org", "name": "a", "type": "A", "content": "192.0.2.1"}, action.ErrInvalid, "unknown DNS provider"},
		{"bad record", "admin", create, map[string]any{"provider": "cf", "zone": "example.org", "name": "a", "type": "A", "content": "not-an-ip"}, action.ErrInvalid, ""},
		{"unknown field", "admin", create, map[string]any{"provider": "cf", "zone": "example.org", "label": "a"}, action.ErrInvalid, "unknown field"},
		{"missing zone", "admin", del, map[string]any{"provider": "cf", "zone": "example.com", "id": "x"}, action.ErrNotFound, ""},
		{"no id", "admin", del, map[string]any{"provider": "cf", "zone": "example.org"}, action.ErrInvalid, "id: required"},
		{"bad zone", "admin", del, map[string]any{"provider": "cf", "zone": "a b", "id": "x"}, action.ErrInvalid, "invalid zone name"},
		{"delete unknown provider", "admin", del, map[string]any{"provider": "nope", "zone": "example.org", "id": "x"}, action.ErrInvalid, "unknown DNS provider"},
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

func TestActionSpecs(t *testing.T) {
	env := newAPIEnv(t)
	specs := dns.ActionSpecs()
	actions := env.svc.Actions()
	if len(specs) != len(actions) {
		t.Fatalf("%d specs, %d actions", len(specs), len(actions))
	}
	for i, s := range specs {
		if actions[i].ID != s.ID {
			t.Errorf("action %d: %s, spec %s", i, actions[i].ID, s.ID)
		}
	}
}

func TestFindAction(t *testing.T) {
	env := newAPIEnv(t)
	reg := action.NewRegistry()
	reg.Register(env.svc.Actions()...)
	create, _ := reg.Get("dns.record.create")
	find, _ := reg.Get(dns.ActionRecordFind)
	ctx := context.Background()
	rc := runContext(t, "editor")
	for _, c := range []string{"192.0.2.7", "192.0.2.8"} {
		if _, err := create.Run(ctx, rc, map[string]any{"provider": "cf", "zone": "example.org", "name": "app", "type": "A", "content": c}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		input map[string]any
		want  int
	}{
		{map[string]any{"provider": "cf", "zone": "example.org", "name": "app"}, 2},
		{map[string]any{"provider": "cf", "zone": "example.org", "name": "APP.example.org.", "type": "a"}, 2},
		{map[string]any{"provider": "cf", "zone": "example.org", "name": "app", "content": "192.0.2.8"}, 1},
		{map[string]any{"provider": "cf", "zone": "example.org", "name": "nope"}, 0},
	} {
		out, err := find.Run(ctx, rc, c.input)
		if err != nil || len(out.(dns.FindOutput).Records) != c.want {
			t.Errorf("%v: %+v %v, want %d", c.input, out, err, c.want)
		}
	}
	if _, err := find.Run(ctx, runContext(t, "other"), map[string]any{"provider": "cf", "zone": "example.org"}); action.Code(err) != action.ErrForbidden {
		t.Errorf("without permission: %v", err)
	}
	if _, err := find.Run(ctx, rc, map[string]any{"provider": "nope", "zone": "example.org"}); action.Code(err) != action.ErrInvalid {
		t.Errorf("unknown provider: %v", err)
	}
}
