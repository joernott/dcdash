// SPDX-License-Identifier: GPL-3.0-or-later

package action

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/rbac"
)

type createIn struct {
	Zone string `json:"zone"`
	Name string `json:"name"`
	TTL  int    `json:"ttl"`
}

type createOut struct {
	ID string `json:"id"`
}

type deleteIn struct {
	Zone string `json:"zone"`
	ID   string `json:"id"`
}

func testActions(t *testing.T) (create, del Action) {
	t.Helper()
	create = Bind(Spec{ID: "test.record.create", Description: "Creates", Input: createIn{}, Output: createOut{}, Undo: "test.record.delete"},
		func(_ context.Context, rc RunContext, in createIn) (createOut, error) {
			if in.Name == "" {
				return createOut{}, Errorf(ErrInvalid, "name: required")
			}
			rc.Report("creating " + in.Name)
			return createOut{ID: in.Zone + "/" + in.Name + fmt.Sprint(in.TTL)}, nil
		})
	create = WithUndo(create, func(in createIn, out createOut) (any, error) {
		return deleteIn{Zone: in.Zone, ID: out.ID}, nil
	})
	del = Bind(Spec{ID: "test.record.delete", Description: "Deletes", Input: deleteIn{}, Idempotent: true},
		func(_ context.Context, _ RunContext, in deleteIn) (struct{}, error) { return struct{}{}, nil })
	return create, del
}

func TestRunAndUndo(t *testing.T) {
	create, del := testActions(t)
	var progress []string
	rc := RunContext{Progress: func(s string) { progress = append(progress, s) }}
	// Input as a workflow produces it: JSON-like values.
	out, err := create.Run(context.Background(), rc, map[string]any{"zone": "example.org", "name": "www", "ttl": 300})
	if err != nil {
		t.Fatal(err)
	}
	if out != (createOut{ID: "example.org/www300"}) || !reflect.DeepEqual(progress, []string{"creating www"}) {
		t.Errorf("out %#v, progress %v", out, progress)
	}

	undo, err := create.UndoInput(map[string]any{"zone": "example.org", "name": "www"}, out)
	if err != nil || undo != (deleteIn{Zone: "example.org", ID: "example.org/www300"}) {
		t.Errorf("undo %#v, %v", undo, err)
	}
	if _, err := del.UndoInput(nil, nil); err == nil {
		t.Error("delete has no undo")
	}
	RunContext{}.Report("no progress callback") // must not panic
}

func TestRunErrors(t *testing.T) {
	create, _ := testActions(t)
	ctx := context.Background()
	for name, in := range map[string]any{
		"unknown field": map[string]any{"zone": "z", "name": "n", "extra": "red"},
		"wrong type":    map[string]any{"zone": "z", "name": "n", "ttl": "long"},
		"not JSON":      func() {},
		"own check":     map[string]any{"zone": "z"},
	} {
		if _, err := create.Run(ctx, RunContext{}, in); Code(err) != ErrInvalid {
			t.Errorf("%s: %v (code %s)", name, err, Code(err))
		}
	}
	// Strict decoding also applies to the input of the undo action.
	if _, err := create.UndoInput(map[string]any{"zone": "z", "extra": 1}, createOut{}); err == nil {
		t.Error("undo with an unknown field")
	}
}

func TestCode(t *testing.T) {
	denied := &rbac.DeniedError{Permission: rbac.P("dns", "cf", "example.org", rbac.ActionWrite)}
	tests := []struct {
		err  error
		want string
	}{
		{Errorf(ErrNotFound, "no zone"), ErrNotFound},
		{fmt.Errorf("wrapped: %w", Errorf(ErrConflict, "exists")), ErrConflict},
		{denied, ErrForbidden},
		{fmt.Errorf("plan: %w", denied), ErrForbidden},
		{errors.New("connection refused"), ErrBackend},
		{Wrap(ErrUnavailable, errors.New("timeout")), ErrUnavailable},
		{Wrap(ErrUnavailable, Errorf(ErrNotFound, "kept")), ErrNotFound},
	}
	for _, tt := range tests {
		if got := Code(tt.err); got != tt.want {
			t.Errorf("Code(%v) = %s, want %s", tt.err, got, tt.want)
		}
	}
	if Wrap(ErrBackend, nil) != nil {
		t.Error("Wrap(nil) must be nil")
	}
	inner := errors.New("inner")
	if !errors.Is(Wrap(ErrBackend, inner), inner) {
		t.Error("Wrap must keep the error chain")
	}
}

func TestRunContextEntry(t *testing.T) {
	rc := RunContext{Audit: audit.Entry{Actor: "jo", ActorSource: "ldap", Details: map[string]any{"workflowInstance": "i1"}}}
	e := rc.Entry("dns.record.create", "cf/example.org")
	e.Details["name"] = "www"
	if e.Actor != "jo" || e.Action != "dns.record.create" || e.Target != "cf/example.org" || e.Result != audit.ResultSuccess ||
		e.Details["workflowInstance"] != "i1" {
		t.Errorf("entry %+v", e)
	}
	if _, leaked := rc.Audit.Details["name"]; leaked {
		t.Error("the entry shares its details with the base")
	}
}

type secretIn struct {
	createIn
	Password string `json:"password"`
	Key      string
	Ignored  string `json:"-"`
}

func TestSecrets(t *testing.T) {
	if f := jsonFields(reflect.TypeFor[secretIn]()); strings.Join(f, ",") != "zone,name,ttl,password,Key" {
		t.Errorf("fields %v", f)
	}
	s := Spec{ID: "test.x.p", Description: "x", Input: secretIn{}, Secrets: []string{"password", "Key"}}
	if err := s.check(); err != nil {
		t.Error(err)
	}
}

func TestRegistry(t *testing.T) {
	create, del := testActions(t)
	r := NewRegistry()
	r.Register(create, del)
	if a, ok := r.Get("test.record.create"); !ok || a.ID != create.ID {
		t.Errorf("get: %v %v", a.ID, ok)
	}
	if s, ok := r.Spec("test.record.delete"); !ok || !s.Idempotent {
		t.Errorf("spec: %+v %v", s, ok)
	}
	if _, ok := r.Spec("test.record.update"); ok {
		t.Error("unknown action found")
	}
	var ids []string
	for _, s := range r.Specs() {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "test.record.create,test.record.delete" {
		t.Errorf("specs %v", ids)
	}
	if s, ok := Specs(r.Specs()).Spec("test.record.create"); !ok || s.Undo != "test.record.delete" {
		t.Errorf("Specs.Spec: %+v %v", s, ok)
	}

	for name, a := range map[string]Action{
		"duplicate":      create,
		"bad ID":         Bind(Spec{ID: "Test", Description: "x", Input: createIn{}}, func(context.Context, RunContext, createIn) (any, error) { return nil, nil }),
		"no description": Bind(Spec{ID: "test.x.y", Input: createIn{}}, func(context.Context, RunContext, createIn) (any, error) { return nil, nil }),
		"input no struct": Bind(Spec{ID: "test.x.z", Description: "x", Input: "text"},
			func(context.Context, RunContext, createIn) (any, error) { return nil, nil }),
		"unknown secret": Bind(Spec{ID: "test.x.s", Description: "x", Input: createIn{}, Secrets: []string{"password"}},
			func(context.Context, RunContext, createIn) (any, error) { return nil, nil }),
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			r.Register(a)
		}()
	}
}
