// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// AuditTaskComplete is written when a user completes a user task; it names the fields, not
// their values.
const AuditTaskComplete = "workflow.task.complete"

// ErrNoTask means that the token doesn't wait for a form (any more).
var ErrNoTask = errors.New("no open task")

// UserTask is a user task that waits for its form.
type UserTask struct {
	Instance string `json:"instance"`
	Workflow string `json:"workflow"`
	// Title is the title of the workflow, Name the name of the task.
	Title   Text      `json:"title"`
	Token   string    `json:"token"`
	Element string    `json:"element"`
	Name    Text      `json:"name,omitempty"`
	Form    string    `json:"form"`
	Since   time.Time `json:"since"`
	Started time.Time `json:"started"`
}

// TaskForm is an open task with its form and the values the form starts with.
type TaskForm struct {
	UserTask
	Definition *form.Form     `json:"definition"`
	Values     map[string]any `json:"values"`
}

// CompleteRequest completes a user task.
type CompleteRequest struct {
	Instance, Token string
	// User must be the user who started the instance (ADR 0011, decision W4).
	User   string
	Values map[string]any
	// Sources loads the options of data sources with the user's permissions.
	Sources form.Sources
	Audit   audit.Entry
}

// enterUserTask lets a token wait for the form of its user task; timer boundary events can
// end the wait.
func (e *Engine) enterUserTask(r *live, t *Token, el *Element) {
	t.State, t.Since = TokenUser, e.now().UTC()
	e.setDeadline(r, t, el)
}

// userTask returns the open task of a token. Call with e.mu held.
func (r *live) userTask(t *Token) UserTask {
	el := r.def.byID[t.Element]
	return UserTask{Instance: r.inst.ID, Workflow: r.inst.Workflow, Title: r.def.Title, Token: t.ID, Element: el.ID,
		Name: el.Name, Form: el.Form, Since: t.Since, Started: r.inst.Started}
}

// Tasks returns the open user tasks of the instances a user started, the oldest first.
func (e *Engine) Tasks(user string) []UserTask {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []UserTask{}
	for _, r := range e.runs {
		if r.inst.Starter.Username != user {
			continue
		}
		for _, t := range r.tokens {
			if t.State == TokenUser {
				out = append(out, r.userTask(t))
			}
		}
	}
	slices.SortFunc(out, func(a, b UserTask) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Instance, b.Instance), cmp.Compare(a.Token, b.Token))
	})
	return out
}

// openTask finds the open task of a user: ErrNotFound if the instance doesn't exist or the
// user didn't start it, ErrEnded, or ErrNoTask. Call with e.mu held.
func (e *Engine) openTask(ctx context.Context, id, token, user string) (*live, *Token, *form.Form, error) {
	r, err := e.active(ctx, id)
	if errors.Is(err, ErrEnded) {
		if s, gerr := e.store.Get(ctx, id); gerr == nil && s.Instance.Starter.Username != user {
			return nil, nil, nil, ErrNotFound
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if r.inst.Starter.Username != user {
		return nil, nil, nil, ErrNotFound
	}
	t := r.token(token)
	if t == nil || t.State != TokenUser {
		return nil, nil, nil, ErrNoTask
	}
	f, ok := r.def.Form(r.def.byID[t.Element].Form)
	if !ok {
		return nil, nil, nil, ErrNoTask
	}
	return r, t, f, nil
}

// defaults evaluates the default values of a task's form; a default that fails is left
// out. Call with e.mu held.
func (e *Engine) defaults(r *live, t *Token) map[string]any {
	out := map[string]any{}
	env := r.env()
	for name, ev := range r.def.defaults[t.Element] {
		v, err := ev(env)
		if err != nil {
			e.log.Debug().Err(err).Str("instance", r.inst.ID).Str("field", name).Msg("default value of a form field")
			continue
		}
		out[name] = v
	}
	return out
}

// Task returns an open task of a user with its form and its start values.
func (e *Engine) Task(ctx context.Context, id, token, user string) (TaskForm, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, t, f, err := e.openTask(ctx, id, token, user)
	if err != nil {
		return TaskForm{}, err
	}
	values := e.defaults(r, t)
	for _, el := range f.Elements {
		if _, ok := values[el.Name]; !ok && el.Default != nil && el.HasValue() {
			values[el.Name] = el.Default
		}
	}
	return TaskForm{UserTask: r.userTask(t), Definition: f, Values: values}, nil
}

// CompleteTask checks the submitted values of a task's form, sets the instance variables
// (secret fields stay encrypted) and continues the instance. Invalid values are an
// InputError wrapping form.Errors.
func (e *Engine) CompleteTask(ctx context.Context, req CompleteRequest) error {
	e.mu.Lock()
	r, t, f, err := e.openTask(ctx, req.Instance, req.Token, req.User)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	defaults, gen := e.defaults(r, t), t.gen
	e.mu.Unlock()

	// The data sources ask the systems: not under the lock.
	values, err := f.Validate(ctx, req.Values, form.Options{Defaults: defaults, Sources: req.Sources})
	if err != nil {
		var fe form.Errors
		if errors.As(err, &fe) {
			return &InputError{Err: err}
		}
		return err
	}
	vars := map[string]any{}
	for _, name := range f.Fields() {
		vars[name] = values[name] // nil for fields hidden by their conditions
	}
	vars, err = jsonMap(vars)
	if err != nil {
		return &InputError{Err: err}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	r, t, _, err = e.openTask(ctx, req.Instance, req.Token, req.User)
	if err != nil {
		return err
	}
	if t.gen != gen {
		return ErrNoTask // a timer ended the wait meanwhile, and the token waits again
	}
	if err := r.setVars(vars); err != nil {
		return &InputError{Err: err}
	}
	for _, s := range f.SecretFields() {
		if !slices.Contains(r.inst.SecretVars, s) {
			r.inst.SecretVars = append(r.inst.SecretVars, s)
		}
	}
	el := r.def.byID[t.Element]
	base := req.Audit
	base.Details = map[string]any{"workflowInstance": r.inst.ID}
	e.audit.RecordFor(ctx, base, AuditTaskComplete, target(r), audit.ResultSuccess,
		map[string]any{"element": el.ID, "form": f.Name, "fields": f.Fields()})
	r.record(e, t, EventCompleted, "", "")
	e.move(r, t, el.Next)
	e.advance(r)
	return nil
}
