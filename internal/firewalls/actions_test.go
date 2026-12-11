// SPDX-License-Identifier: GPL-3.0-or-later

package firewalls_test

import (
	"context"
	"slices"
	"testing"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/firewalls"
	"github.com/joernott/dcdash/internal/firewalls/opnsense/opnfake"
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

func aliasActions(t *testing.T, e *apiEnv) (add, remove action.Action) {
	t.Helper()
	reg := action.NewRegistry()
	reg.Register(e.svc.Actions()...)
	add, ok1 := reg.Get(firewalls.ActionAliasAdd)
	remove, ok2 := reg.Get(firewalls.ActionAliasRemove)
	if !ok1 || !ok2 {
		t.Fatal("actions not registered")
	}
	return add, remove
}

func TestAliasActions(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	add, remove := aliasActions(t, e)
	rc := runContext(t, "admin")

	// 192.0.2.10 is in the alias already; 2001:DB8::7 is written canonically.
	in := map[string]any{"firewall": "fw1", "alias": "webservers", "entries": []string{"192.0.2.10", " 2001:DB8::7 ", "192.0.2.12", "192.0.2.12"}}
	out, err := add.Run(ctx, rc, in)
	if err != nil {
		t.Fatal(err)
	}
	res := out.(firewalls.AliasChange)
	if !slices.Equal(res.Changed, []string{"2001:db8::7", "192.0.2.12"}) || len(res.Content) != 4 || e.fw1.Applied["firewall"] != 1 {
		t.Errorf("add: %+v %v", res, e.fw1.Applied)
	}
	if got := e.fw1.Aliases[0].Content; !slices.Equal(got, []string{"192.0.2.10", "192.0.2.11", "2001:db8::7", "192.0.2.12"}) {
		t.Errorf("alias: %v", got)
	}
	l := e.audited(t, firewalls.AuditAliasUpdate)
	if len(l) != 1 || l[0].Actor != "admin" || l[0].Details["workflowInstance"] != "wf-1" || l[0].Target != "fw1/alias/webservers" {
		t.Errorf("audit: %+v", l)
	}

	// Adding again changes nothing and applies nothing.
	if out, err := add.Run(ctx, rc, in); err != nil || len(out.(firewalls.AliasChange).Changed) != 0 || e.fw1.Applied["firewall"] != 1 {
		t.Errorf("again: %+v %v", out, err)
	}

	// The undo removes only the added entries.
	undo, err := add.UndoInput(in, res)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := remove.Run(ctx, rc, undo); err != nil {
		t.Fatal(err)
	}
	if got := e.fw1.Aliases[0].Content; !slices.Equal(got, []string{"192.0.2.10", "192.0.2.11"}) {
		t.Errorf("after undo: %v", got)
	}
	out, err = remove.Run(ctx, rc, map[string]any{"firewall": "fw1", "alias": "webservers", "entries": []string{"192.0.2.99"}})
	if err != nil || len(out.(firewalls.AliasChange).Changed) != 0 {
		t.Errorf("remove missing: %+v %v", out, err)
	}
}

func TestAliasActionErrors(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	add, _ := aliasActions(t, e)
	e.fw1.Aliases = append(e.fw1.Aliases, opnfake.Alias{UUID: "a-9", Name: "countries", Type: "geoip", Content: []string{"AT"}})
	for _, c := range []struct {
		name, user string
		input      map[string]any
		code       string
	}{
		{"unknown firewall", "admin", map[string]any{"firewall": "fw9", "alias": "webservers", "entries": []string{"192.0.2.1"}}, action.ErrNotFound},
		{"invisible firewall", "viewer", map[string]any{"firewall": "fw2", "alias": "webservers", "entries": []string{"192.0.2.1"}}, action.ErrNotFound},
		{"no permission", "netops", map[string]any{"firewall": "fw1", "alias": "webservers", "entries": []string{"192.0.2.1"}}, action.ErrForbidden},
		{"unknown alias", "admin", map[string]any{"firewall": "fw1", "alias": "nothing", "entries": []string{"192.0.2.1"}}, action.ErrNotFound},
		{"read-only type", "admin", map[string]any{"firewall": "fw1", "alias": "countries", "entries": []string{"192.0.2.1"}}, action.ErrInvalid},
		{"login fails", "admin", map[string]any{"firewall": "fw2", "alias": "webservers", "entries": []string{"192.0.2.1"}}, action.ErrUnavailable},
		{"unknown field", "admin", map[string]any{"firewall": "fw1", "alias": "webservers", "entry": "192.0.2.1"}, action.ErrInvalid},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := add.Run(ctx, runContext(t, c.user), c.input); action.Code(err) != c.code {
				t.Errorf("%v, want %s", err, c.code)
			}
		})
	}
	// The firewall refuses the change.
	e.fw1.FailNext("POST", "/firewall/alias/set_item/a-1", 500)
	_, err := add.Run(ctx, runContext(t, "admin"), map[string]any{"firewall": "fw1", "alias": "webservers", "entries": []string{"192.0.2.1"}})
	if action.Code(err) != action.ErrInvalid {
		t.Errorf("refused: %v", err)
	}
	if l := e.audited(t, firewalls.AuditAliasUpdate); len(l) != 1 || l[0].Result != audit.ResultFailure {
		t.Errorf("audit: %+v", l)
	}
}
