// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// Audit actions of the engine (ADR 0011, "Permissions and audit"); the actions write their
// own entries with the instance ID in the details.
const (
	AuditStart    = "workflow.start"
	AuditEnd      = "workflow.end"
	AuditIncident = "workflow.incident"
	AuditRetry    = "workflow.retry"
	AuditCancel   = "workflow.cancel"
)

// Engine defaults.
const (
	// maxVarsSize limits the instance variables (JSON).
	maxVarsSize = 1 << 20
	// maxRetryDelay caps the doubling delay between retries of an action.
	maxRetryDelay = 5 * time.Minute
	defaultTick   = time.Second
)

// Errors of the engine's API.
var (
	ErrUnknownWorkflow = errors.New("unknown workflow")
	ErrLimit           = errors.New("too many running instances")
	ErrEnded           = errors.New("the instance has ended")
	ErrNoIncident      = errors.New("the instance has no incident")
	// ErrOverlap: a trigger's run is skipped because an instance of its last run hasn't
	// ended (Trigger.Overlap).
	ErrOverlap = errors.New("an instance of the last run hasn't ended")
	// ErrIdentityUnavailable means that the directory can't tell the starter's roles right
	// now; the engine waits and tries again.
	ErrIdentityUnavailable = errors.New("the directory can't be reached")
)

// InputError is invalid input of a workflow.
type InputError struct{ Err error }

func (e *InputError) Error() string { return "input: " + e.Err.Error() }
func (e *InputError) Unwrap() error { return e.Err }

// Definitions returns the loaded workflows by name (Service).
type Definitions interface {
	Get(name string) (*Definition, bool)
}

// Actions returns the actions by ID (action.Registry).
type Actions interface {
	Get(id string) (action.Action, bool)
}

// Identity returns the subject an instance runs as, with the current roles of its starter
// (ADR 0011, "Identity"). It returns ErrIdentityUnavailable if it can't tell right now, and
// another error if the starter may no longer act.
type Identity interface {
	Subject(ctx context.Context, s Starter) (*rbac.Subject, error)
}

// Engine runs the instances (ADR 0011, "Persistence and execution"). Tokens advance under
// one lock; the state is committed to the store before an action starts and after it ends,
// and the actions run outside the lock.
type Engine struct {
	cfg      config.Workflows
	defs     Definitions
	actions  Actions
	identity Identity
	store    Store
	audit    *audit.Log
	log      zerolog.Logger

	// Clock and delays; tests change them.
	now           func() time.Time
	tick          time.Duration
	retryDelay    time.Duration
	identityDelay time.Duration

	// ctx ends when the engine stops; actions run with it.
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu       sync.Mutex
	runs     map[string]*live
	versions map[string]*Definition
	closing  bool
}

// live is an instance that hasn't ended, in memory.
type live struct {
	inst        Instance
	def         *Definition
	tokens      []*Token
	completions []Completion
	// Changes since the last commit, and the actions to start after it.
	removed []string
	history []HistoryEntry
	launch  []launch
	// cancels stops the running actions, by token.
	cancels map[string]context.CancelFunc
	// busy is set while the run is advanced, so that a child that ends meanwhile doesn't
	// advance it again.
	busy bool
}

// launch is an action to start after the next commit.
type launch struct {
	token string
	gen   int
	act   action.Action
	input any
	el    *Element
	// comp is the completion a compensation undoes; 0 for the action of a task.
	comp int
}

// NewEngine creates the engine; Run resumes the stored instances and runs the timers.
func NewEngine(cfg config.Workflows, defs Definitions, actions Actions, identity Identity, store Store, auditLog *audit.Log,
	log zerolog.Logger) *Engine {
	ctx, stop := context.WithCancel(context.Background())
	return &Engine{cfg: cfg, defs: defs, actions: actions, identity: identity, store: store, audit: auditLog,
		log: log.With().Str("component", "workflow-engine").Logger(), now: time.Now, tick: defaultTick,
		retryDelay: 10 * time.Second, identityDelay: time.Minute, ctx: ctx, stop: stop,
		runs: map[string]*live{}, versions: map[string]*Definition{}}
}

// Run resumes the instances of the store, then fires timers and prunes ended instances until
// ctx ends. Running actions are canceled then; their tokens stay running in the store and
// are handled by the next resume.
func (e *Engine) Run(ctx context.Context) error {
	if err := e.Resume(ctx); err != nil {
		e.log.Error().Err(err).Msg("resuming the workflow instances failed")
	}
	t := time.NewTicker(e.tick)
	defer t.Stop()
	lastPrune := time.Time{}
	for {
		select {
		case <-ctx.Done():
			e.mu.Lock()
			e.closing = true
			e.mu.Unlock()
			e.stop()
			e.wg.Wait()
			return nil
		case <-t.C:
			e.Tick()
			if now := e.now(); now.Sub(lastPrune) > time.Hour {
				lastPrune = now
				if n, err := e.store.Prune(ctx, now.Add(-e.cfg.Retention.D())); err != nil {
					e.log.Warn().Err(err).Msg("pruning ended workflow instances failed")
				} else if n > 0 {
					e.log.Info().Int("instances", n).Msg("ended workflow instances pruned")
				}
			}
		}
	}
}

// StartRequest starts an instance.
type StartRequest struct {
	Workflow string
	Input    map[string]any
	// Slot is the UI slot the workflow was started from, Context the page context it passed
	// (keys of the slot); both empty for a start from the workflows page.
	Slot    string
	Context map[string]any
	// Sources loads the options of the data sources of the start form with the starter's
	// permissions.
	Sources form.Sources
	Starter Starter
	// Audit is the base of the start's audit entry (client IP, request ID).
	Audit audit.Entry
	// NoOverlap refuses the start of a trigger with ErrOverlap while an instance that the
	// same kind of trigger started hasn't ended.
	NoOverlap bool
	// Details are added to the details of the start's audit entry (the trigger's data).
	Details map[string]any
}

// Start starts an instance of a loaded workflow with the current version of its file.
func (e *Engine) Start(ctx context.Context, req StartRequest) (Instance, error) {
	def, ok := e.defs.Get(req.Workflow)
	if !ok {
		return Instance{}, ErrUnknownWorkflow
	}
	if req.Starter.System() && (def.RunAs == "" || req.Starter.Role != def.RunAs) {
		return Instance{}, fmt.Errorf("workflow %s: a trigger can only start a workflow with run_as", def.Name)
	}
	if req.Starter.Unattended() && slices.ContainsFunc(def.Elements, func(e Element) bool { return e.Type == TypeUserTask }) {
		return Instance{}, &InputError{Err: errors.New("the workflow has user tasks and needs a user")}
	}
	in := req.Input
	var err error
	// A trigger's start doesn't use the start form, which is for users; an API token's does,
	// with the options of the data sources for the token's role.
	if f, ok := def.StartForm(); ok && (!req.Starter.Unattended() || req.Sources != nil) {
		// The data sources ask the systems: not under the lock.
		if in, err = startValues(ctx, f, in, req.Sources); err != nil {
			return Instance{}, err
		}
	}
	input, err := checkInput(def, in)
	if err != nil {
		return Instance{}, err
	}
	reqCtx, err := jsonMap(req.Context)
	if err != nil {
		return Instance{}, &InputError{Err: fmt.Errorf("context: %w", err)}
	}
	if err := checkSlot(def, req.Slot, reqCtx, req.Starter); err != nil {
		return Instance{}, &InputError{Err: err}
	}
	if err := e.store.PutDefinition(ctx, def.Name, def.Hash, def.Content()); err != nil {
		return Instance{}, fmt.Errorf("storing the workflow version: %w", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if req.NoOverlap && e.triggered(def.Name, req.Starter.Trigger) {
		return Instance{}, ErrOverlap
	}
	if err := e.admit(req.Starter.Username); err != nil {
		return Instance{}, err
	}
	r := e.newRun(def, input, reqCtx, req.Starter, "", "")
	base := req.Audit
	base.Details = map[string]any{"workflowInstance": r.inst.ID}
	details := map[string]any{"version": def.Hash}
	if req.Starter.Trigger != "" {
		details["trigger"] = req.Starter.Trigger
	}
	maps.Copy(details, req.Details)
	e.audit.RecordFor(ctx, base, AuditStart, target(r), audit.ResultSuccess, details)
	e.advance(r)
	return cloneSnapshot(r.snapshot()).Instance, nil
}

// triggered reports whether an instance of the workflow that a trigger of the kind started
// hasn't ended. Called with e.mu held.
func (e *Engine) triggered(workflow, kind string) bool {
	for _, r := range e.runs {
		if r.inst.Workflow == workflow && r.inst.Parent == "" && r.inst.Starter.System() && r.inst.Starter.Trigger == kind {
			return true
		}
	}
	return false
}

// StartTrigger starts an instance for a trigger of the kind (schedule, webhook, event),
// as the role run_as of the workflow (task 27.1). Without overlap, a start while an
// instance of the same kind of trigger runs is refused with ErrOverlap. A start that fails
// otherwise is audited as a failed workflow.start; details are added to the audit entries.
func (e *Engine) StartTrigger(ctx context.Context, name, kind string, input map[string]any, overlap bool, details map[string]any) (Instance, error) {
	return e.startTrigger(ctx, name, kind, input, overlap, details, 0)
}

// startTrigger is StartTrigger with the depth of the instance in a chain of events.
func (e *Engine) startTrigger(ctx context.Context, name, kind string, input map[string]any, overlap bool, details map[string]any, depth int) (Instance, error) {
	def, ok := e.defs.Get(name)
	if !ok {
		return Instance{}, ErrUnknownWorkflow
	}
	st := SystemStarter(def)
	st.Trigger, st.Depth = kind, depth
	base := audit.Entry{Actor: st.Username, ActorSource: st.Source}
	inst, err := e.Start(ctx, StartRequest{Workflow: name, Input: input, Starter: st, Audit: base, NoOverlap: !overlap, Details: details})
	if err != nil && !errors.Is(err, ErrOverlap) {
		d := map[string]any{"trigger": kind, "error": err.Error()}
		maps.Copy(d, details)
		e.audit.RecordFor(ctx, base, AuditStart, name, audit.ResultFailure, d)
	}
	return inst, err
}

// Subject returns the permissions of a starter as they are now.
func (e *Engine) Subject(ctx context.Context, s Starter) (*rbac.Subject, error) {
	return e.identity.Subject(ctx, s)
}

// admit checks the limits of running instances; child instances don't count.
func (e *Engine) admit(user string) error {
	total, mine := 0, 0
	for _, r := range e.runs {
		if r.inst.Parent != "" {
			continue
		}
		total++
		if r.inst.Starter.Username == user {
			mine++
		}
	}
	if total >= e.cfg.MaxInstances || mine >= e.cfg.MaxInstancesPerUser {
		return ErrLimit
	}
	return nil
}

// checkSlot checks the slot a workflow is started from: the workflow has a button there,
// shown for the context. Without a slot there is no context.
func checkSlot(def *Definition, slot string, context map[string]any, starter Starter) error {
	if slot == "" {
		if len(context) > 0 {
			return errors.New("context: only with a slot")
		}
		return nil
	}
	u, ok := def.UIFor(slot)
	if !ok {
		return fmt.Errorf("slot: the workflow has no button in %s", slot)
	}
	shown, err := u.Shown(context, starter)
	if err != nil {
		return err
	}
	if !shown {
		return fmt.Errorf("slot: the button in %s is not shown for this context", slot)
	}
	return nil
}

// startValues validates the start variables with the start form (task 25.7): they are the
// values of its fields, without those that are empty or hidden by their conditions, so that
// the input schema sees only what was filled in.
func startValues(ctx context.Context, f *form.Form, in map[string]any, sources form.Sources) (map[string]any, error) {
	values, err := f.Validate(ctx, in, form.Options{Sources: sources})
	if err != nil {
		var fe form.Errors
		if errors.As(err, &fe) {
			return nil, &InputError{Err: err}
		}
		return nil, err
	}
	out := map[string]any{}
	for _, name := range f.Fields() {
		if v := values[name]; v != nil {
			out[name] = v
		}
	}
	return out, nil
}

// checkInput normalizes the start variables and validates them with the input schema.
func checkInput(def *Definition, in map[string]any) (map[string]any, error) {
	m, err := jsonMap(in)
	if err != nil {
		return nil, &InputError{Err: err}
	}
	if s := def.InputSchema(); s != nil {
		if err := s.Validate(m); err != nil {
			return nil, &InputError{Err: err}
		}
	}
	return m, nil
}

// jsonMap turns a map into JSON-like values (whole numbers as int).
func jsonMap(in map[string]any) (map[string]any, error) {
	if in == nil {
		return map[string]any{}, nil
	}
	v, err := normalize(in)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not an object")
	}
	return m, nil
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// newRun creates an instance with a token on the start event.
func (e *Engine) newRun(def *Definition, input, ctxVars map[string]any, starter Starter, parent, parentToken string) *live {
	now := e.now().UTC()
	r := &live{def: def, cancels: map[string]context.CancelFunc{}, inst: Instance{
		ID: newID(), Workflow: def.Name, Version: def.Hash, Parent: parent, ParentToken: parentToken, State: StateRunning,
		Starter: starter, Input: input, Secret: def.SecretInputs(), Vars: map[string]any{}, Context: ctxVars, Started: now,
		Deadline: now.Add(e.cfg.MaxLifetime.D()),
	}}
	for i := range def.Elements {
		if def.Elements[i].Type == TypeStartEvent {
			r.tokens = append(r.tokens, &Token{ID: newID(), Element: def.Elements[i].ID, State: TokenReady})
		}
	}
	e.runs[r.inst.ID] = r
	e.versions[def.Hash] = def
	return r
}

func target(r *live) string { return r.inst.Workflow + "/" + r.inst.ID }

// base is the base audit entry of the instance's actions.
func (r *live) base() audit.Entry {
	return audit.Entry{Actor: r.inst.Starter.Username, ActorSource: r.inst.Starter.Source,
		Details: map[string]any{"workflowInstance": r.inst.ID}}
}

// env is what the expressions of the instance see.
func (r *live) env() Env {
	return Scope{
		Input: r.inst.Input, Vars: r.inst.Vars, Context: r.inst.Context,
		Starter:  starterVars(r.inst.Starter),
		Instance: map[string]any{"id": r.inst.ID, "workflow": r.inst.Workflow, "started": r.inst.Started.Format(time.RFC3339)},
	}.Env()
}

func (r *live) token(id string) *Token {
	for _, t := range r.tokens {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (r *live) remove(t *Token) {
	r.tokens = slices.DeleteFunc(r.tokens, func(x *Token) bool { return x == t })
	r.removed = append(r.removed, t.ID)
}

func (r *live) record(e *Engine, t *Token, event, code, msg string) {
	r.history = append(r.history, HistoryEntry{Time: e.now().UTC(), Token: t.ID, Element: t.Element, Event: event, Code: code, Message: msg})
}

// snapshot copies the state of the run.
func (r *live) snapshot() Snapshot {
	s := Snapshot{Instance: r.inst, Tokens: make([]Token, 0, len(r.tokens)), Completions: r.completions}
	for _, t := range r.tokens {
		s.Tokens = append(s.Tokens, *t)
	}
	return cloneSnapshot(s)
}

// setVars sets instance variables, within the size limit.
func (r *live) setVars(vars map[string]any) error {
	if len(vars) == 0 {
		return nil
	}
	next := maps.Clone(r.inst.Vars)
	if next == nil {
		next = map[string]any{}
	}
	maps.Copy(next, vars)
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if len(b) > maxVarsSize {
		return fmt.Errorf("the variables are larger than %d KiB", maxVarsSize>>10)
	}
	r.inst.Vars = next
	return nil
}

// commit writes the run to the store.
func (e *Engine) commit(r *live) {
	c := Commit{Snapshot: r.snapshot(), Removed: r.removed, History: r.history}
	r.removed, r.history = nil, nil
	if err := e.store.Commit(context.Background(), c); err != nil {
		e.log.Error().Err(err).Str("instance", r.inst.ID).Msg("storing the workflow instance failed")
	}
}

// advance moves the ready tokens until each runs an action, waits or has ended, then
// commits and starts the actions. Call with e.mu held.
func (e *Engine) advance(r *live) {
	if r.busy {
		return
	}
	r.busy = true
	for !r.ended() {
		i := slices.IndexFunc(r.tokens, func(t *Token) bool { return t.State == TokenReady })
		if i < 0 {
			break
		}
		e.step(r, r.tokens[i])
	}
	r.busy = false
	if r.ended() {
		return
	}
	if len(r.tokens) == 0 {
		e.finish(r, StateCompleted)
		return
	}
	r.inst.State = StateRunning
	if slices.ContainsFunc(r.tokens, func(t *Token) bool { return t.State == TokenIncident }) {
		r.inst.State = StateIncident
	}
	e.commit(r)
	e.launchAll(r)
}

func (r *live) ended() bool { return !r.inst.Ended.IsZero() }

// step enters the element of a ready token, or continues a task (Rerun).
func (e *Engine) step(r *live, t *Token) {
	el := r.def.byID[t.Element]
	if !t.Rerun {
		r.inst.Steps++
		if r.inst.Steps > e.cfg.MaxSteps {
			e.incident(r, t, CodeStepLimit, fmt.Sprintf("more than %d steps", e.cfg.MaxSteps))
			return
		}
		r.record(e, t, EventEntered, "", "")
	}
	switch el.Type {
	case TypeStartEvent, TypeBoundaryEvent:
		e.move(r, t, el.Next)
	case TypeEndEvent:
		r.record(e, t, EventCompleted, "", "")
		r.remove(t)
		if el.Terminate {
			e.finish(r, StateCompleted)
		}
	case TypeServiceTask:
		e.startTask(r, t, el)
	case TypeUserTask:
		if r.inst.Starter.Unattended() {
			// No user waits for the form of an instance a trigger or a token started (a
			// called workflow with a user task).
			e.incident(r, t, CodeNotSupported, "user tasks can't run in an instance without a user")
			return
		}
		e.enterUserTask(r, t, el)
	case TypeExclusiveGateway:
		e.choose(r, t, el)
	case TypeParallelGateway:
		e.parallel(r, t, el)
	case TypeTimerEvent:
		if t.Rerun {
			r.record(e, t, EventCompleted, "", "")
			e.move(r, t, el.Next)
			return
		}
		t.State, t.Due, t.Rerun = TokenWaiting, e.now().UTC().Add(el.Wait.D()), true
	case TypeThrowEvent:
		e.throw(r, t, el)
	case TypeCallActivity:
		e.call(r, t, el)
	}
}

// move sends a token to the targets; more than one forks it.
func (e *Engine) move(r *live, t *Token, targets []string) {
	resetToken(t)
	if len(targets) == 0 {
		r.remove(t)
		return
	}
	t.Element, t.State = targets[0], TokenReady
	for _, to := range targets[1:] {
		r.tokens = append(r.tokens, &Token{ID: newID(), Element: to, State: TokenReady})
	}
}

// resetToken clears what a token knew about its last element.
func resetToken(t *Token) {
	*t = Token{ID: t.ID, Element: t.Element, State: t.State, gen: t.gen + 1}
}

func (e *Engine) choose(r *live, t *Token, el *Element) {
	env := r.env()
	to := ""
	for i := range el.Flows {
		f := &el.Flows[i]
		if f.Default {
			continue
		}
		ok, err := f.Taken(env)
		if err != nil {
			e.incident(r, t, CodeExpression, fmt.Sprintf("flow to %s: %v", f.To, err))
			return
		}
		if ok {
			to = f.To
			break
		}
	}
	if to == "" {
		for _, f := range el.Flows {
			if f.Default {
				to = f.To
			}
		}
	}
	if to == "" {
		e.incident(r, t, CodeNoFlow, "no flow matched and there is no default flow")
		return
	}
	e.move(r, t, []string{to})
}

// parallel forks a token, or joins: a gateway with several incoming flows waits until a
// token arrived on each of them.
func (e *Engine) parallel(r *live, t *Token, el *Element) {
	if in := r.def.incoming[el.ID]; in > 1 {
		t.State = TokenJoining
		var waiting []*Token
		for _, x := range r.tokens {
			if x.Element == el.ID && x.State == TokenJoining {
				waiting = append(waiting, x)
			}
		}
		if len(waiting) < in {
			return
		}
		for _, x := range waiting[:in] {
			if x != t {
				r.remove(x)
			}
		}
	}
	r.record(e, t, EventCompleted, "", "")
	e.move(r, t, el.Next)
}

// setDeadline arms the earliest timer boundary event of a task, or the timeout of a call
// activity.
func (e *Engine) setDeadline(r *live, t *Token, el *Element) {
	now := e.now().UTC()
	t.Deadline, t.DeadlineEvent = time.Time{}, ""
	for _, id := range r.def.boundaries[el.ID] {
		b := r.def.byID[id]
		if b.Event != EventTimer {
			continue
		}
		if d := now.Add(b.After.D()); t.Deadline.IsZero() || d.Before(t.Deadline) {
			t.Deadline, t.DeadlineEvent = d, b.ID
		}
	}
	if el.Type == TypeCallActivity && el.Timeout > 0 {
		if d := now.Add(el.Timeout.D()); t.Deadline.IsZero() || d.Before(t.Deadline) {
			t.Deadline, t.DeadlineEvent = d, ""
		}
	}
}

// startTask prepares the run of a service task's action; it starts after the next commit.
func (e *Engine) startTask(r *live, t *Token, el *Element) {
	if !t.Rerun {
		t.Attempt, t.PollSince = 0, e.now().UTC()
		e.setDeadline(r, t, el)
	}
	t.Rerun = false
	a, ok := e.actions.Get(el.Action)
	if !ok {
		e.incident(r, t, CodeUnknownAction, fmt.Sprintf("the action %s isn't available (is its module configured?)", el.Action))
		return
	}
	in, err := el.EvalInput(r.env())
	if err != nil {
		e.incident(r, t, CodeExpression, err.Error())
		return
	}
	t.State, t.Progress = TokenRunning, ""
	t.gen++
	r.launch = append(r.launch, launch{token: t.ID, gen: t.gen, act: a, input: in, el: el})
}

// launchAll starts the prepared actions. Call with e.mu held, after the commit.
func (e *Engine) launchAll(r *live) {
	for _, l := range r.launch {
		ctx, cancel := context.WithCancel(e.ctx)
		if l.el.Timeout > 0 {
			ctx, cancel = context.WithTimeout(e.ctx, l.el.Timeout.D())
		}
		r.cancels[l.token] = cancel
		e.wg.Add(1)
		go e.runAction(ctx, cancel, r.inst.ID, r.inst.Starter, r.base(), l)
	}
	r.launch = nil
}

// actionResult is the outcome of an action run.
type actionResult struct {
	out any
	err error
	// identity: the starter's roles couldn't be resolved; the run is tried again later.
	identity bool
}

func (e *Engine) runAction(ctx context.Context, cancel context.CancelFunc, id string, starter Starter, base audit.Entry, l launch) {
	defer e.wg.Done()
	defer cancel()
	var res actionResult
	subj, err := e.identity.Subject(ctx, starter)
	switch {
	case errors.Is(err, ErrIdentityUnavailable):
		res = actionResult{err: err, identity: true}
	case err != nil:
		res.err = action.Wrap(action.ErrForbidden, err)
	default:
		rc := action.RunContext{Subject: subj, Audit: base, Progress: func(msg string) { e.progress(id, l, msg) }}
		res.out, res.err = l.act.Run(ctx, rc, l.input)
		if res.err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			res.err = action.Errorf(ErrorTimeout, "the action took longer than %s", l.el.Timeout.D())
		}
	}
	e.finishAction(id, l, res)
}

func (e *Engine) progress(id string, l launch, msg string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r := e.runs[id]; r != nil {
		if t := r.token(l.token); t != nil && t.gen == l.gen {
			t.Progress = msg
		}
	}
}

// retryable are the error codes a task's retries apply to.
var retryable = []string{action.ErrUnavailable, action.ErrBackend, ErrorTimeout}

func (e *Engine) finishAction(id string, l launch, res actionResult) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.runs[id]
	if e.closing || r == nil {
		return
	}
	t := r.token(l.token)
	if t == nil || t.gen != l.gen || t.State != TokenRunning {
		return // interrupted or canceled meanwhile
	}
	delete(r.cancels, t.ID)
	el, now := l.el, e.now().UTC()
	switch {
	case l.comp > 0 && res.err != nil && !res.identity:
		c := r.completion(l.comp)
		e.incident(r, t, action.Code(res.err), fmt.Sprintf("compensating %s: %v", c.Element, res.err))
	case l.comp > 0 && res.err == nil:
		e.compensated(r, t, l, res.out)
	case res.identity:
		r.record(e, t, EventFailed, action.ErrUnavailable, res.err.Error())
		t.State, t.Due, t.Rerun = TokenWaiting, now.Add(e.identityDelay), true
	case res.err != nil:
		code := action.Code(res.err)
		if slices.Contains(retryable, code) && t.Attempt < el.Retries {
			t.Attempt++
			r.record(e, t, EventFailed, code, fmt.Sprintf("%v (retry %d of %d)", res.err, t.Attempt, el.Retries))
			t.State, t.Due, t.Rerun = TokenWaiting, now.Add(e.backoff(t.Attempt)), true
			break
		}
		e.fail(r, t, el, code, res.err.Error())
	default:
		e.completeTask(r, t, l, res.out)
	}
	e.advance(r)
}

func (e *Engine) backoff(attempt int) time.Duration {
	d := e.retryDelay
	for i := 1; i < attempt && d < maxRetryDelay; i++ {
		d *= 2
	}
	return min(d, maxRetryDelay)
}

// completeTask applies the result of a successful action: the poll condition, the output
// mapping and the completion for compensation.
func (e *Engine) completeTask(r *live, t *Token, l launch, out any) {
	el, now := l.el, e.now().UTC()
	result, err := normalize(out)
	if err != nil {
		e.incident(r, t, CodeExpression, fmt.Sprintf("the result of %s: %v", el.Action, err))
		return
	}
	done, err := el.EvalPoll(r.env(), result)
	if err != nil {
		e.incident(r, t, CodeExpression, err.Error())
		return
	}
	if !done {
		if !now.Before(t.PollSince.Add(el.Poll.Timeout.D())) {
			e.fail(r, t, el, ErrorTimeout, fmt.Sprintf("poll.until didn't hold within %s", el.Poll.Timeout.D()))
			return
		}
		t.State, t.Due, t.Rerun = TokenWaiting, now.Add(el.Poll.Every.D()), true
		return
	}
	vars, err := el.EvalOutput(r.env(), result)
	if err != nil {
		e.incident(r, t, CodeExpression, err.Error())
		return
	}
	if err := r.setVars(vars); err != nil {
		e.incident(r, t, CodeVariables, err.Error())
		return
	}
	if l.act.Undo != "" || el.Compensation != "" {
		in, _ := l.input.(map[string]any)
		in = maps.Clone(in)
		for _, f := range l.act.Secrets {
			delete(in, f)
		}
		r.completions = append(r.completions, Completion{Seq: len(r.completions) + 1, Element: el.ID, Action: el.Action,
			Input: in, Output: result})
	}
	r.record(e, t, EventCompleted, "", "")
	e.move(r, t, el.Next)
}

// fail sends a failed task to the first error boundary event that catches the code, or
// stops the token with an incident.
func (e *Engine) fail(r *live, t *Token, el *Element, code, msg string) {
	for _, id := range r.def.boundaries[el.ID] {
		b := r.def.byID[id]
		if b.Event == EventError && (b.ErrorCode == "" || b.ErrorCode == code) {
			r.record(e, t, EventFailed, code, msg)
			e.move(r, t, []string{b.ID})
			return
		}
	}
	e.incident(r, t, code, msg)
}

// incident stops a token until a retry.
func (e *Engine) incident(r *live, t *Token, code, msg string) {
	t.State, t.Error = TokenIncident, &Failure{Code: code, Message: msg}
	r.record(e, t, EventIncident, code, msg)
	e.audit.RecordFor(e.ctx, r.base(), AuditIncident, target(r), audit.ResultFailure,
		map[string]any{"element": t.Element, "code": code, "message": msg})
}

// throw compensates the completed tasks of the instance, or those of el.Task, in reverse
// order (ADR 0011, "Compensation"), one after the other; then the token moves on.
func (e *Engine) throw(r *live, t *Token, el *Element) {
	if !t.Rerun {
		t.Compensating = nil
		for i := len(r.completions) - 1; i >= 0; i-- {
			if c := r.completions[i]; !c.Compensated && (el.Task == "" || c.Element == el.Task) {
				t.Compensating = append(t.Compensating, c.Seq)
			}
		}
	}
	t.Rerun = false
	if len(t.Compensating) == 0 {
		r.record(e, t, EventCompleted, "", "")
		e.move(r, t, el.Next)
		return
	}
	c := r.completion(t.Compensating[0])
	a, in, runEl, err := e.compensation(r, c, el)
	if errors.Is(err, action.ErrNothingToUndo) {
		e.compensated(r, t, launch{comp: c.Seq}, nil)
		return
	}
	if err != nil {
		e.incident(r, t, CodeCompensation, fmt.Sprintf("compensating %s: %v", c.Element, err))
		return
	}
	t.State, t.Progress = TokenRunning, ""
	t.gen++
	r.launch = append(r.launch, launch{token: t.ID, gen: t.gen, act: a, input: in, el: runEl, comp: c.Seq})
}

// compensation returns what undoes a completion: the task's compensation task with its
// input mapping, or the undo action of its action with the input made from the original
// input and output. el is the throw event, used for the undo action.
func (e *Engine) compensation(r *live, c *Completion, el *Element) (action.Action, any, *Element, error) {
	task := r.def.byID[c.Element]
	if task.Compensation != "" {
		h := r.def.byID[task.Compensation]
		a, ok := e.actions.Get(h.Action)
		if !ok {
			return a, nil, nil, fmt.Errorf("the action %s isn't available", h.Action)
		}
		in, err := h.EvalInput(r.env())
		return a, in, h, err
	}
	orig, ok := e.actions.Get(c.Action)
	if !ok {
		return orig, nil, nil, fmt.Errorf("the action %s isn't available", c.Action)
	}
	undo, ok := e.actions.Get(orig.Undo)
	if !ok {
		return undo, nil, nil, fmt.Errorf("the undo action %q of %s isn't available", orig.Undo, c.Action)
	}
	in, err := orig.UndoInput(c.Input, c.Output)
	return undo, in, el, err
}

// compensated notes a finished compensation and continues with the next one.
func (e *Engine) compensated(r *live, t *Token, l launch, out any) {
	c := r.completion(l.comp)
	if h := r.def.byID[c.Element].Compensation; h != "" {
		hel := r.def.byID[h]
		result, err := normalize(out)
		if err == nil {
			var vars map[string]any
			if vars, err = hel.EvalOutput(r.env(), result); err == nil {
				err = r.setVars(vars)
			}
		}
		if err != nil {
			e.incident(r, t, CodeExpression, fmt.Sprintf("compensating %s: %v", c.Element, err))
			return
		}
	}
	c.Compensated = true
	r.history = append(r.history, HistoryEntry{Time: e.now().UTC(), Token: t.ID, Element: c.Element, Event: EventCompensated})
	t.Compensating = t.Compensating[1:]
	t.State, t.Rerun = TokenReady, true
}

func (r *live) completion(seq int) *Completion {
	for i := range r.completions {
		if r.completions[i].Seq == seq {
			return &r.completions[i]
		}
	}
	return &Completion{}
}

// call starts the child instance of a call activity with the current version of the called
// workflow.
func (e *Engine) call(r *live, t *Token, el *Element) {
	def, ok := e.defs.Get(el.Workflow)
	if !ok {
		e.incident(r, t, CodeUnknownCall, fmt.Sprintf("the workflow %s isn't loaded", el.Workflow))
		return
	}
	in, err := el.EvalInput(r.env())
	if err != nil {
		e.incident(r, t, CodeExpression, err.Error())
		return
	}
	if in, err = checkInput(def, in); err != nil {
		e.fail(r, t, el, action.ErrInvalid, fmt.Sprintf("%s: %v", el.Workflow, err))
		return
	}
	if err := e.store.PutDefinition(context.Background(), def.Name, def.Hash, def.Content()); err != nil {
		e.incident(r, t, CodeUnknownCall, fmt.Sprintf("storing the workflow version: %v", err))
		return
	}
	child := e.newRun(def, in, r.inst.Context, r.inst.Starter, r.inst.ID, t.ID)
	if !t.Rerun {
		e.setDeadline(r, t, el)
	}
	t.State, t.Child, t.Rerun = TokenCalling, child.inst.ID, false
	e.audit.RecordFor(e.ctx, child.base(), AuditStart, target(child), audit.ResultSuccess,
		map[string]any{"version": def.Hash, "parent": r.inst.ID})
	e.advance(child)
}

// childEnded continues the call activity of an ended child instance.
func (e *Engine) childEnded(child *live) {
	p := e.runs[child.inst.Parent]
	if p == nil {
		return
	}
	t := p.token(child.inst.ParentToken)
	if t == nil || t.State != TokenCalling || t.Child != child.inst.ID {
		return
	}
	el := p.def.byID[t.Element]
	t.Child = ""
	if child.inst.State != StateCompleted {
		e.fail(p, t, el, CodeCanceled, "the called instance "+child.inst.ID+" was canceled")
	} else if vars, err := el.EvalOutput(p.env(), child.inst.Vars); err != nil {
		e.incident(p, t, CodeExpression, err.Error())
	} else if err := p.setVars(vars); err != nil {
		e.incident(p, t, CodeVariables, err.Error())
	} else {
		p.record(e, t, EventCompleted, "", "")
		e.move(p, t, el.Next)
	}
	e.advance(p)
}

// interrupt stops what a token does: its action, or its child instance.
func (e *Engine) interrupt(r *live, t *Token) {
	t.gen++
	if cancel, ok := r.cancels[t.ID]; ok {
		cancel()
		delete(r.cancels, t.ID)
	}
	if t.Child != "" {
		child := e.runs[t.Child]
		t.Child = ""
		if child != nil {
			e.finish(child, StateCanceled)
		}
	}
}

// finish ends an instance: its tokens are removed, running actions and child instances
// canceled. Call with e.mu held.
func (e *Engine) finish(r *live, state string) {
	for _, t := range slices.Clone(r.tokens) {
		e.interrupt(r, t)
		if state == StateCanceled {
			r.record(e, t, EventCanceled, "", "")
		}
		r.remove(t)
	}
	r.launch = nil
	r.inst.State, r.inst.Ended = state, e.now().UTC()
	r.inst.Input, r.inst.Vars = redact(r.inst), redactVars(r.inst)
	e.commit(r)
	delete(e.runs, r.inst.ID)
	result := audit.ResultSuccess
	if state != StateCompleted {
		result = audit.ResultFailure
	}
	e.audit.RecordFor(e.ctx, r.base(), AuditEnd, target(r), result, map[string]any{"state": state})
	if r.inst.Parent != "" {
		e.childEnded(r)
	}
}

// Tick fires due timers, deadlines and the lifetime limit. Run calls it every second.
func (e *Engine) Tick() {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now().UTC()
	ids := slices.Sorted(maps.Keys(e.runs))
	for _, id := range ids {
		r := e.runs[id]
		if r == nil {
			continue // ended by a parent meanwhile
		}
		changed := false
		if !now.Before(r.inst.Deadline) {
			changed = e.expire(r) || changed
		}
		for _, t := range slices.Clone(r.tokens) {
			switch {
			case !t.Deadline.IsZero() && !now.Before(t.Deadline) &&
				slices.Contains([]string{TokenRunning, TokenWaiting, TokenUser, TokenCalling}, t.State):
				e.fire(r, t)
				changed = true
			case t.State == TokenWaiting && !now.Before(t.Due):
				t.State = TokenReady
				changed = true
			}
		}
		if changed && !r.ended() {
			e.advance(r)
		}
	}
}

// expire stops the waiting tokens of an instance that exceeded its lifetime; running actions
// end first.
func (e *Engine) expire(r *live) bool {
	changed := false
	for _, t := range r.tokens {
		if t.State == TokenRunning || t.State == TokenIncident {
			continue
		}
		t.Suspended = t.State
		e.incident(r, t, CodeLifetime, fmt.Sprintf("the instance runs longer than %s", e.cfg.MaxLifetime.D()))
		changed = true
	}
	return changed
}

// fire handles the deadline of a token: its timer boundary event interrupts the task, or a
// call activity times out.
func (e *Engine) fire(r *live, t *Token) {
	el := r.def.byID[t.Element]
	ev := t.DeadlineEvent
	e.interrupt(r, t)
	if ev != "" {
		r.record(e, t, EventInterrupted, "", "timer "+ev)
		e.move(r, t, []string{ev})
		return
	}
	t.Deadline = time.Time{}
	e.fail(r, t, el, ErrorTimeout, fmt.Sprintf("the called workflow took longer than %s", el.Timeout.D()))
}

// Retry continues the tokens of an instance that have an incident: a task runs its action
// again, other elements are entered again. base is the audit base of the user.
func (e *Engine) Retry(ctx context.Context, id string, base audit.Entry) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.active(ctx, id)
	if err != nil {
		return err
	}
	now, n := e.now().UTC(), 0
	for _, t := range r.tokens {
		if t.State != TokenIncident {
			continue
		}
		el := r.def.byID[t.Element]
		switch code := t.Error.Code; {
		case code == CodeLifetime:
			t.State, t.Suspended = t.Suspended, ""
			if t.State == "" || t.State == TokenIncident {
				t.State = TokenReady
			}
		case el.Type == TypeServiceTask:
			t.State, t.Rerun, t.Attempt, t.PollSince = TokenReady, true, 0, now
			e.setDeadline(r, t, el)
		default:
			if code == CodeStepLimit {
				r.inst.Steps = 0
			}
			t.State, t.Rerun = TokenReady, false
		}
		t.Error = nil
		r.record(e, t, EventRetried, "", "")
		n++
	}
	if n == 0 {
		return ErrNoIncident
	}
	if !now.Before(r.inst.Deadline) {
		r.inst.Deadline = now.Add(e.cfg.MaxLifetime.D())
	}
	base.Details = map[string]any{"workflowInstance": r.inst.ID}
	e.audit.RecordFor(ctx, base, AuditRetry, target(r), audit.ResultSuccess, map[string]any{"tokens": n})
	e.advance(r)
	return nil
}

// Cancel ends an instance: running actions are canceled (what they did stays), child
// instances end too. base is the audit base of the user.
func (e *Engine) Cancel(ctx context.Context, id string, base audit.Entry) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.active(ctx, id)
	if err != nil {
		return err
	}
	base.Details = map[string]any{"workflowInstance": r.inst.ID}
	e.audit.RecordFor(ctx, base, AuditCancel, target(r), audit.ResultSuccess, nil)
	e.finish(r, StateCanceled)
	return nil
}

// active returns a running instance, ErrEnded or ErrNotFound.
func (e *Engine) active(ctx context.Context, id string) (*live, error) {
	if r := e.runs[id]; r != nil {
		return r, nil
	}
	if _, err := e.store.Get(ctx, id); err == nil {
		return nil, ErrEnded
	}
	return nil, ErrNotFound
}

// Get returns an instance: a running one from memory (with the progress of its actions),
// an ended one from the store.
func (e *Engine) Get(ctx context.Context, id string) (Snapshot, error) {
	e.mu.Lock()
	if r := e.runs[id]; r != nil {
		s := r.snapshot()
		e.mu.Unlock()
		return s, nil
	}
	e.mu.Unlock()
	return e.store.Get(ctx, id)
}

// Resume loads the instances that haven't ended and continues them. A task whose action ran
// when dcdash stopped runs again if the action is idempotent; otherwise it gets the incident
// "interrupted", because the action may or may not have happened.
func (e *Engine) Resume(ctx context.Context) error {
	snaps, err := e.store.Active(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var resumed []*live
	for _, s := range snaps {
		if e.runs[s.Instance.ID] != nil {
			continue
		}
		def, err := e.version(ctx, s.Instance.Version)
		if err != nil {
			e.log.Error().Err(err).Str("instance", s.Instance.ID).Msg("the workflow version of an instance can't be read; it stays stopped")
			continue
		}
		r := &live{inst: s.Instance, def: def, completions: s.Completions, cancels: map[string]context.CancelFunc{}}
		for i := range s.Tokens {
			r.tokens = append(r.tokens, &s.Tokens[i])
		}
		e.runs[r.inst.ID] = r
		resumed = append(resumed, r)
	}
	for _, r := range resumed {
		for _, t := range r.tokens {
			if t.State != TokenRunning {
				continue
			}
			el := r.def.byID[t.Element]
			if el.Type == TypeThrowEvent && len(t.Compensating) > 0 {
				// Undo actions are idempotent; a compensation task's action may not be.
				a, _, _, err := e.compensation(r, r.completion(t.Compensating[0]), el)
				if err == nil && a.Idempotent {
					t.State, t.Rerun = TokenReady, true
					continue
				}
			} else if a, ok := e.actions.Get(el.Action); ok && a.Idempotent {
				t.State, t.Rerun = TokenReady, true
				continue
			}
			e.incident(r, t, CodeInterrupted, "dcdash stopped while the action ran; it may or may not have happened")
		}
	}
	for _, r := range resumed {
		if e.runs[r.inst.ID] != nil {
			e.advance(r)
		}
	}
	if len(resumed) > 0 {
		e.log.Info().Int("instances", len(resumed)).Msg("workflow instances resumed")
	}
	return nil
}

// Version returns a definition version by its hash: a loaded one, or the stored content
// parsed again.
func (e *Engine) Version(ctx context.Context, hash string) (*Definition, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.version(ctx, hash)
}

// List returns instances from the store, the newest first.
func (e *Engine) List(ctx context.Context, f Filter) ([]Instance, error) { return e.store.List(ctx, f) }

// History returns the history of an instance.
func (e *Engine) History(ctx context.Context, id string) ([]HistoryEntry, error) {
	return e.store.History(ctx, id)
}

// version returns a definition version: a loaded one, or the stored content parsed again.
func (e *Engine) version(ctx context.Context, hash string) (*Definition, error) {
	if d, ok := e.versions[hash]; ok {
		return d, nil
	}
	name, content, err := e.store.Definition(ctx, hash)
	if err != nil {
		return nil, err
	}
	if d, ok := e.defs.Get(name); ok && d.Hash == hash {
		e.versions[hash] = d
		return d, nil
	}
	d, err := ParseVersion(name, content)
	if err != nil {
		return nil, err
	}
	e.versions[hash] = d
	return d, nil
}
