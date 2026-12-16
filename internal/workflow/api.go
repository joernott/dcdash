// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/hlog"

	"github.com/joernott/dcdash/internal/apitoken"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// Module is the permission module of workflows: workflow:<name>:<resource>:<action>.
const Module = "workflow"

// Permission resources.
const (
	ResourceDefinition = "definition"
	ResourceInstance   = "instance"
)

// Limits of the instance list.
const (
	defaultListLimit = 100
	maxListLimit     = 1000
)

// Loaded are the loaded workflows (Service).
type Loaded interface {
	Definitions() []*Definition
	Get(name string) (*Definition, bool)
}

// FormSources loads the options of the data sources of forms with the permissions of a
// user (task 25.5).
type FormSources interface {
	Values(ctx context.Context, subj *rbac.Subject, source string, params map[string]string) ([]any, error)
}

// API serves the workflows and their instances (task 24.9).
type API struct {
	defs      Loaded
	engine    *Engine
	sources   FormSources
	scheduler *Scheduler
	tokens    Tokens
	webhooks  map[string]config.Webhook
}

// Tokens verifies API tokens (apitoken.Store).
type Tokens interface {
	Verify(ctx context.Context, bearer string) (apitoken.Token, error)
}

// WithTokens accepts starts with API tokens (task 27.3).
func (a *API) WithTokens(t Tokens) *API {
	a.tokens = t
	return a
}

// WithScheduler shows the next runs of the schedules (task 27.2).
func (a *API) WithScheduler(s *Scheduler) *API {
	a.scheduler = s
	return a
}

// NewAPI returns the API of the loaded workflows and the engine; sources may be nil (forms
// with data sources are refused then).
func NewAPI(defs Loaded, engine *Engine, sources FormSources) *API {
	return &API{defs: defs, engine: engine, sources: sources}
}

// sourcesFor returns the data sources of forms with the permissions of a user.
func (a *API) sourcesFor(subj *rbac.Subject) form.Sources {
	if a.sources == nil {
		return nil
	}
	return func(ctx context.Context, source string, params map[string]string) ([]any, error) {
		return a.sources.Values(ctx, subj, source, params)
	}
}

// Register adds the routes.
func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/workflows", a.handleList)
	mux.HandleFunc("GET /api/v1/workflows/{name}", a.handleGet)
	mux.HandleFunc("POST /api/v1/workflows/{name}/instances", a.handleStart)
	mux.HandleFunc("POST /api/v1/workflows/{name}/start", a.handleTokenStart)
	mux.HandleFunc("POST /api/v1/webhooks/{name}", a.handleWebhook)
	mux.HandleFunc("GET /api/v1/workflow-instances", a.handleInstances)
	mux.HandleFunc("GET /api/v1/workflow-instances/{id}", a.handleInstance)
	mux.HandleFunc("POST /api/v1/workflow-instances/{id}/retry", a.handleRetry)
	mux.HandleFunc("POST /api/v1/workflow-instances/{id}/cancel", a.handleCancel)
	mux.HandleFunc("GET /api/v1/workflow-tasks", a.handleTasks)
	mux.HandleFunc("GET /api/v1/workflow-instances/{id}/tasks/{token}", a.handleTask)
	mux.HandleFunc("POST /api/v1/workflow-instances/{id}/tasks/{token}", a.handleCompleteTask)
	mux.HandleFunc("POST /api/v1/workflow-forms/preview", a.handlePreview)
	mux.HandleFunc("GET /api/v1/workflow-slots", a.handleSlots)
	mux.HandleFunc("POST /api/v1/workflow-buttons", a.handleButtons)
}

func perm(name, resource string, action rbac.Action) rbac.Permission {
	return rbac.P(Module, name, resource, action)
}

// canRead reports whether the subject may see the definition of a workflow.
func canRead(subj *rbac.Subject, name string) bool {
	return subj.Can(perm(name, ResourceDefinition, rbac.ActionRead))
}

// canStart reports whether the subject may start a workflow.
func canStart(subj *rbac.Subject, name string) bool {
	return subj.Can(perm(name, ResourceInstance, rbac.ActionOperate))
}

// canSee reports whether the subject may see, retry and cancel an instance: its own with
// operate, any with admin.
func canSee(subj *rbac.Subject, inst Instance) bool {
	if subj.Can(perm(inst.Workflow, ResourceInstance, rbac.ActionAdmin)) {
		return true
	}
	return inst.Starter.Username == subj.Username && canStart(subj, inst.Workflow)
}

// adminOfAny reports whether the subject may see the instances of other users of some
// workflow.
func adminOfAny(subj *rbac.Subject) bool {
	for _, p := range subj.Permissions {
		// A pattern matches itself, so this asks whether p grants admin on some workflow.
		if p.Grants(rbac.P(Module, p.Instance, ResourceInstance, rbac.ActionAdmin)) {
			return true
		}
	}
	return false
}

func subject(w http.ResponseWriter, r *http.Request) *rbac.Subject {
	subj := auth.SubjectFromContext(r.Context())
	if subj == nil {
		httpx.WriteError(w, http.StatusUnauthorized, "not_authenticated", "not logged in")
	}
	return subj
}

// DefinitionInfo describes a workflow in the list.
type DefinitionInfo struct {
	Name        string `json:"name"`
	Title       Text   `json:"title"`
	Description Text   `json:"description,omitempty"`
	// Version is the hash of the current file, Modified its modification time.
	Version  string    `json:"version"`
	Modified time.Time `json:"modified"`
	// Input is the JSON Schema of the start variables.
	Input    map[string]any `json:"input,omitempty"`
	CanStart bool           `json:"canStart"`
	CanRead  bool           `json:"canRead"`
	// RunAs is the role of the triggers, Triggers the triggers with their runs (Sprint 27).
	RunAs    string        `json:"runAs,omitempty"`
	Triggers []TriggerInfo `json:"triggers,omitempty"`
}

// TriggerInfo describes a trigger of a workflow.
type TriggerInfo struct {
	Kind     string `json:"kind"`
	Schedule string `json:"schedule,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Overlap  bool   `json:"overlap,omitempty"`
	// Webhook names the webhook, Event the audit action (task 27.5), When the condition
	// of either.
	Webhook string `json:"webhook,omitempty"`
	Event   string `json:"event,omitempty"`
	When    string `json:"when,omitempty"`
	// Next is the next planned run of a schedule, Last the start of the last instance that
	// a trigger of this kind started.
	Next *time.Time `json:"next,omitempty"`
	Last *time.Time `json:"last,omitempty"`
}

// triggers returns the triggers of a workflow with their next and last runs.
func (a *API) triggers(ctx context.Context, d *Definition) []TriggerInfo {
	if len(d.Triggers) == 0 {
		return nil
	}
	var next map[int]time.Time
	if a.scheduler != nil {
		next = a.scheduler.Next(d.Name)
	}
	last := map[string]time.Time{}
	if l, err := a.engine.List(ctx, Filter{Workflow: d.Name, Starter: SystemStarter(d).Username, Limit: 100}); err == nil {
		for _, inst := range l {
			if k := inst.Starter.Trigger; k != "" && last[k].IsZero() {
				last[k] = inst.Started
			}
		}
	}
	out := make([]TriggerInfo, 0, len(d.Triggers))
	for i := range d.Triggers {
		t := &d.Triggers[i]
		ti := TriggerInfo{Kind: t.Kind(), Schedule: t.Schedule, Timezone: t.Timezone, Overlap: t.Overlap, Webhook: t.Webhook, Event: t.Event, When: t.When}
		if n, ok := next[i]; ok && !n.IsZero() {
			n = n.UTC()
			ti.Next = &n
		}
		if l, ok := last[ti.Kind]; ok {
			l = l.UTC()
			ti.Last = &l
		}
		out = append(out, ti)
	}
	return out
}

// DefinitionDetail is a workflow with the content of its file (definition:read only).
type DefinitionDetail struct {
	DefinitionInfo
	Content string `json:"content,omitempty"`
	// StartForm is the form of the start event, which replaces the form generated from the
	// input schema (task 25.7).
	StartForm *form.Form `json:"startForm,omitempty"`
	// Diagram is the structure of the workflow for its diagram (task 26.4; definition:read
	// only).
	Diagram *Diagram `json:"diagram,omitempty"`
}

func info(subj *rbac.Subject, d *Definition) DefinitionInfo {
	return DefinitionInfo{Name: d.Name, Title: d.Title, Description: d.Description, Version: d.Hash,
		Modified: d.ModTime.UTC(), Input: d.Input, CanStart: canStart(subj, d.Name), CanRead: canRead(subj, d.Name), RunAs: d.RunAs}
}

func (a *API) handleList(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	out := []DefinitionInfo{}
	for _, d := range a.defs.Definitions() {
		if i := info(subj, d); i.CanStart || i.CanRead {
			i.Triggers = a.triggers(r.Context(), d)
			out = append(out, i)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// definition returns the workflow of the request, or writes 404 if it isn't loaded or the
// user may neither see nor start it.
func (a *API) definition(w http.ResponseWriter, r *http.Request, subj *rbac.Subject) (*Definition, bool) {
	name := r.PathValue("name")
	d, ok := a.defs.Get(name)
	if !ok || (!canRead(subj, name) && !canStart(subj, name)) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "workflow not found")
		return nil, false
	}
	return d, true
}

func (a *API) handleGet(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	d, ok := a.definition(w, r, subj)
	if !ok {
		return
	}
	out := DefinitionDetail{DefinitionInfo: info(subj, d)}
	out.Triggers = a.triggers(r.Context(), d)
	if f, ok := d.StartForm(); ok {
		out.StartForm = f
	}
	if out.CanRead {
		// The file, not the stored version: with forms, that is a bundle of the workflow
		// and its forms (task 28.8.3).
		out.Content = string(d.workflowContent())
		dia := d.Diagram()
		out.Diagram = &dia
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// StartBody is the body of POST /api/v1/workflows/{name}/instances.
type StartBody struct {
	Input map[string]any `json:"input"`
	// Slot is the UI slot the workflow is started from, Context the page context it passed.
	Slot    string         `json:"slot,omitempty"`
	Context map[string]any `json:"context,omitempty"`
}

func (a *API) handleStart(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	d, ok := a.definition(w, r, subj)
	if !ok || !auth.Check(w, r, perm(d.Name, ResourceInstance, rbac.ActionOperate)) {
		return
	}
	var body StartBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	starter := Starter{Username: subj.Username, Source: audit.SourceAnonymous}
	if s := session.FromContext(r.Context()); s != nil {
		starter.DisplayName, starter.Source = s.DisplayName, s.Source
	}
	if auth.IsToken(r) && len(subj.Roles) == 1 {
		// An API token with the REST API (task 29.2): the instance runs as the token's role,
		// like one started with POST /api/v1/workflows/{name}/start.
		starter.Source, starter.Role, starter.Trigger = audit.SourceToken, subj.Roles[0], TriggerAPI
	}
	inst, err := a.engine.Start(r.Context(), StartRequest{Workflow: d.Name, Input: body.Input, Slot: body.Slot, Context: body.Context,
		Sources: a.sourcesFor(subj), Starter: starter, Audit: audit.FromRequest(r, "", "", "")})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, withoutSecrets(inst))
}

// TokenStartBody is the body of POST /api/v1/workflows/{name}/start.
type TokenStartBody struct {
	Input map[string]any `json:"input"`
}

// handleTokenStart starts a workflow with an API token (task 27.3): the instance runs as
// the token's role. Every use is audited.
func (a *API) handleTokenStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	base := audit.FromRequest(r, "", "", "")
	base.Actor, base.ActorSource = "", audit.SourceToken
	fail := func(status int, code, msg string, tok apitoken.Token, result string) {
		e := base
		if e.Actor = tok.Actor(); tok.Name == "" {
			e.Actor, e.ActorSource = "", audit.SourceAnonymous
		}
		a.engine.audit.RecordFor(r.Context(), e, apitoken.AuditUse, name, result, map[string]any{"error": msg, "workflow": name})
		httpx.WriteError(w, status, code, msg)
	}
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if a.tokens == nil || !ok {
		fail(http.StatusUnauthorized, "not_authenticated", "an API token is required (Authorization: Bearer)", apitoken.Token{}, audit.ResultDenied)
		return
	}
	tok, err := a.tokens.Verify(r.Context(), strings.TrimSpace(bearer))
	if err != nil {
		if !errors.Is(err, apitoken.ErrInvalid) {
			hlog.FromRequest(r).Error().Err(err).Msg("cannot verify an API token")
			httpx.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		fail(http.StatusUnauthorized, "invalid_token", "invalid, revoked or expired API token", tok, audit.ResultDenied)
		return
	}
	base.Actor = tok.Actor()
	d, loaded := a.defs.Get(name)
	if !tok.Allows(name) || !loaded {
		fail(http.StatusNotFound, "not_found", "the token may not start this workflow, or it doesn't exist", tok, audit.ResultDenied)
		return
	}
	var body TokenStartBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		fail(http.StatusBadRequest, "invalid_request", err.Error(), tok, audit.ResultFailure)
		return
	}
	starter := Starter{Username: tok.Actor(), Source: audit.SourceToken, Role: tok.Role, Trigger: TriggerAPI}
	var sources form.Sources
	if _, ok := d.StartForm(); ok {
		subj, err := a.engine.Subject(r.Context(), starter)
		if err != nil {
			fail(http.StatusForbidden, "forbidden", err.Error(), tok, audit.ResultDenied)
			return
		}
		if sources = a.sourcesFor(subj); sources == nil {
			sources = func(context.Context, string, map[string]string) ([]any, error) { return nil, nil }
		}
	}
	inst, err := a.engine.Start(r.Context(), StartRequest{Workflow: name, Input: body.Input, Sources: sources, Starter: starter,
		Audit: base, Details: map[string]any{"token": tok.ID}})
	if err != nil {
		e := base
		a.engine.audit.RecordFor(r.Context(), e, apitoken.AuditUse, name, audit.ResultFailure, map[string]any{"error": err.Error(), "workflow": name})
		a.writeError(w, r, err)
		return
	}
	a.engine.audit.RecordFor(r.Context(), base, apitoken.AuditUse, name, audit.ResultSuccess,
		map[string]any{"workflow": name, "workflowInstance": inst.ID})
	httpx.WriteJSON(w, http.StatusCreated, withoutSecrets(inst))
}

// writeError maps an error of the engine to a response.
func (a *API) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var (
		ie *InputError
		fe form.Errors
	)
	switch {
	case errors.As(err, &fe):
		httpx.WriteFieldErrors(w, http.StatusBadRequest, "invalid_input", err.Error(), fe)
	case errors.As(err, &ie):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_input", err.Error())
	case errors.Is(err, ErrNoTask):
		httpx.WriteError(w, http.StatusConflict, "no_task", err.Error())
	case errors.Is(err, ErrUnknownWorkflow), errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "workflow instance not found")
	case errors.Is(err, ErrLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, "limit", err.Error())
	case errors.Is(err, ErrEnded):
		httpx.WriteError(w, http.StatusConflict, "ended", err.Error())
	case errors.Is(err, ErrNoIncident):
		httpx.WriteError(w, http.StatusConflict, "no_incident", err.Error())
	default:
		hlog.FromRequest(r).Error().Err(err).Msg("workflow request failed")
		httpx.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func (a *API) handleInstances(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	q := r.URL.Query()
	limit := defaultListLimit
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxListLimit {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "limit must be 1 to 1000")
			return
		}
		limit = n
	}
	f := Filter{Workflow: q.Get("workflow"), Active: q.Get("active") == "true", Limit: maxListLimit}
	if !adminOfAny(subj) || q.Get("mine") == "true" {
		f.Starter = subj.Username
	}
	list, err := a.engine.List(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := []Instance{}
	for _, inst := range list {
		if len(out) == limit {
			break
		}
		if canSee(subj, inst) {
			out = append(out, summary(inst))
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// summary drops the variables of an instance for the list.
func summary(inst Instance) Instance {
	inst.Input, inst.Vars, inst.Context = nil, nil, nil
	return inst
}

// InstanceDetail is an instance with its tokens, completed tasks and history.
type InstanceDetail struct {
	Snapshot
	History []HistoryEntry `json:"history"`
	// Title is the title of the workflow version the instance runs with, Elements its
	// elements by ID.
	Title    Text                   `json:"title,omitempty"`
	Elements map[string]ElementInfo `json:"elements,omitempty"`
	// Diagram is the structure of the workflow version, shown with the state of the
	// instance (task 26.4).
	Diagram *Diagram `json:"diagram,omitempty"`
}

// ElementInfo describes an element of the workflow for the instance page.
type ElementInfo struct {
	Type string `json:"type"`
	Name Text   `json:"name,omitempty"`
}

// visible returns the snapshot of the instance of the request, or writes 404 if it doesn't
// exist or the user may not see it.
func (a *API) visible(w http.ResponseWriter, r *http.Request, subj *rbac.Subject) (Snapshot, bool) {
	s, err := a.engine.Get(r.Context(), r.PathValue("id"))
	if errors.Is(err, ErrNotFound) || (err == nil && !canSee(subj, s.Instance)) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "workflow instance not found")
		return Snapshot{}, false
	}
	if err != nil {
		a.writeError(w, r, err)
		return Snapshot{}, false
	}
	return s, true
}

func (a *API) handleInstance(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	s, ok := a.visible(w, r, subj)
	if !ok {
		return
	}
	history, err := a.engine.History(r.Context(), s.Instance.ID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	d, _ := a.engine.Version(r.Context(), s.Instance.Version)
	out := InstanceDetail{Snapshot: s, History: history}
	if out.Tokens == nil {
		out.Tokens = []Token{}
	}
	if out.Completions == nil {
		out.Completions = []Completion{}
	}
	if out.History == nil {
		out.History = []HistoryEntry{}
	}
	if d != nil {
		out.Title = d.Title
		out.Elements = make(map[string]ElementInfo, len(d.Elements))
		for _, el := range d.Elements {
			out.Elements[el.ID] = ElementInfo{Type: el.Type, Name: el.Name}
		}
		dia := d.Diagram()
		out.Diagram = &dia
	}
	out.Instance = withoutSecrets(s.Instance)
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *API) handleRetry(w http.ResponseWriter, r *http.Request) {
	a.operate(w, r, a.engine.Retry)
}

func (a *API) handleCancel(w http.ResponseWriter, r *http.Request) {
	a.operate(w, r, a.engine.Cancel)
}

func (a *API) operate(w http.ResponseWriter, r *http.Request, op func(context.Context, string, audit.Entry) error) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	s, ok := a.visible(w, r, subj)
	if !ok {
		return
	}
	if err := op(r.Context(), s.Instance.ID, audit.FromRequest(r, "", "", "")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// withoutSecrets replaces the secret start variables of an instance by SecretValue.
func withoutSecrets(inst Instance) Instance {
	inst.Input, inst.Vars = redact(inst), redactVars(inst)
	return inst
}

// handleTasks lists the open user tasks of the user, of the workflows the user may still
// start.
func (a *API) handleTasks(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	out := []UserTask{}
	for _, t := range a.engine.Tasks(subj.Username) {
		if canStart(subj, t.Workflow) {
			out = append(out, t)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// task checks that the user may work on the task of the request: the user started the
// instance and may still start the workflow.
func (a *API) task(w http.ResponseWriter, r *http.Request, subj *rbac.Subject) (TaskForm, bool) {
	tf, err := a.engine.Task(r.Context(), r.PathValue("id"), r.PathValue("token"), subj.Username)
	if err == nil && !canStart(subj, tf.Workflow) {
		err = ErrNotFound
	}
	if err != nil {
		a.writeError(w, r, err)
		return TaskForm{}, false
	}
	return tf, true
}

func (a *API) handleTask(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	if tf, ok := a.task(w, r, subj); ok {
		httpx.WriteJSON(w, http.StatusOK, tf)
	}
}

// TaskBody is the body of POST /api/v1/workflow-instances/{id}/tasks/{token}.
type TaskBody struct {
	Values map[string]any `json:"values"`
}

func (a *API) handleCompleteTask(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	if _, ok := a.task(w, r, subj); !ok {
		return
	}
	var body TaskBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	err := a.engine.CompleteTask(r.Context(), CompleteRequest{Instance: r.PathValue("id"), Token: r.PathValue("token"),
		User: subj.Username, Values: body.Values, Sources: a.sourcesFor(subj), Audit: audit.FromRequest(r, "", "", "")})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PreviewBody is the body of POST /api/v1/workflow-forms/preview.
type PreviewBody struct {
	// Content is the form file (YAML or JSON).
	Content string `json:"content"`
	// Values are checked with the form like submitted values, if given.
	Values map[string]any `json:"values,omitempty"`
}

// Preview is the result of a form preview: the form, and with values the result of the
// server's validation.
type Preview struct {
	Form *form.Form `json:"form"`
	// Checked tells that values were checked: Values are then the values as a workflow
	// would get them, or Errors what is wrong.
	Checked bool              `json:"checked"`
	Values  map[string]any    `json:"values,omitempty"`
	Errors  []form.FieldError `json:"errors,omitempty"`
}

// sourceSpecs lets the preview check the data sources a form names.
type sourceSpecs interface{ Specs() []formsource.Spec }

// handlePreview parses a form file for designers and checks values with it (task 25.8),
// without a workflow: workflow:*:definition:read.
func (a *API) handlePreview(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil || !auth.Check(w, r, perm("*", ResourceDefinition, rbac.ActionRead)) {
		return
	}
	var body PreviewBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	f, err := form.Parse("preview", []byte(body.Content))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_form", err.Error())
		return
	}
	if s, ok := a.sources.(sourceSpecs); ok {
		if errs := FormSourceErrors(f, s.Specs()); len(errs) > 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_form", errors.Join(errs...).Error())
			return
		}
	}
	out := Preview{Form: f, Checked: body.Values != nil}
	if out.Checked {
		values, err := f.Validate(r.Context(), body.Values, form.Options{Sources: a.sourcesFor(subj)})
		var fe form.Errors
		switch {
		case errors.As(err, &fe):
			out.Errors = fe
		case err != nil:
			hlog.FromRequest(r).Warn().Err(err).Msg("form preview")
			httpx.WriteError(w, http.StatusBadGateway, "upstream_error", err.Error())
			return
		default:
			out.Values = values
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// maxContexts limits the contexts of one buttons request (the rows of a table).
const maxContexts = 1000

// ButtonsRequest is the body of POST /api/v1/workflow-buttons: the slot of a page and the
// contexts of its places (one per table row, for example).
type ButtonsRequest struct {
	Slot     string           `json:"slot"`
	Contexts []map[string]any `json:"contexts"`
}

// Button is a workflow with a button in the slot, and the indexes of the contexts it is
// shown for.
type Button struct {
	Workflow string `json:"workflow"`
	Title    Text   `json:"title"`
	Label    Text   `json:"label"`
	Icon     string `json:"icon,omitempty"`
	Contexts []int  `json:"contexts"`
}

func (a *API) handleSlots(w http.ResponseWriter, r *http.Request) {
	if subject(w, r) == nil {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Slots)
}

// handleButtons returns the buttons of a slot for the user: of the workflows the user may
// start, with their conditions evaluated for each context.
func (a *API) handleButtons(w http.ResponseWriter, r *http.Request) {
	subj := subject(w, r)
	if subj == nil {
		return
	}
	var body ButtonsRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if _, ok := SlotByName(body.Slot); !ok {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "unknown slot")
		return
	}
	if len(body.Contexts) > maxContexts {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("at most %d contexts", maxContexts))
		return
	}
	starter := Starter{Username: subj.Username}
	if s := session.FromContext(r.Context()); s != nil {
		starter.DisplayName = s.DisplayName
	}
	contexts := make([]map[string]any, len(body.Contexts))
	for i, c := range body.Contexts {
		m, err := jsonMap(c)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("contexts[%d]: %v", i, err))
			return
		}
		if err := checkContext(body.Slot, m); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("contexts[%d]: %v", i, err))
			return
		}
		contexts[i] = m
	}
	out := []Button{}
	for _, d := range a.defs.Definitions() {
		u, ok := d.UIFor(body.Slot)
		if !ok || !canStart(subj, d.Name) {
			continue
		}
		b := Button{Workflow: d.Name, Title: d.Title, Label: u.Label, Icon: u.Icon, Contexts: []int{}}
		for i, c := range contexts {
			shown, err := u.Shown(c, starter)
			if err != nil {
				hlog.FromRequest(r).Debug().Err(err).Str("workflow", d.Name).Str("slot", body.Slot).Msg("condition of a button")
				continue
			}
			if shown {
				b.Contexts = append(b.Contexts, i)
			}
		}
		if len(b.Contexts) > 0 {
			out = append(out, b)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
