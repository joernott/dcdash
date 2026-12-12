// SPDX-License-Identifier: GPL-3.0-or-later

// Package action is the registry of the actions that workflows can run (ADR 0011,
// "Actions"). A module describes each action with a Spec, which is static, so that
// "dcdash workflow validate" knows the actions without a running dcdash, and binds it to
// its service with Bind when dcdash starts.
package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/rbac"
)

// Spec describes an action.
type Spec struct {
	// ID names the action: <module>.<object>.<verb>, e.g. dns.record.create.
	ID string
	// Description says what the action does, for the documentation.
	Description string
	// Input and Output are zero values of the input and output types (structs with json
	// tags); they define the fields of the action.
	Input  any
	Output any
	// Idempotent actions can run again with the same input without harm: they can be
	// polled, and they are started again after a restart that interrupted them.
	Idempotent bool
	// Undo is the ID of the action that undoes this one, if any; its input is made by
	// Action.UndoInput from the input and the output of this action.
	Undo string
	// Secrets are the JSON names of top-level input fields that hold secrets (passwords,
	// keys): the engine shows their values as [secret] and keeps them encrypted (ADR 0011).
	Secrets []string
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][A-Za-z0-9]*){1,3}$`)

// RunContext is what an action knows about its caller.
type RunContext struct {
	// Subject is the user (or the run_as role) the action runs for; its permissions are
	// checked by the action.
	Subject *rbac.Subject
	// Audit is the base of the action's audit entries: actor, source, client IP; Details
	// carries the workflow instance.
	Audit audit.Entry
	// Progress reports what the action is doing, e.g. the ID of a Proxmox task; may be nil.
	Progress func(string)
}

// Report calls Progress if it is set.
func (rc RunContext) Report(msg string) {
	if rc.Progress != nil {
		rc.Progress(msg)
	}
}

// Entry returns a copy of the base audit entry for action, target and result.
func (rc RunContext) Entry(action, target string) audit.Entry {
	e := rc.Audit
	e.Action, e.Target, e.Result = action, target, audit.ResultSuccess
	e.Details = map[string]any{}
	for k, v := range rc.Audit.Details {
		e.Details[k] = v
	}
	return e
}

// Action is an action bound to the service that runs it.
type Action struct {
	Spec
	run func(ctx context.Context, rc RunContext, input json.RawMessage) (any, error)
	// undoInput makes the input of the Undo action.
	undoInput func(input, output json.RawMessage) (any, error)
}

// Bind binds a spec to the function that runs it. The input is decoded strictly into I;
// unknown fields are an error with the code ErrInvalid.
func Bind[I, O any](spec Spec, run func(ctx context.Context, rc RunContext, in I) (O, error)) Action {
	return Action{Spec: spec, run: func(ctx context.Context, rc RunContext, raw json.RawMessage) (any, error) {
		in, err := decode[I](raw)
		if err != nil {
			return nil, err
		}
		return run(ctx, rc, in)
	}}
}

// ErrNothingToUndo is returned by the undo function of WithUndo when the run changed
// nothing (for example a VLAN that existed already): the engine counts the completion as
// compensated without running the undo action.
var ErrNothingToUndo = errors.New("nothing to undo")

// WithUndo sets how the input of the undo action is made from the input and output of
// this action.
func WithUndo[I, O any](a Action, undo func(in I, out O) (any, error)) Action {
	a.undoInput = func(input, output json.RawMessage) (any, error) {
		in, err := decode[I](input)
		if err != nil {
			return nil, err
		}
		var out O
		if err := json.Unmarshal(output, &out); err != nil {
			return nil, fmt.Errorf("output: %w", err)
		}
		return undo(in, out)
	}
	return a
}

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, Errorf(ErrInvalid, "input: %v", err)
	}
	return v, nil
}

// Run runs the action with a JSON-like input (as workflows produce it) and returns its
// output as the action's own type; the engine turns it into JSON-like values.
func (a Action) Run(ctx context.Context, rc RunContext, input any) (any, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, Errorf(ErrInvalid, "input: %v", err)
	}
	return a.run(ctx, rc, raw)
}

// UndoInput returns the input of the undo action for an input and output of this action.
func (a Action) UndoInput(input, output any) (any, error) {
	if a.Undo == "" || a.undoInput == nil {
		return nil, fmt.Errorf("%s can't be undone", a.ID)
	}
	in, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(output)
	if err != nil {
		return nil, err
	}
	return a.undoInput(in, out)
}

// Error codes of actions: error boundary events match them (ADR 0011).
const (
	ErrInvalid     = "invalid"     // the input is wrong
	ErrForbidden   = "forbidden"   // the subject lacks a permission
	ErrNotFound    = "not_found"   // the object doesn't exist
	ErrConflict    = "conflict"    // it exists already, or changed in the meantime
	ErrUnavailable = "unavailable" // the backend can't be reached
	ErrBackend     = "backend"     // the backend failed or refused
)

// Error is an error of an action with its code.
type Error struct {
	Code string
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// Errorf returns an error with a code.
func Errorf(code, format string, args ...any) error {
	return &Error{Code: code, Err: fmt.Errorf(format, args...)}
}

// Wrap gives an error a code, unless it is nil or has one.
func Wrap(code string, err error) error {
	var ae *Error
	if err == nil || errors.As(err, &ae) {
		return err
	}
	return &Error{Code: code, Err: err}
}

// Code returns the code of an error: its own, ErrForbidden for a denied permission,
// otherwise ErrBackend.
func Code(err error) string {
	var (
		ae *Error
		de *rbac.DeniedError
	)
	switch {
	case errors.As(err, &ae):
		return ae.Code
	case errors.As(err, &de):
		return ErrForbidden
	}
	return ErrBackend
}

// Registry holds the bound actions.
type Registry struct {
	mu      sync.RWMutex
	actions map[string]Action
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{actions: map[string]Action{}} }

// Register adds actions. An invalid or duplicate ID is a programming error and panics.
func (r *Registry) Register(actions ...Action) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range actions {
		if err := a.check(); err != nil {
			panic(err)
		}
		if _, dup := r.actions[a.ID]; dup {
			panic("action " + a.ID + " registered twice")
		}
		r.actions[a.ID] = a
	}
}

// Get returns an action by its ID.
func (r *Registry) Get(id string) (Action, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.actions[id]
	return a, ok
}

// Specs returns the specs of the registered actions, sorted by ID.
func (r *Registry) Specs() []Spec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Spec, 0, len(r.actions))
	for _, a := range r.actions {
		out = append(out, a.Spec)
	}
	SortSpecs(out)
	return out
}

// SortSpecs sorts specs by ID.
func SortSpecs(specs []Spec) {
	slices.SortFunc(specs, func(a, b Spec) int { return strings.Compare(a.ID, b.ID) })
}

func (s Spec) check() error {
	switch {
	case !idPattern.MatchString(s.ID):
		return fmt.Errorf("action %q: invalid ID", s.ID)
	case s.Description == "":
		return fmt.Errorf("action %s: no description", s.ID)
	case reflect.TypeOf(s.Input) == nil || reflect.TypeOf(s.Input).Kind() != reflect.Struct:
		return fmt.Errorf("action %s: the input must be a struct", s.ID)
	}
	fields := jsonFields(reflect.TypeOf(s.Input))
	for _, f := range s.Secrets {
		if !slices.Contains(fields, f) {
			return fmt.Errorf("action %s: the secret %q is no input field", s.ID, f)
		}
	}
	return nil
}

// jsonFields returns the JSON names of the fields of a struct type, with the fields of
// embedded structs.
func jsonFields(t reflect.Type) []string {
	var out []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case name == "-":
		case f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct:
			out = append(out, jsonFields(f.Type)...)
		case !f.IsExported():
		case name == "":
			out = append(out, f.Name)
		default:
			out = append(out, name)
		}
	}
	return out
}

// Catalog answers which actions exist, by their specs: the registry of a running dcdash, or
// the specs of all modules for "dcdash workflow validate".
type Catalog interface {
	Spec(id string) (Spec, bool)
}

// Spec returns the spec of a registered action.
func (r *Registry) Spec(id string) (Spec, bool) {
	a, ok := r.Get(id)
	return a.Spec, ok
}

// Specs is a catalog of specs.
type Specs []Spec

// Spec returns a spec by its ID.
func (s Specs) Spec(id string) (Spec, bool) {
	i := slices.IndexFunc(s, func(x Spec) bool { return x.ID == id })
	if i < 0 {
		return Spec{}, false
	}
	return s[i], true
}
