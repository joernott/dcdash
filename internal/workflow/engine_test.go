// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/store"
	"github.com/joernott/dcdash/internal/vault"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// fakeClock is the engine's clock in the tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// testActions are the actions of the tests.
type testActions struct {
	mu sync.Mutex
	// fails makes the next runs of test.item.fail fail with the code.
	fails []string
	count int
	// release ends the blocking actions.
	release chan struct{}
	calls   map[string]int
	reg     *action.Registry
	// deleted are the names test.item.delete got, in order.
	deleted []string
}

type itemIn struct {
	Value any    `json:"value,omitempty"`
	Name  string `json:"name,omitempty"`
	Code  string `json:"code,omitempty"`
}

type itemOut struct {
	Value any `json:"value"`
	N     int `json:"n"`
}

func newTestActions() *testActions {
	ta := &testActions{release: make(chan struct{}), calls: map[string]int{}, reg: action.NewRegistry()}
	bind := func(id string, idempotent bool, undo string, run func(ctx context.Context, rc action.RunContext, in itemIn) (itemOut, error)) action.Action {
		return action.Bind(action.Spec{ID: id, Description: id, Input: itemIn{}, Output: itemOut{}, Idempotent: idempotent, Undo: undo},
			func(ctx context.Context, rc action.RunContext, in itemIn) (itemOut, error) {
				ta.mu.Lock()
				ta.calls[id]++
				ta.mu.Unlock()
				if rc.Subject == nil || rc.Audit.Details["workflowInstance"] == nil {
					return itemOut{}, errors.New("no subject or instance")
				}
				return run(ctx, rc, in)
			})
	}
	echo := func(_ context.Context, _ action.RunContext, in itemIn) (itemOut, error) {
		return itemOut{Value: in.Value}, nil
	}
	block := func(ctx context.Context, rc action.RunContext, in itemIn) (itemOut, error) {
		rc.Report("blocking")
		select {
		case <-ctx.Done():
			return itemOut{}, ctx.Err()
		case <-ta.release:
			return itemOut{Value: in.Value}, nil
		}
	}
	create := action.WithUndo(bind("test.item.create", false, "test.item.delete", echo), func(in itemIn, out itemOut) (any, error) {
		if in.Name == "existing" {
			return nil, action.ErrNothingToUndo
		}
		return itemIn{Name: in.Name}, nil
	})
	ta.reg.Register(
		bind("test.item.echo", true, "", echo),
		bind("test.item.fail", true, "", func(_ context.Context, _ action.RunContext, in itemIn) (itemOut, error) {
			ta.mu.Lock()
			defer ta.mu.Unlock()
			if len(ta.fails) > 0 {
				code := ta.fails[0]
				ta.fails = ta.fails[1:]
				return itemOut{}, action.Errorf(code, "failed with %s", code)
			}
			return itemOut{Value: "ok"}, nil
		}),
		bind("test.item.count", true, "", func(context.Context, action.RunContext, itemIn) (itemOut, error) {
			ta.mu.Lock()
			defer ta.mu.Unlock()
			ta.count++
			return itemOut{N: ta.count}, nil
		}),
		bind("test.item.block", false, "", block),
		bind("test.item.wait", true, "", block),
		create,
		bind("test.item.delete", true, "", func(_ context.Context, _ action.RunContext, in itemIn) (itemOut, error) {
			ta.mu.Lock()
			defer ta.mu.Unlock()
			if len(ta.fails) > 0 {
				ta.fails = ta.fails[1:]
				return itemOut{}, action.Errorf(action.ErrUnavailable, "delete failed")
			}
			ta.deleted = append(ta.deleted, in.Name)
			return itemOut{}, nil
		}),
	)
	return ta
}

func (ta *testActions) failNext(codes ...string) {
	ta.mu.Lock()
	defer ta.mu.Unlock()
	ta.fails = append(ta.fails, codes...)
}

func (ta *testActions) called(id string) int {
	ta.mu.Lock()
	defer ta.mu.Unlock()
	return ta.calls[id]
}

// testDefs are the loaded workflows of the tests.
type testDefs map[string]*Definition

func (d testDefs) Get(name string) (*Definition, bool) {
	def, ok := d[name]
	return def, ok
}

// testIdentity gives every starter all permissions, or fails with err.
type testIdentity struct {
	mu  sync.Mutex
	err error
}

func (i *testIdentity) Subject(_ context.Context, s Starter) (*rbac.Subject, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.err != nil {
		return nil, i.err
	}
	set, _ := rbac.ParseSet([]string{"*:*:*:admin"})
	return &rbac.Subject{Username: s.Username, Permissions: set}, nil
}

type testEnv struct {
	e        *Engine
	store    Store
	acts     *testActions
	clock    *fakeClock
	defs     testDefs
	identity *testIdentity
	audit    *audit.Log
	// db is the database of the SQL store, nil with the memory store.
	db *sql.DB
}

var testStarter = Starter{Username: "alice", DisplayName: "Alice", Source: "ldap"}

func testConfig() config.Workflows {
	return config.Workflows{MaxInstances: 5, MaxInstancesPerUser: 3, MaxSteps: 50, MaxLifetime: config.Duration(24 * time.Hour),
		Retention: config.Duration(48 * time.Hour)}
}

func testKeyring(t *testing.T) *vault.Keyring {
	t.Helper()
	raw, err := vault.ParseKey(vault.GenerateKey())
	if err != nil {
		t.Fatal(err)
	}
	kr, err := vault.New(raw)
	if err != nil {
		t.Fatal(err)
	}
	return kr
}

// useSQLStore runs the engine tests with the SQLite store (TestEngineWithSQLStore).
var useSQLStore bool

// newTestEnv parses the workflows, given as name and YAML.
func newTestEnv(t *testing.T, workflows ...string) *testEnv {
	t.Helper()
	env := &testEnv{store: NewMemoryStore(), acts: newTestActions(), clock: &fakeClock{t: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)},
		defs: testDefs{}, identity: &testIdentity{}}
	for i := 0; i < len(workflows); i += 2 {
		d, err := Parse(workflows[i], []byte(workflows[i+1]))
		if err != nil {
			t.Fatalf("%s: %v", workflows[i], err)
		}
		env.defs[d.Name] = d
	}
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	env.audit = audit.New(st.DB(), zerolog.Nop())
	if useSQLStore {
		sqlStore := NewSQLStore(st.DB(), testKeyring(t))
		sqlStore.now = env.clock.Now
		env.store, env.db = sqlStore, st.DB()
	}
	env.e = env.newEngine()
	t.Cleanup(env.stop)
	return env
}

func (env *testEnv) newEngine() *Engine {
	e := NewEngine(testConfig(), env.defs, env.acts.reg, env.identity, env.store, env.audit, zerolog.Nop())
	e.now, e.retryDelay, e.identityDelay = env.clock.Now, time.Second, time.Minute
	return e
}

// stop stops the engine like Run does when dcdash shuts down.
func (env *testEnv) stop() {
	env.e.mu.Lock()
	env.e.closing = true
	env.e.mu.Unlock()
	env.e.stop()
	env.e.wg.Wait()
}

func (env *testEnv) start(t *testing.T, name string, input map[string]any) Instance {
	t.Helper()
	inst, err := env.e.Start(context.Background(), StartRequest{Workflow: name, Input: input, Starter: testStarter,
		Audit: audit.Entry{Actor: "alice", ActorSource: "ldap", ClientIP: "192.0.2.1"}})
	if err != nil {
		t.Fatal(err)
	}
	env.settle()
	return inst
}

// blocking are the actions that run until the test releases them.
var blocking = map[string]bool{"test.item.wait": true, "test.item.block": true}

// settle waits until no action runs except the blocking ones.
func (env *testEnv) settle() {
	for range 400 {
		if env.quiet() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	panic("the engine didn't settle")
}

func (env *testEnv) quiet() bool {
	e := env.e
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range e.runs {
		for _, t := range r.tokens {
			if t.State == TokenRunning && !blocking[r.def.byID[t.Element].Action] {
				return false
			}
		}
	}
	return true
}

// advance moves the clock and fires what is due.
func (env *testEnv) advance(d time.Duration) {
	env.clock.Add(d)
	env.e.Tick()
	env.settle()
}

func (env *testEnv) get(t *testing.T, id string) Snapshot {
	t.Helper()
	s, err := env.e.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// path returns the history of an instance as element:event.
func (env *testEnv) path(t *testing.T, id string) string {
	t.Helper()
	h, err := env.store.History(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range h {
		s := x.Element + ":" + x.Event
		if x.Code != "" {
			s += "(" + x.Code + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func (env *testEnv) audited(t *testing.T, act string) []audit.Entry {
	t.Helper()
	l, err := env.audit.Query(context.Background(), audit.Filter{Action: act})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func wantState(t *testing.T, s Snapshot, state string) {
	t.Helper()
	if s.Instance.State != state {
		t.Fatalf("state %s, want %s: tokens %+v", s.Instance.State, state, s.Tokens)
	}
}

const wfSequence = `
title: Sequence
input:
  type: object
  required: [name]
  properties:
    name: {type: string}
elements:
  - {id: start, type: startEvent, next: echo}
  - id: echo
    type: serviceTask
    action: test.item.echo
    input: {value: "host-${input.name}"}
    output: {host: "${result.value}"}
    next: check
  - id: check
    type: exclusiveGateway
    flows:
      - {when: 'host == "host-a"', to: a}
      - {to: other, default: true}
  - {id: a, type: endEvent}
  - {id: other, type: endEvent}
`

func TestSequence(t *testing.T) {
	env := newTestEnv(t, "seq", wfSequence)
	inst := env.start(t, "seq", map[string]any{"name": "a"})
	s := env.get(t, inst.ID)
	wantState(t, s, StateCompleted)
	if s.Instance.Vars["host"] != "host-a" || s.Instance.Steps != 4 || s.Instance.Ended.IsZero() {
		t.Errorf("%+v", s.Instance)
	}
	if p := env.path(t, inst.ID); p != "start:entered echo:entered echo:completed check:entered a:entered a:completed" {
		t.Errorf("path %s", p)
	}
	if l := env.audited(t, AuditStart); len(l) != 1 || l[0].ClientIP != "192.0.2.1" || l[0].Details["workflowInstance"] != inst.ID ||
		l[0].Target != "seq/"+inst.ID {
		t.Errorf("start audit %+v", l)
	}
	if l := env.audited(t, AuditEnd); len(l) != 1 || l[0].Result != audit.ResultSuccess || l[0].Actor != "alice" {
		t.Errorf("end audit %+v", l)
	}
	// The default flow, and the stored version.
	inst = env.start(t, "seq", map[string]any{"name": "b"})
	if p := env.path(t, inst.ID); !strings.HasSuffix(p, "other:completed") {
		t.Errorf("default flow: %s", p)
	}
	if name, content, err := env.store.Definition(context.Background(), inst.Version); err != nil || name != "seq" || string(content) != wfSequence {
		t.Errorf("stored version: %s %v", name, err)
	}

	// Invalid input and unknown workflows are refused.
	_, err := env.e.Start(context.Background(), StartRequest{Workflow: "seq", Input: map[string]any{"name": 3}, Starter: testStarter})
	var ie *InputError
	if !errors.As(err, &ie) {
		t.Errorf("invalid input: %v", err)
	}
	if _, err := env.e.Start(context.Background(), StartRequest{Workflow: "nope", Starter: testStarter}); !errors.Is(err, ErrUnknownWorkflow) {
		t.Errorf("unknown: %v", err)
	}
}

const wfParallel = `
title: Parallel
elements:
  - {id: start, type: startEvent, next: fork}
  - {id: fork, type: parallelGateway, next: [one, two]}
  - {id: one, type: serviceTask, action: test.item.echo, input: {value: 1}, output: {left: "${result.value}"}, next: join}
  - {id: two, type: serviceTask, action: test.item.echo, input: {value: 2}, output: {right: "${result.value}"}, next: join}
  - {id: join, type: parallelGateway, next: sum}
  - {id: sum, type: serviceTask, action: test.item.echo, input: {value: "${left + right}"}, output: {total: "${result.value}"}, next: end}
  - {id: end, type: endEvent}
`

func TestParallel(t *testing.T) {
	env := newTestEnv(t, "par", wfParallel)
	inst := env.start(t, "par", nil)
	s := env.get(t, inst.ID)
	wantState(t, s, StateCompleted)
	if s.Instance.Vars["total"] != 3 {
		t.Errorf("vars %+v", s.Instance.Vars)
	}
	if p := env.path(t, inst.ID); strings.Count(p, "join:entered") != 2 || strings.Count(p, "join:completed") != 1 ||
		strings.Count(p, "sum:entered") != 1 {
		t.Errorf("path %s", p)
	}
}

const wfErrors = `
title: Errors
elements:
  - {id: start, type: startEvent, next: task}
  - {id: task, type: serviceTask, action: test.item.fail, retries: 2, output: {outcome: "${result.value}"}, next: end}
  - {id: on-conflict, type: boundaryEvent, attached_to: task, event: error, error_code: conflict, next: conflict}
  - {id: conflict, type: endEvent}
  - {id: end, type: endEvent}
`

func TestErrorsRetriesAndIncidents(t *testing.T) {
	env := newTestEnv(t, "err", wfErrors)

	// A caught error takes the boundary event.
	env.acts.failNext(action.ErrConflict)
	inst := env.start(t, "err", nil)
	wantState(t, env.get(t, inst.ID), StateCompleted)
	if p := env.path(t, inst.ID); !strings.Contains(p, "task:failed(conflict) on-conflict:entered conflict:entered") {
		t.Errorf("caught: %s", p)
	}

	// Retries with a doubling delay, then success.
	env.acts.failNext(action.ErrUnavailable, action.ErrBackend)
	inst = env.start(t, "err", nil)
	s := env.get(t, inst.ID)
	if s.Tokens[0].State != TokenWaiting || !s.Tokens[0].Due.Equal(env.clock.Now().Add(time.Second)) {
		t.Fatalf("first retry: %+v", s.Tokens)
	}
	env.advance(time.Second)
	if s := env.get(t, inst.ID); s.Tokens[0].Attempt != 2 || !s.Tokens[0].Due.Equal(env.clock.Now().Add(2*time.Second)) {
		t.Fatalf("second retry: %+v", s.Tokens)
	}
	env.advance(2 * time.Second)
	wantState(t, env.get(t, inst.ID), StateCompleted)

	// Uncaught errors and exhausted retries are incidents; a retry runs the action again.
	env.acts.failNext(action.ErrForbidden)
	inst = env.start(t, "err", nil)
	s = env.get(t, inst.ID)
	wantState(t, s, StateIncident)
	if s.Tokens[0].Error == nil || s.Tokens[0].Error.Code != action.ErrForbidden {
		t.Errorf("incident: %+v", s.Tokens[0])
	}
	if l := env.audited(t, AuditIncident); len(l) != 1 || l[0].Details["code"] != action.ErrForbidden || l[0].Details["element"] != "task" {
		t.Errorf("incident audit %+v", l)
	}
	if err := env.e.Retry(context.Background(), inst.ID, audit.Entry{Actor: "admin", ActorSource: "local"}); err != nil {
		t.Fatal(err)
	}
	env.settle()
	wantState(t, env.get(t, inst.ID), StateCompleted)
	if l := env.audited(t, AuditRetry); len(l) != 1 || l[0].Actor != "admin" || l[0].Details["workflowInstance"] != inst.ID {
		t.Errorf("retry audit %+v", l)
	}
	if err := env.e.Retry(context.Background(), inst.ID, audit.Entry{}); !errors.Is(err, ErrEnded) {
		t.Errorf("retry ended: %v", err)
	}
	if err := env.e.Retry(context.Background(), "nope", audit.Entry{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("retry unknown: %v", err)
	}
	env.acts.failNext(action.ErrUnavailable, action.ErrUnavailable, action.ErrUnavailable)
	inst = env.start(t, "err", nil)
	env.advance(time.Second)
	env.advance(2 * time.Second)
	if s := env.get(t, inst.ID); s.Instance.State != StateIncident || s.Tokens[0].Error.Code != action.ErrUnavailable {
		t.Errorf("exhausted: %+v", s.Tokens)
	}
	if err := env.e.Cancel(context.Background(), inst.ID, audit.Entry{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	if s := env.get(t, inst.ID); s.Instance.State != StateCanceled || len(s.Tokens) != 0 {
		t.Errorf("canceled: %+v", s)
	}
	if err := env.e.Retry(context.Background(), env.start(t, "err", nil).ID, audit.Entry{}); !errors.Is(err, ErrNoIncident) && !errors.Is(err, ErrEnded) {
		t.Errorf("no incident: %v", err)
	}
}

const wfPoll = `
title: Poll
elements:
  - {id: start, type: startEvent, next: wait-up}
  - id: wait-up
    type: serviceTask
    action: test.item.count
    poll: {until: result.n >= 3, every: 10s, timeout: 25s}
    output: {n: "${result.n}"}
    next: end
  - {id: slow, type: boundaryEvent, attached_to: wait-up, event: error, error_code: timeout, next: late}
  - {id: late, type: endEvent}
  - {id: end, type: endEvent}
`

func TestEnginePoll(t *testing.T) {
	env := newTestEnv(t, "poll", wfPoll)
	inst := env.start(t, "poll", nil)
	if s := env.get(t, inst.ID); s.Tokens[0].State != TokenWaiting {
		t.Fatalf("%+v", s.Tokens)
	}
	env.advance(5 * time.Second) // not due yet
	if n := env.acts.called("test.item.count"); n != 1 {
		t.Errorf("%d runs", n)
	}
	env.advance(5 * time.Second)
	env.advance(10 * time.Second)
	s := env.get(t, inst.ID)
	wantState(t, s, StateCompleted)
	if s.Instance.Vars["n"] != 3 || !strings.HasSuffix(env.path(t, inst.ID), "end:completed") {
		t.Errorf("%+v %s", s.Instance.Vars, env.path(t, inst.ID))
	}

	// The timeout is an error with the code timeout.
	env.acts.count = -10
	inst = env.start(t, "poll", nil)
	for range 3 {
		env.advance(10 * time.Second)
	}
	if p := env.path(t, inst.ID); !strings.Contains(p, "wait-up:failed(timeout) slow:entered late:entered") {
		t.Errorf("timeout: %s", p)
	}
}

const wfTimers = `
title: Timers
elements:
  - {id: start, type: startEvent, next: pause}
  - {id: pause, type: intermediateTimerEvent, wait: 5m, next: work}
  - {id: work, type: serviceTask, action: test.item.wait, next: end}
  - {id: too-long, type: boundaryEvent, attached_to: work, event: timer, after: 1h, next: aborted}
  - {id: aborted, type: endEvent}
  - {id: end, type: endEvent}
`

func TestTimers(t *testing.T) {
	env := newTestEnv(t, "timers", wfTimers)
	inst := env.start(t, "timers", nil)
	env.advance(4 * time.Minute)
	if s := env.get(t, inst.ID); s.Tokens[0].Element != "pause" {
		t.Fatalf("%+v", s.Tokens)
	}
	env.advance(time.Minute)
	if s := env.get(t, inst.ID); s.Tokens[0].Element != "work" || s.Tokens[0].State != TokenRunning {
		t.Fatalf("%+v", s.Tokens)
	}
	// The running action reports its progress.
	waitFor(t, func() bool { return env.get(t, inst.ID).Tokens[0].Progress == "blocking" })
	// The timer boundary event interrupts the task.
	env.advance(time.Hour)
	s := env.get(t, inst.ID)
	wantState(t, s, StateCompleted)
	if p := env.path(t, inst.ID); !strings.Contains(p, "work:interrupted too-long:entered aborted:entered") {
		t.Errorf("path %s", p)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for range 200 {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

const wfChild = `
title: Child
input: {type: object, properties: {n: {type: integer}}}
elements:
  - {id: start, type: startEvent, next: double}
  - {id: double, type: serviceTask, action: test.item.echo, input: {value: "${input.n * 2}"}, output: {doubled: "${result.value}"}, next: end}
  - {id: end, type: endEvent}
`

const wfParent = `
title: Parent
elements:
  - {id: start, type: startEvent, next: call}
  - {id: call, type: callActivity, workflow: child, input: {n: 21}, output: {answer: "${result.doubled}"}, next: end}
  - {id: end, type: endEvent}
`

const wfBlockingChild = `
title: Blocking child
elements:
  - {id: start, type: startEvent, next: block}
  - {id: block, type: serviceTask, action: test.item.wait, next: end}
  - {id: end, type: endEvent}
`

const wfCaller = `
title: Caller
elements:
  - {id: start, type: startEvent, next: call}
  - {id: call, type: callActivity, workflow: blocking, timeout: 10m, next: end}
  - {id: end, type: endEvent}
`

func TestCallActivity(t *testing.T) {
	env := newTestEnv(t, "child", wfChild, "parent", wfParent, "blocking", wfBlockingChild, "caller", wfCaller)
	inst := env.start(t, "parent", nil)
	s := env.get(t, inst.ID)
	wantState(t, s, StateCompleted)
	if s.Instance.Vars["answer"] != 42 {
		t.Errorf("vars %+v", s.Instance.Vars)
	}
	children, _ := env.store.List(context.Background(), Filter{Workflow: "child"})
	if len(children) != 1 || children[0].Parent != inst.ID || children[0].State != StateCompleted || children[0].Starter != testStarter {
		t.Errorf("children %+v", children)
	}

	// A canceled child is an error of the call activity.
	inst = env.start(t, "caller", nil)
	s = env.get(t, inst.ID)
	child := s.Tokens[0].Child
	if s.Tokens[0].State != TokenCalling || child == "" {
		t.Fatalf("%+v", s.Tokens)
	}
	if err := env.e.Cancel(context.Background(), child, audit.Entry{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if s := env.get(t, inst.ID); s.Instance.State != StateIncident || s.Tokens[0].Error.Code != CodeCanceled {
		t.Errorf("canceled child: %+v", s.Tokens)
	}
	// The timeout of the call activity cancels the child.
	inst = env.start(t, "caller", nil)
	child = env.get(t, inst.ID).Tokens[0].Child
	env.advance(10 * time.Minute)
	if s := env.get(t, inst.ID); s.Instance.State != StateIncident || s.Tokens[0].Error.Code != ErrorTimeout {
		t.Errorf("timeout: %+v", s.Tokens)
	}
	if s := env.get(t, child); s.Instance.State != StateCanceled {
		t.Errorf("child: %+v", s.Instance)
	}
	// Canceling the parent cancels its children.
	inst = env.start(t, "caller", nil)
	child = env.get(t, inst.ID).Tokens[0].Child
	if err := env.e.Cancel(context.Background(), inst.ID, audit.Entry{Actor: "alice"}); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if s := env.get(t, child); s.Instance.State != StateCanceled {
		t.Errorf("child of canceled parent: %+v", s.Instance)
	}
}

const wfLoop = `
title: Loop
elements:
  - {id: start, type: startEvent, next: again}
  - {id: again, type: exclusiveGateway, flows: [{when: "true", to: again2}]}
  - {id: again2, type: exclusiveGateway, flows: [{when: "true", to: again}, {to: end, default: true}]}
  - {id: end, type: endEvent}
`

const wfSpecial = `
title: Special
elements:
  - {id: start, type: startEvent, next: fork}
  - {id: fork, type: parallelGateway, next: [wait, stop]}
  - {id: wait, type: serviceTask, action: test.item.wait, next: end}
  - {id: stop, type: endEvent, terminate: true}
  - {id: end, type: endEvent}
`

const wfUnknown = `
title: Unknown
elements:
  - {id: start, type: startEvent, next: task}
  - {id: task, type: serviceTask, action: test.item.missing, next: gw}
  - {id: gw, type: exclusiveGateway, flows: [{when: "input.x > 1", to: end}]}
  - {id: end, type: endEvent}
`

func TestLimits(t *testing.T) {
	env := newTestEnv(t, "loop", wfLoop, "special", wfSpecial, "unknown", wfUnknown, "timers", wfTimers)

	// The step limit stops endless loops; a retry allows the steps again.
	inst := env.start(t, "loop", nil)
	s := env.get(t, inst.ID)
	if s.Instance.State != StateIncident || s.Tokens[0].Error.Code != CodeStepLimit || s.Instance.Steps != 51 {
		t.Fatalf("%+v %+v", s.Instance, s.Tokens)
	}
	_ = env.e.Retry(context.Background(), inst.ID, audit.Entry{})
	if s := env.get(t, inst.ID); s.Tokens[0].Error.Code != CodeStepLimit {
		t.Errorf("after retry: %+v", s.Tokens)
	}
	_ = env.e.Cancel(context.Background(), inst.ID, audit.Entry{})

	// A terminate end event ends all tokens and cancels running actions.
	inst = env.start(t, "special", nil)
	if s := env.get(t, inst.ID); s.Instance.State != StateCompleted || len(s.Tokens) != 0 {
		t.Errorf("terminate: %+v", s)
	}

	// Unknown actions are incidents; a gateway expression error too.
	inst = env.start(t, "unknown", nil)
	if s := env.get(t, inst.ID); s.Tokens[0].Error.Code != CodeUnknownAction {
		t.Errorf("unknown action: %+v", s.Tokens)
	}
	_ = env.e.Cancel(context.Background(), inst.ID, audit.Entry{})

	// Running instances per user (3) and in total (5).
	for range 3 {
		env.start(t, "timers", nil)
	}
	if _, err := env.e.Start(context.Background(), StartRequest{Workflow: "timers", Starter: testStarter}); !errors.Is(err, ErrLimit) {
		t.Errorf("per user: %v", err)
	}
	for i := range 2 {
		if _, err := env.e.Start(context.Background(), StartRequest{Workflow: "timers", Starter: Starter{Username: fmt.Sprint("u", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.e.Start(context.Background(), StartRequest{Workflow: "timers", Starter: Starter{Username: "bob"}}); !errors.Is(err, ErrLimit) {
		t.Errorf("total: %v", err)
	}

	// The lifetime limit stops the waiting tokens; a retry continues them.
	env.advance(24 * time.Hour)
	active, _ := env.store.List(context.Background(), Filter{Workflow: "timers", Active: true})
	s = env.get(t, active[0].ID)
	if s.Instance.State != StateIncident || s.Tokens[0].Error.Code != CodeLifetime || s.Tokens[0].Suspended != TokenWaiting {
		t.Fatalf("lifetime: %+v", s.Tokens)
	}
	if err := env.e.Retry(context.Background(), s.Instance.ID, audit.Entry{}); err != nil {
		t.Fatal(err)
	}
	env.advance(0)
	if s := env.get(t, s.Instance.ID); s.Tokens[0].State != TokenRunning || !s.Instance.Deadline.After(env.clock.Now()) {
		t.Errorf("after retry: %+v %v", s.Tokens, s.Instance.Deadline)
	}
}

const wfResume = `
title: Resume
elements:
  - {id: start, type: startEvent, next: fork}
  - {id: fork, type: parallelGateway, next: [safe, unsafe]}
  - {id: safe, type: serviceTask, action: test.item.wait, next: join}
  - {id: unsafe, type: serviceTask, action: test.item.block, next: join}
  - {id: join, type: parallelGateway, next: end}
  - {id: end, type: endEvent}
`

func TestResume(t *testing.T) {
	env := newTestEnv(t, "resume", wfResume)
	inst := env.start(t, "resume", nil)
	waitFor(t, func() bool { return env.acts.called("test.item.wait") == 1 && env.acts.called("test.item.block") == 1 })
	// dcdash stops: the actions are canceled, the tokens stay running in the store.
	env.stop()
	s, _ := env.store.Get(context.Background(), inst.ID)
	if s.Tokens[0].State != TokenRunning || s.Tokens[1].State != TokenRunning {
		t.Fatalf("stored: %+v", s.Tokens)
	}

	// The definition file changed meanwhile: the instance keeps its version.
	changed, err := Parse("resume", []byte(strings.Replace(wfResume, "title: Resume", "title: Resume 2", 1)))
	if err != nil {
		t.Fatal(err)
	}
	env.defs["resume"] = changed
	env.e = env.newEngine()
	if err := env.e.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	env.settle()
	s = env.get(t, inst.ID)
	byElement := map[string]Token{}
	for _, tok := range s.Tokens {
		byElement[tok.Element] = tok
	}
	if byElement["safe"].State != TokenRunning || byElement["unsafe"].State != TokenIncident || byElement["unsafe"].Error.Code != CodeInterrupted {
		t.Fatalf("resumed: %+v", s.Tokens)
	}
	waitFor(t, func() bool { return env.acts.called("test.item.wait") == 2 }) // the idempotent action runs again
	// The incident is retried; both actions end.
	if err := env.e.Retry(context.Background(), inst.ID, audit.Entry{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return env.acts.called("test.item.block") == 2 })
	close(env.acts.release)
	waitFor(t, func() bool { return env.get(t, inst.ID).Instance.State == StateCompleted })
}

func TestIdentity(t *testing.T) {
	env := newTestEnv(t, "seq", wfSequence)
	env.identity.err = ErrIdentityUnavailable
	inst := env.start(t, "seq", map[string]any{"name": "a"})
	if s := env.get(t, inst.ID); s.Tokens[0].State != TokenWaiting {
		t.Fatalf("%+v", s.Tokens)
	}
	env.identity.mu.Lock()
	env.identity.err = nil
	env.identity.mu.Unlock()
	env.advance(time.Minute)
	wantState(t, env.get(t, inst.ID), StateCompleted)

	// A user who may no longer act gets a forbidden incident.
	env.identity.err = errors.New("the user doesn't exist")
	inst = env.start(t, "seq", map[string]any{"name": "a"})
	if s := env.get(t, inst.ID); s.Tokens[0].Error == nil || s.Tokens[0].Error.Code != action.ErrForbidden {
		t.Errorf("%+v", s.Tokens)
	}
}

func TestPrune(t *testing.T) {
	env := newTestEnv(t, "seq", wfSequence)
	inst := env.start(t, "seq", map[string]any{"name": "a"})
	if n, _ := env.store.Prune(context.Background(), env.clock.Now()); n != 0 {
		t.Errorf("pruned %d", n)
	}
	if n, _ := env.store.Prune(context.Background(), env.clock.Now().Add(time.Second)); n != 1 {
		t.Errorf("pruned %d", n)
	}
	if _, err := env.e.Get(context.Background(), inst.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
}

// TestEngineWithSQLStore runs the engine tests with the SQLite store.
func TestEngineWithSQLStore(t *testing.T) {
	useSQLStore = true
	defer func() { useSQLStore = false }()
	for name, test := range map[string]func(*testing.T){
		"sequence": TestSequence, "parallel": TestParallel, "errors": TestErrorsRetriesAndIncidents, "poll": TestEnginePoll,
		"timers": TestTimers, "call": TestCallActivity, "limits": TestLimits, "resume": TestResume, "identity": TestIdentity,
		"prune": TestPrune, "compensation": TestCompensation, "secrets": TestSecretInputs, "user task": TestUserTasks,
	} {
		t.Run(name, test)
	}
}

const wfCompensate = `
title: Compensate
elements:
  - {id: start, type: startEvent, next: create-a}
  - {id: create-a, type: serviceTask, action: test.item.create, input: {name: a}, next: create-b}
  - {id: create-b, type: serviceTask, action: test.item.create, input: {name: b}, next: create-c}
  - {id: create-c, type: serviceTask, action: test.item.echo, input: {value: c}, compensation: undo-c, next: fail}
  - {id: undo-c, type: serviceTask, action: test.item.echo, input: {value: "undo-c"}, output: {undone: "${result.value}"}}
  - {id: fail, type: serviceTask, action: test.item.fail, next: end}
  - {id: failed, type: boundaryEvent, attached_to: fail, event: error, next: undo}
  - {id: undo, type: intermediateThrowEvent, compensate: true, next: rolled-back}
  - {id: rolled-back, type: endEvent}
  - {id: end, type: endEvent}
`

const wfCompensateOne = `
title: Compensate one
elements:
  - {id: start, type: startEvent, next: create-a}
  - {id: create-a, type: serviceTask, action: test.item.create, input: {name: a}, next: create-b}
  - {id: create-b, type: serviceTask, action: test.item.create, input: {name: b}, next: undo-b}
  - {id: undo-b, type: intermediateThrowEvent, compensate: true, task: create-b, next: again}
  - {id: again, type: intermediateThrowEvent, compensate: true, next: end}
  - {id: end, type: endEvent}
`

func TestCompensation(t *testing.T) {
	env := newTestEnv(t, "comp", wfCompensate, "one", wfCompensateOne)
	env.acts.failNext(action.ErrConflict)
	inst := env.start(t, "comp", nil)
	s := env.get(t, inst.ID)
	wantState(t, s, StateCompleted)
	// Reverse order: the compensation task of create-c, then the undo actions of b and a.
	if strings.Join(env.acts.deleted, ",") != "b,a" || s.Instance.Vars["undone"] != "undo-c" {
		t.Errorf("deleted %v, vars %+v", env.acts.deleted, s.Instance.Vars)
	}
	if p := env.path(t, inst.ID); !strings.Contains(p, "undo:entered create-c:compensated create-b:compensated create-a:compensated undo:completed") {
		t.Errorf("path %s", p)
	}
	for _, c := range s.Completions {
		if !c.Compensated {
			t.Errorf("not compensated: %+v", c)
		}
	}

	// One task, and a second throw compensates only what is left.
	env.acts.deleted = nil
	inst = env.start(t, "one", nil)
	wantState(t, env.get(t, inst.ID), StateCompleted)
	if strings.Join(env.acts.deleted, ",") != "b,a" {
		t.Errorf("deleted %v", env.acts.deleted)
	}

	// A failed compensation is an incident; the retry continues with what is left.
	env.acts.deleted = nil
	env.acts.failNext(action.ErrConflict, "x") // the fail task, then the first delete
	inst = env.start(t, "comp", nil)
	s = env.get(t, inst.ID)
	if s.Instance.State != StateIncident || s.Tokens[0].Error.Code != action.ErrUnavailable ||
		!strings.Contains(s.Tokens[0].Error.Message, "compensating create-b") {
		t.Fatalf("%+v", s.Tokens)
	}
	if err := env.e.Retry(context.Background(), inst.ID, audit.Entry{}); err != nil {
		t.Fatal(err)
	}
	env.settle()
	wantState(t, env.get(t, inst.ID), StateCompleted)
	if strings.Join(env.acts.deleted, ",") != "b,a" {
		t.Errorf("after retry: %v", env.acts.deleted)
	}
}

const wfSecret = `
title: Secret
input:
  type: object
  properties:
    name: {type: string}
    password: {type: string, writeOnly: true}
    pin: {type: string, format: password}
elements:
  - {id: start, type: startEvent, next: use}
  - id: use
    type: serviceTask
    action: test.item.wait
    input: {value: "${input.password}"}
    output: {got: "${result.value}"}
    next: end
  - {id: end, type: endEvent}
`

// TestSecretInputs: secret start variables are encrypted in the store, available after a
// restart, and gone when the instance ends.
func TestSecretInputs(t *testing.T) {
	env := newTestEnv(t, "secret", wfSecret)
	if got := env.defs["secret"].SecretInputs(); !slices.Equal(got, []string{"password", "pin"}) {
		t.Fatalf("secret inputs %v", got)
	}
	inst := env.start(t, "secret", map[string]any{"name": "x", "password": "geheim"})
	if !slices.Equal(inst.Secret, []string{"password", "pin"}) || inst.Input["password"] != "geheim" {
		t.Fatalf("started: %+v", inst)
	}
	waitFor(t, func() bool { return env.acts.called("test.item.wait") == 1 })
	raw := func() (string, []byte) {
		var (
			input  string
			sealed []byte
		)
		if err := env.db.QueryRow(`SELECT input, secrets FROM workflow_instances WHERE id = ?`, inst.ID).Scan(&input, &sealed); err != nil {
			t.Fatal(err)
		}
		return input, sealed
	}
	if env.db != nil {
		input, sealed := raw()
		if strings.Contains(input, "geheim") || !strings.Contains(input, SecretValue) || len(sealed) == 0 ||
			bytes.Contains(sealed, []byte("geheim")) {
			t.Fatalf("stored: %s %q", input, sealed)
		}
	}

	// After a restart the instance has the secret again.
	env.stop()
	env.e = env.newEngine()
	if err := env.e.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := env.get(t, inst.ID); s.Instance.Input["password"] != "geheim" || s.Instance.Input["name"] != "x" {
		t.Fatalf("resumed: %+v", s.Instance)
	}
	waitFor(t, func() bool { return env.acts.called("test.item.wait") == 2 })
	close(env.acts.release)
	waitFor(t, func() bool { return env.get(t, inst.ID).Instance.State == StateCompleted })
	s := env.get(t, inst.ID)
	if s.Instance.Input["password"] != SecretValue || s.Instance.Vars["got"] != "geheim" {
		t.Errorf("ended: %+v", s.Instance)
	}
	if env.db != nil {
		if input, sealed := raw(); sealed != nil || strings.Contains(input, "geheim") {
			t.Errorf("stored after the end: %s %q", input, sealed)
		}
	}
}

const wfUserTask = `
title: User task
input:
  type: object
  properties:
    n: {type: integer}
elements:
  - {id: start, type: startEvent, next: ask}
  - {id: ask, type: userTask, name: {en: Details, de: Details}, form: details, next: check}
  - {id: late, type: boundaryEvent, attached_to: ask, event: timer, after: 1h, next: timeout}
  - id: check
    type: exclusiveGateway
    flows:
      - {when: 'size > 5', to: use}
      - {default: true, to: end}
  - id: use
    type: serviceTask
    action: test.item.wait
    input: {value: "${pin}"}
    output: {got: "${result.value}"}
    next: end
  - {id: end, type: endEvent}
  - {id: timeout, type: endEvent}
`

const formDetails = `
elements:
  size:
    type: text
    input-type: number
    default: '${input.n * 2}'
    rules: [required, integer, "between:1,10"]
  pin:
    type: text
    secret: true
    rules: ["digits:4"]
  host:
    type: select
    items: {source: test.hosts}
    conditions: [[size, '!=', 1]]
`

// testSources is the data source of the forms in the tests.
func testSources(_ context.Context, source string, _ map[string]string) ([]any, error) {
	if source != "test.hosts" {
		return nil, errors.New("unknown source")
	}
	return []any{"h1", "h2"}, nil
}

// withForms gives the workflows of the test their forms.
func (env *testEnv) withForms(t *testing.T, forms map[string]string) {
	t.Helper()
	parsed := map[string]*form.Form{}
	for name, src := range forms {
		f, err := form.Parse(name, []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		parsed[name] = f
	}
	for _, d := range env.defs {
		if _, errs := CheckForms([]*Definition{d}, parsed); len(errs) > 0 {
			t.Fatal(errs)
		}
	}
}

func TestUserTasks(t *testing.T) {
	env := newTestEnv(t, "user", wfUserTask)
	env.withForms(t, map[string]string{"details": formDetails})
	ctx := context.Background()
	inst := env.start(t, "user", map[string]any{"n": 3})
	s := env.get(t, inst.ID)
	wantState(t, s, StateRunning)
	tok := s.Tokens[0]
	if tok.Element != "ask" || tok.State != TokenUser || !tok.Since.Equal(env.clock.Now()) || tok.Deadline.IsZero() {
		t.Fatalf("token %+v", tok)
	}

	// Only the starter sees and completes the task.
	tasks := env.e.Tasks("alice")
	if len(tasks) != 1 || tasks[0].Instance != inst.ID || tasks[0].Token != tok.ID || tasks[0].Form != "details" ||
		tasks[0].Name.In("en") != "Details" || tasks[0].Title.In("en") != "User task" {
		t.Fatalf("tasks %+v", tasks)
	}
	if l := env.e.Tasks("bob"); len(l) != 0 {
		t.Errorf("bob's tasks %+v", l)
	}
	if _, err := env.e.Task(ctx, inst.ID, tok.ID, "bob"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob: %v", err)
	}
	tf, err := env.e.Task(ctx, inst.ID, tok.ID, "alice")
	if err != nil || tf.Definition.Name != "details" || tf.Values["size"] != 6 {
		t.Fatalf("task %+v, %v", tf, err)
	}
	if _, err := env.e.Task(ctx, inst.ID, "nope", "alice"); !errors.Is(err, ErrNoTask) {
		t.Errorf("unknown token: %v", err)
	}

	// Invalid values are refused and the task stays open.
	complete := func(user string, values map[string]any) error {
		return env.e.CompleteTask(ctx, CompleteRequest{Instance: inst.ID, Token: tok.ID, User: user, Values: values,
			Sources: testSources, Audit: audit.Entry{Actor: user, ActorSource: "ldap"}})
	}
	err = complete("alice", map[string]any{"size": 99, "pin": "12", "host": "h9"})
	var ie *InputError
	var fe form.Errors
	if !errors.As(err, &ie) || !errors.As(err, &fe) || len(fe) != 3 {
		t.Fatalf("invalid values: %v", err)
	}
	if err := complete("bob", map[string]any{"size": 7}); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob completes: %v", err)
	}
	if s := env.get(t, inst.ID); s.Tokens[0].State != TokenUser {
		t.Fatalf("after invalid values: %+v", s.Tokens)
	}

	// Valid values set the variables; the secret pin is kept encrypted.
	if err := complete("alice", map[string]any{"size": 7, "pin": "4711", "host": "h2"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return env.acts.called("test.item.wait") == 1 })
	s = env.get(t, inst.ID)
	if s.Instance.Vars["size"] != 7 || s.Instance.Vars["pin"] != "4711" || s.Instance.Vars["host"] != "h2" ||
		!slices.Equal(s.Instance.SecretVars, []string{"pin"}) {
		t.Fatalf("vars %+v", s.Instance)
	}
	if err := complete("alice", map[string]any{"size": 7}); !errors.Is(err, ErrNoTask) {
		t.Errorf("completed twice: %v", err)
	}
	if env.db != nil {
		var vars string
		var sealed []byte
		if err := env.db.QueryRow(`SELECT vars, secrets FROM workflow_instances WHERE id = ?`, inst.ID).Scan(&vars, &sealed); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(vars, "4711") || !strings.Contains(vars, SecretValue) || len(sealed) == 0 || bytes.Contains(sealed, []byte("4711")) {
			t.Fatalf("stored: %s %q", vars, sealed)
		}
	}
	entries := env.audited(t, AuditTaskComplete)
	if len(entries) != 1 || entries[0].Actor != "alice" || entries[0].Details["workflowInstance"] != inst.ID ||
		!strings.Contains(fmt.Sprint(entries[0].Details), "[size pin host]") || strings.Contains(fmt.Sprint(entries[0].Details), "4711") {
		t.Errorf("audit %+v", entries)
	}

	// After a restart the secret is back; at the end it is gone.
	env.stop()
	env.e = env.newEngine()
	if err := env.e.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if s := env.get(t, inst.ID); s.Instance.Vars["pin"] != "4711" {
		t.Fatalf("resumed: %+v", s.Instance.Vars)
	}
	waitFor(t, func() bool { return env.acts.called("test.item.wait") == 2 })
	close(env.acts.release)
	waitFor(t, func() bool { return env.get(t, inst.ID).Instance.State == StateCompleted })
	if s := env.get(t, inst.ID); s.Instance.Vars["pin"] != SecretValue || s.Instance.Vars["got"] != "4711" {
		t.Errorf("ended: %+v", s.Instance.Vars)
	}

	// A timer boundary event ends the wait.
	late := env.start(t, "user", nil)
	env.advance(2 * time.Hour)
	if p := env.path(t, late.ID); !strings.HasSuffix(p, "ask:entered ask:interrupted late:entered timeout:entered timeout:completed") {
		t.Errorf("timeout path %s", p)
	}
	wantState(t, env.get(t, late.ID), StateCompleted)
	if l := env.e.Tasks("alice"); len(l) != 0 {
		t.Errorf("tasks after the timeout %+v", l)
	}
}

const wfStartForm = `
title: Start form
input:
  type: object
  required: [host]
  properties:
    host: {type: string}
    note: {type: string}
    token: {type: string}
elements:
  - {id: start, type: startEvent, form: start, next: end}
  - {id: end, type: endEvent}
`

const formStart = `
elements:
  host:
    type: select
    items: {source: test.hosts}
    rules: [required]
  note:
    type: text
    conditions: [[host, '=', h2]]
  token:
    type: text
    secret: true
`

func TestStartForm(t *testing.T) {
	env := newTestEnv(t, "start", wfStartForm)
	env.withForms(t, map[string]string{"start": formStart})
	ctx := context.Background()
	start := func(input map[string]any) (Instance, error) {
		return env.e.Start(ctx, StartRequest{Workflow: "start", Input: input, Sources: testSources, Starter: testStarter,
			Audit: audit.Entry{Actor: "alice", ActorSource: "ldap"}})
	}
	for _, c := range []struct {
		input map[string]any
		want  []form.FieldError
	}{
		{map[string]any{"host": "h9"}, []form.FieldError{{Field: "host", Code: form.CodeOption}}},
		{map[string]any{}, []form.FieldError{{Field: "host", Code: form.CodeRequired}}},
		{map[string]any{"host": "h1", "other": 1}, []form.FieldError{{Field: "other", Code: form.CodeUnknown}}},
	} {
		_, err := start(c.input)
		var ie *InputError
		var fe form.Errors
		if !errors.As(err, &ie) || !errors.As(err, &fe) || !slices.Equal([]form.FieldError(fe), c.want) {
			t.Errorf("%v: %v (%#v)", c.input, err, fe)
		}
	}
	if d, _ := env.defs.Get("start"); !slices.Equal(d.SecretInputs(), []string{"token"}) {
		t.Errorf("secret inputs %v", d.SecretInputs())
	}
	// The note is hidden for h1 and left out; the token is secret.
	inst, err := start(map[string]any{"host": "h1", "note": "hidden", "token": "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := inst.Input["note"]; ok || inst.Input["host"] != "h1" || !slices.Equal(inst.Secret, []string{"token"}) {
		t.Errorf("instance %+v", inst)
	}
	env.settle()
	if s := env.get(t, inst.ID); s.Instance.Input["token"] != SecretValue {
		t.Errorf("ended: %+v", s.Instance.Input)
	}
	if _, err := start(map[string]any{"host": "h2", "note": "shown"}); err != nil {
		t.Errorf("h2: %v", err)
	}
}

const wfNothingToUndo = `
title: Nothing to undo
elements:
  - {id: start, type: startEvent, next: a}
  - {id: a, type: serviceTask, action: test.item.create, input: {name: a}, next: existing}
  - {id: existing, type: serviceTask, action: test.item.create, input: {name: existing}, next: fail}
  - {id: fail, type: serviceTask, action: test.item.fail, next: end}
  - {id: failed, type: boundaryEvent, attached_to: fail, event: error, next: undo}
  - {id: undo, type: intermediateThrowEvent, compensate: true, next: end}
  - {id: end, type: endEvent}
`

// TestNothingToUndo: an undo function that returns action.ErrNothingToUndo counts as
// compensated without running the undo action.
func TestNothingToUndo(t *testing.T) {
	env := newTestEnv(t, "nothing", wfNothingToUndo)
	env.acts.failNext(action.ErrConflict)
	inst := env.start(t, "nothing", nil)
	s := env.get(t, inst.ID)
	wantState(t, s, StateCompleted)
	if strings.Join(env.acts.deleted, ",") != "a" {
		t.Errorf("deleted %v", env.acts.deleted)
	}
	if p := env.path(t, inst.ID); !strings.Contains(p, "existing:compensated a:compensated undo:completed") {
		t.Errorf("path %s", p)
	}
}

const wfSystem = `
title: System
run_as: ops
elements:
  - {id: start, type: startEvent, next: echo}
  - {id: echo, type: serviceTask, action: test.item.echo, input: {value: 1}, next: ask}
  - {id: ask, type: callActivity, workflow: user, next: end}
  - {id: end, type: endEvent}
`

// TestSystemStarter starts an instance as a trigger does (task 27.1): it runs as the
// actor workflow:<name> with the source system, and a user task stops with an incident.
func TestSystemStarter(t *testing.T) {
	env := newTestEnv(t, "sys", wfSystem, "user", wfUserTask, "seq", wfSequence)
	ctx := context.Background()
	def, _ := env.defs.Get("sys")
	starter := SystemStarter(def)
	if starter != (Starter{Username: "workflow:sys", Source: audit.SourceSystem, Role: "ops"}) || !starter.System() {
		t.Fatalf("starter %+v", starter)
	}
	inst, err := env.e.Start(ctx, StartRequest{Workflow: "sys", Starter: starter,
		Audit: audit.Entry{Actor: starter.Username, ActorSource: starter.Source}})
	if err != nil {
		t.Fatal(err)
	}
	env.settle()
	s := env.get(t, inst.ID)
	// The parent waits for its child.
	if s.Instance.Starter != starter || s.Instance.State != StateRunning || s.Tokens[0].State != TokenCalling {
		t.Fatalf("instance %+v", s.Instance)
	}
	// The called workflow has a user task, which no user can fill in.
	children, _ := env.store.List(ctx, Filter{Workflow: "user"})
	if len(children) != 1 || children[0].Starter != starter {
		t.Fatalf("children %+v", children)
	}
	child := env.get(t, children[0].ID)
	if child.Instance.State != StateIncident || child.Tokens[0].Error.Code != CodeNotSupported {
		t.Errorf("child %+v", child.Tokens)
	}
	// The parent and the child are started by workflow:sys.
	if l := env.audited(t, AuditStart); len(l) != 2 || l[0].Actor != "workflow:sys" || l[1].ActorSource != audit.SourceSystem {
		t.Errorf("start audit %+v", l)
	}

	// Only a workflow with run_as, and only with its role.
	if _, err := env.e.Start(ctx, StartRequest{Workflow: "seq", Starter: Starter{Username: "workflow:seq", Source: audit.SourceSystem},
		Input: map[string]any{"name": "a"}}); err == nil {
		t.Error("system start of a workflow without run_as")
	}
	if _, err := env.e.Start(ctx, StartRequest{Workflow: "sys", Starter: Starter{Username: "workflow:sys", Source: audit.SourceSystem, Role: "other"}}); err == nil {
		t.Error("system start with another role")
	}
}
