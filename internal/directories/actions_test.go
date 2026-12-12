// SPDX-License-Identifier: GPL-3.0-or-later

package directories_test

import (
	"context"
	"slices"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/directories"
	"github.com/joernott/dcdash/internal/rbac"
)

func TestGroupActions(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	get := func(id string) action.Action {
		a, ok := reg.Get(id)
		if !ok {
			t.Fatalf("%s not registered", id)
		}
		return a
	}
	create, del, members := get(directories.ActionGroupCreate), get(directories.ActionGroupDelete), get(directories.ActionGroupMembers)
	rc := func(user string) action.RunContext {
		set, _ := rbac.ParseSet(testUsers[user])
		return action.RunContext{Subject: &rbac.Subject{Username: user, Permissions: set},
			Audit: audit.Entry{Actor: user, Details: map[string]any{"workflowInstance": "wf-1"}}}
	}

	in := map[string]any{"directory": "lab", "ou": labOU, "name": "lab-web", "security": true, "description": "Web shop"}
	out, err := create.Run(ctx, rc("labops"), in)
	if err != nil {
		t.Fatal(err)
	}
	if g := out.(directories.GroupOutput); g.Name != "lab-web" || g.Directory != "lab" || g.DN == "" {
		t.Errorf("created: %+v", g)
	}
	if a := e.lastAudit(t); a.Action != directories.AuditGroupCreate || a.Details["workflowInstance"] != "wf-1" || a.Target != "lab/group/lab-web" {
		t.Errorf("audit: %+v", a)
	}

	// Members: existing members are no error, and nothing is written for them.
	mi := map[string]any{"directory": "lab", "group": "lab-web", "add": []string{"lab-alice"}}
	for range 2 {
		out, err = members.Run(ctx, rc("labops"), mi)
		if err != nil || !slices.Equal(out.(directories.GroupOutput).Members, []string{"lab-alice"}) {
			t.Fatalf("members: %+v %v", out, err)
		}
	}
	out, err = members.Run(ctx, rc("labops"), map[string]any{"directory": "lab", "group": "lab-web", "remove": []string{"lab-alice", "lab-root"}})
	if err != nil || len(out.(directories.GroupOutput).Members) != 0 {
		t.Errorf("remove: %+v %v", out, err)
	}

	undo, err := create.UndoInput(in, out)
	if err != nil || undo != (directories.GroupRef{Directory: "lab", Name: "lab-web"}) {
		t.Fatalf("undo: %+v %v", undo, err)
	}
	for _, want := range []bool{true, false} {
		res, err := del.Run(ctx, rc("labops"), undo)
		if err != nil || res.(directories.DeleteOutput).Deleted != want {
			t.Errorf("delete: %+v %v, want deleted %v", res, err, want)
		}
	}

	for _, c := range []struct {
		name, user string
		act        action.Action
		input      map[string]any
		code       string
	}{
		{"unknown directory", "labops", create, map[string]any{"directory": "nope", "ou": labOU, "name": "lab-x"}, action.ErrNotFound},
		{"invisible directory", "other", create, map[string]any{"directory": "lab", "ou": labOU, "name": "lab-x"}, action.ErrNotFound},
		{"name outside the permission", "labops", create, map[string]any{"directory": "lab", "ou": labOU, "name": "devs"}, action.ErrForbidden},
		{"unmanaged ou", "labops", create, map[string]any{"directory": "lab", "ou": usersCN, "name": "lab-x"}, action.ErrInvalid},
		{"exists", "labops", create, map[string]any{"directory": "lab", "ou": labOU, "name": "lab-admins"}, action.ErrConflict},
		{"protected group", "admin", members, map[string]any{"directory": "lab", "group": "Domain Admins", "add": []string{"lab-alice"}}, action.ErrForbidden},
		{"no change", "labops", members, map[string]any{"directory": "lab", "group": "lab-admins"}, action.ErrInvalid},
		{"read only", "viewer", del, map[string]any{"directory": "lab", "name": "lab-admins"}, action.ErrForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := c.act.Run(ctx, rc(c.user), c.input); action.Code(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}
}
