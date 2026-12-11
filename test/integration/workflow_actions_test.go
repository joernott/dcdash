// SPDX-License-Identifier: GPL-3.0-or-later

//go:build integration

package integration

import (
	"testing"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/store"
)

// TestBindRecordActions runs the DNS actions of workflows (task 24.5.1) against bind9: create
// an A record, undo it with the undo action, and delete it again (idempotent).
func TestBindRecordActions(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p := bindProvider(t)
	svc := dns.NewService([]dns.Provider{p}, audit.New(st.DB(), zerolog.Nop()), zerolog.Nop())
	reg := action.NewRegistry()
	reg.Register(svc.Actions()...)
	create, _ := reg.Get("dns.record.create")
	del, _ := reg.Get("dns.record.delete")
	set, _ := rbac.ParseSet([]string{"dns:bind-it:" + staticZone + ":write"})
	rc := action.RunContext{Subject: &rbac.Subject{Username: "wf-user", Permissions: set},
		Audit: audit.Entry{Actor: "wf-user", ActorSource: "ldap", Details: map[string]any{"workflowInstance": "wf-it"}}}

	name := "wf-" + randomLabel()
	in := map[string]any{"provider": "bind-it", "zone": staticZone, "name": name, "type": "A", "content": "192.0.2.99", "ttl": 300}
	out, err := create.Run(ctx, rc, in)
	if err != nil {
		t.Fatal(err)
	}
	rec := out.(dns.RecordOutput)
	if rec.Name != name+"."+staticZone || rec.ID == "" {
		t.Fatalf("created %+v", rec)
	}
	rs, err := p.Records(ctx, staticZone)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := findRecord(rs, rec.Name, "A"); !ok || r.Content != "192.0.2.99" {
		t.Fatalf("record not in the zone: %+v", r)
	}
	// A second create of the same record is a conflict, not a duplicate.
	if _, err := create.Run(ctx, rc, in); action.Code(err) != action.ErrConflict {
		t.Errorf("duplicate: %v", err)
	}

	undo, err := create.UndoInput(in, out)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		res, err := del.Run(ctx, rc, undo)
		if err != nil || res.(dns.DeleteOutput).Deleted != want {
			t.Errorf("delete %d: %+v, %v", i, res, err)
		}
	}
	rs, _ = p.Records(ctx, staticZone)
	if _, ok := findRecord(rs, rec.Name, "A"); ok {
		t.Error("record not deleted")
	}

	// Without permission on the zone the action is forbidden.
	rc.Subject = &rbac.Subject{Username: "nobody"}
	if _, err := create.Run(ctx, rc, in); action.Code(err) != action.ErrForbidden {
		t.Errorf("forbidden: %v", err)
	}
}
