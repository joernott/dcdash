// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/joernott/dcdash/internal/audit"
)

// Instance states.
const (
	StateRunning   = "running"   // tokens run or wait
	StateIncident  = "incident"  // a token waits for a retry or a cancel
	StateCompleted = "completed" // no token is left
	StateCanceled  = "canceled"
)

// Token states.
const (
	TokenReady    = "ready"    // to be advanced by the engine
	TokenRunning  = "running"  // the action of its service task runs
	TokenWaiting  = "waiting"  // until Due: a timer, the next run of a poll or a retry
	TokenUser     = "user"     // a user task waits for its form
	TokenCalling  = "calling"  // a call activity waits for its child instance
	TokenJoining  = "joining"  // a parallel gateway waits for its other incoming flows
	TokenIncident = "incident" // stopped until a retry
)

// History events.
const (
	EventEntered     = "entered"
	EventCompleted   = "completed"
	EventFailed      = "failed" // an action failed; it is retried or an error event catches it
	EventIncident    = "incident"
	EventInterrupted = "interrupted" // a timer boundary event interrupted the task
	EventRetried     = "retried"
	EventCanceled    = "canceled"
	EventCompensated = "compensated" // the element is the compensated task
)

// Incident and error codes of the engine; actions add their own (action.ErrBackend, ...).
const (
	CodeExpression    = "expression"     // an expression failed
	CodeNoFlow        = "no_flow"        // no flow of an exclusive gateway matched
	CodeUnknownAction = "unknown_action" // the action isn't registered (module not configured)
	CodeUnknownCall   = "unknown_workflow"
	CodeStepLimit     = "step_limit"
	CodeLifetime      = "lifetime"
	CodeInterrupted   = "interrupted" // dcdash restarted while an action that can't be repeated ran
	CodeVariables     = "variables"   // the variables got too large
	CodeCanceled      = "canceled"    // a called instance was canceled
	CodeNotSupported  = "not_supported"
	CodeCompensation  = "compensation" // what undoes a task isn't available
)

// Starter is the user who started an instance.
type Starter struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName,omitempty"`
	// Source is where the user comes from (ldap, local, ...), as in the audit log; system
	// for an instance started by a trigger, which runs as Role (task 27.1).
	Source string `json:"source"`
	Role   string `json:"role,omitempty"`
	// Trigger is the kind of trigger that started the instance (schedule, webhook, event).
	Trigger string `json:"trigger,omitempty"`
	// Depth counts the instances before this one in a chain of events (task 27.5): 1 for
	// an instance started by an event of a user's instance.
	Depth int `json:"depth,omitempty"`
}

// SystemStarter is the starter of an instance that a trigger starts: the actor
// workflow:<name> with the source system, running as the role run_as of the definition.
func SystemStarter(d *Definition) Starter {
	return Starter{Username: "workflow:" + d.Name, Source: audit.SourceSystem, Role: d.RunAs}
}

// System reports whether a trigger started the instance.
func (s Starter) System() bool { return s.Source == audit.SourceSystem }

// Unattended reports whether no user started the instance: a trigger or an API token
// (Sprint 27). Nobody can fill in the forms of its user tasks.
func (s Starter) Unattended() bool { return s.System() || s.Source == audit.SourceToken }

// Instance is a run of a workflow.
type Instance struct {
	ID       string `json:"id"`
	Workflow string `json:"workflow"`
	// Version is the hash of the definition the instance runs with.
	Version string `json:"version"`
	// Parent and ParentToken are set for the child instance of a call activity.
	Parent      string         `json:"parent,omitempty"`
	ParentToken string         `json:"parentToken,omitempty"`
	State       string         `json:"state"`
	Starter     Starter        `json:"starter"`
	Input       map[string]any `json:"input"`
	// Secret are the start variables that are secret: the SQL store encrypts them, and
	// they are replaced by SecretValue when the instance ends.
	Secret []string       `json:"secret,omitempty"`
	Vars   map[string]any `json:"vars"`
	// SecretVars are the instance variables set by secret form fields; they are kept like
	// the secret start variables.
	SecretVars []string       `json:"secretVars,omitempty"`
	Context    map[string]any `json:"context,omitempty"`
	// Steps counts the elements entered, against the step limit.
	Steps   int       `json:"steps"`
	Started time.Time `json:"started"`
	// Deadline is the end of the instance's lifetime.
	Deadline time.Time `json:"deadline"`
	Ended    time.Time `json:"ended,omitzero"`
}

// Failure is an error of a token: an action error or an incident.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Token is a position in the workflow.
type Token struct {
	ID      string `json:"id"`
	Element string `json:"element"`
	State   string `json:"state"`
	// Rerun: the token runs the action of its task again (poll, retry, restart, timer
	// done) instead of entering the element.
	Rerun bool `json:"rerun,omitempty"`
	// Attempt counts the failed runs of the action, for the retries.
	Attempt int `json:"attempt,omitempty"`
	// Due is when a waiting token continues.
	Due time.Time `json:"due,omitzero"`
	// Since is when a user task started to wait for its form.
	Since time.Time `json:"since,omitzero"`
	// PollSince is when the task started polling.
	PollSince time.Time `json:"pollSince,omitzero"`
	// Deadline fires the timer boundary event DeadlineEvent, or the timeout of a call
	// activity if DeadlineEvent is empty.
	Deadline      time.Time `json:"deadline,omitzero"`
	DeadlineEvent string    `json:"deadlineEvent,omitempty"`
	// Child is the instance a call activity waits for.
	Child string `json:"child,omitempty"`
	// Error is the incident of the token; Suspended the state it had before a lifetime
	// incident.
	Error     *Failure `json:"error,omitempty"`
	Suspended string   `json:"suspended,omitempty"`
	// Progress is the last message of the running action.
	Progress string `json:"progress,omitempty"`
	// Compensating are the completions a throw event still has to compensate, in order
	// (task 24.8).
	Compensating []int `json:"compensating,omitempty"`

	// gen changes when the token is interrupted, so that the result of an action that was
	// started before is dropped.
	gen int
}

// HistoryEntry is something that happened to a token.
type HistoryEntry struct {
	Time    time.Time `json:"time"`
	Token   string    `json:"token"`
	Element string    `json:"element"`
	Event   string    `json:"event"`
	Code    string    `json:"code,omitempty"`
	Message string    `json:"message,omitempty"`
}

// Completion is a completed service task that can be compensated (24.8): its action has an
// undo action or the task names a compensation task. Secret input fields are not kept.
type Completion struct {
	Seq         int            `json:"seq"`
	Element     string         `json:"element"`
	Action      string         `json:"action"`
	Input       map[string]any `json:"input"`
	Output      any            `json:"output"`
	Compensated bool           `json:"compensated,omitempty"`
}

// Snapshot is the state of an instance.
type Snapshot struct {
	Instance    Instance     `json:"instance"`
	Tokens      []Token      `json:"tokens"`
	Completions []Completion `json:"completions"`
}

// Commit is a change of an instance, written atomically: the instance and all of its tokens
// after the change, the tokens removed, and the new history entries.
type Commit struct {
	Snapshot
	Removed []string
	History []HistoryEntry
}

// Filter selects instances.
type Filter struct {
	Workflow string
	Starter  string
	// Active selects the instances that haven't ended.
	Active bool
	Limit  int
}

// Store keeps the instances (24.7: SQLite; MemoryStore for tests).
type Store interface {
	// PutDefinition stores the content of a definition version; storing it again is no
	// error.
	PutDefinition(ctx context.Context, name, hash string, content []byte) error
	// Definition returns the name and content of a stored version.
	Definition(ctx context.Context, hash string) (name string, content []byte, err error)
	Commit(ctx context.Context, c Commit) error
	// Active returns the instances that haven't ended, for the resume after a restart.
	Active(ctx context.Context) ([]Snapshot, error)
	Get(ctx context.Context, id string) (Snapshot, error)
	List(ctx context.Context, f Filter) ([]Instance, error)
	History(ctx context.Context, id string) ([]HistoryEntry, error)
	// Prune deletes the instances that ended before t, with their history.
	Prune(ctx context.Context, before time.Time) (int, error)
}

// SecretValue is shown and stored in place of a secret value.
const SecretValue = "[secret]"

// redact returns the start variables of an instance with the secret ones replaced by
// SecretValue.
func redact(inst Instance) map[string]any {
	if len(inst.Secret) == 0 {
		return inst.Input
	}
	out := maps.Clone(inst.Input)
	for _, f := range inst.Secret {
		if _, ok := out[f]; ok {
			out[f] = SecretValue
		}
	}
	return out
}

// redactVars returns the instance variables with the secret ones replaced by SecretValue.
func redactVars(inst Instance) map[string]any {
	if len(inst.SecretVars) == 0 {
		return inst.Vars
	}
	out := maps.Clone(inst.Vars)
	for _, f := range inst.SecretVars {
		if _, ok := out[f]; ok {
			out[f] = SecretValue
		}
	}
	return out
}

// ErrNotFound is an unknown instance or definition version.
var ErrNotFound = errors.New("not found")

// MemoryStore keeps the instances in memory.
type MemoryStore struct {
	mu        sync.Mutex
	defs      map[string]storedDefinition
	instances map[string]Snapshot
	history   map[string][]HistoryEntry
	// Commits counts the commits, for tests.
	Commits int
}

type storedDefinition struct {
	name    string
	content []byte
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{defs: map[string]storedDefinition{}, instances: map[string]Snapshot{}, history: map[string][]HistoryEntry{}}
}

// PutDefinition implements Store.
func (m *MemoryStore) PutDefinition(_ context.Context, name, hash string, content []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defs[hash] = storedDefinition{name: name, content: slices.Clone(content)}
	return nil
}

// Definition implements Store.
func (m *MemoryStore) Definition(_ context.Context, hash string) (string, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.defs[hash]
	if !ok {
		return "", nil, ErrNotFound
	}
	return d.name, slices.Clone(d.content), nil
}

// Commit implements Store.
func (m *MemoryStore) Commit(_ context.Context, c Commit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.instances[c.Instance.ID] = cloneSnapshot(c.Snapshot)
	m.history[c.Instance.ID] = append(m.history[c.Instance.ID], c.History...)
	m.Commits++
	return nil
}

// Active implements Store.
func (m *MemoryStore) Active(context.Context) ([]Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Snapshot
	for _, s := range m.instances {
		if s.Instance.Ended.IsZero() {
			out = append(out, cloneSnapshot(s))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Instance.Started.Before(out[j].Instance.Started) })
	return out, nil
}

// Get implements Store.
func (m *MemoryStore) Get(_ context.Context, id string) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.instances[id]
	if !ok {
		return Snapshot{}, ErrNotFound
	}
	return cloneSnapshot(s), nil
}

// List implements Store: the newest instances first.
func (m *MemoryStore) List(_ context.Context, f Filter) ([]Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Instance
	for _, s := range m.instances {
		i := s.Instance
		if (f.Workflow == "" || i.Workflow == f.Workflow) && (f.Starter == "" || i.Starter.Username == f.Starter) &&
			(!f.Active || i.Ended.IsZero()) {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

// History implements Store.
func (m *MemoryStore) History(_ context.Context, id string) ([]HistoryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[id]; !ok {
		return nil, ErrNotFound
	}
	return slices.Clone(m.history[id]), nil
}

// Prune implements Store.
func (m *MemoryStore) Prune(_ context.Context, before time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, s := range m.instances {
		if !s.Instance.Ended.IsZero() && s.Instance.Ended.Before(before) {
			delete(m.instances, id)
			delete(m.history, id)
			n++
		}
	}
	return n, nil
}

// cloneSnapshot copies a snapshot deeply enough that the engine can keep changing its own.
func cloneSnapshot(s Snapshot) Snapshot {
	out := s
	out.Instance.Input = cloneMap(s.Instance.Input)
	out.Instance.Vars = cloneMap(s.Instance.Vars)
	out.Instance.Secret = slices.Clone(s.Instance.Secret)
	out.Instance.Context = cloneMap(s.Instance.Context)
	out.Tokens = make([]Token, len(s.Tokens))
	for i, t := range s.Tokens {
		if t.Error != nil {
			e := *t.Error
			t.Error = &e
		}
		t.Compensating = slices.Clone(t.Compensating)
		out.Tokens[i] = t
	}
	out.Completions = slices.Clone(s.Completions)
	return out
}

// cloneMap copies the top level of a map; the values are JSON-like and never changed in
// place.
func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
