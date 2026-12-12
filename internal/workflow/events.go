// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
)

// defaultMaxEventDepth is the depth limit when the configuration doesn't set one.
const defaultMaxEventDepth = 3

// eventQueue is how many events may wait; more are dropped and logged.
const eventQueue = 1000

// Events starts the workflows whose event triggers match successful audit entries (task
// 27.5). Events are delivered at most once, in the order they were recorded; they are
// kept in memory only, so events of the last moments before a stop are lost.
type Events struct {
	defs     DefinitionList
	engine   *Engine
	maxDepth int
	queue    chan audit.Entry
	log      zerolog.Logger
}

// NewEvents returns the dispatcher of events; maxDepth limits chains of workflows
// started by events of other workflows.
func NewEvents(defs DefinitionList, engine *Engine, maxDepth int, log zerolog.Logger) *Events {
	if maxDepth < 1 {
		maxDepth = defaultMaxEventDepth
	}
	return &Events{defs: defs, engine: engine, maxDepth: maxDepth, queue: make(chan audit.Entry, eventQueue),
		log: log.With().Str("component", "workflows").Logger()}
}

// Publish queues an entry of the audit log; it never blocks (audit.Log.OnEntry).
func (ev *Events) Publish(e audit.Entry) {
	if e.Result != audit.ResultSuccess || !ev.subscribed(e.Action) {
		return
	}
	select {
	case ev.queue <- e:
	default:
		ev.log.Error().Str("action", e.Action).Int64("auditId", e.ID).Msg("too many workflow events waiting; event dropped")
	}
}

// subscribed reports whether a loaded workflow has an event trigger for the action.
func (ev *Events) subscribed(action string) bool {
	for _, d := range ev.defs.Definitions() {
		for i := range d.Triggers {
			if d.Triggers[i].Event != "" && d.Triggers[i].Matches(action) {
				return true
			}
		}
	}
	return false
}

// Run delivers the events until ctx ends.
func (ev *Events) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case e := <-ev.queue:
			ev.Deliver(ctx, e)
		}
	}
}

// Deliver starts the workflows whose event triggers match the entry.
func (ev *Events) Deliver(ctx context.Context, e audit.Entry) {
	cause, _ := e.Details["workflowInstance"].(string)
	depth, causeWorkflow := 0, ""
	if cause != "" {
		if s, err := ev.engine.Get(ctx, cause); err == nil {
			depth, causeWorkflow = s.Instance.Starter.Depth, s.Instance.Workflow
		}
	}
	event := map[string]any{
		"id": e.ID, "time": e.Time.UTC().Format(time.RFC3339), "action": e.Action, "target": e.Target,
		"actor": e.Actor, "actorSource": e.ActorSource, "result": e.Result, "details": orEmpty(e.Details),
		"instance": cause, "workflow": causeWorkflow,
	}
	if norm, err := normalize(event); err == nil {
		event, _ = norm.(map[string]any)
	}
	for _, d := range ev.defs.Definitions() {
		for i := range d.Triggers {
			t := &d.Triggers[i]
			if t.Event == "" || !t.Matches(e.Action) {
				continue
			}
			details := map[string]any{"event": e.Action, "eventId": e.ID, "depth": depth + 1}
			if cause != "" {
				details["causedBy"] = cause
			}
			log := ev.log.With().Str("workflow", d.Name).Str("event", e.Action).Int64("auditId", e.ID).Logger()
			if depth >= ev.maxDepth {
				log.Warn().Int("depth", depth).Msg("workflow not started: too many workflows in a chain of events")
				details["error"] = "too many workflows in a chain of events (workflows.max_event_depth)"
				ev.engine.audit.RecordFor(ctx, SystemStarterEntry(d), AuditStart, d.Name, audit.ResultFailure, details)
				continue
			}
			input, ok, err := t.EventInput(event)
			if err != nil {
				log.Warn().Err(err).Msg("event trigger failed")
				details["error"] = err.Error()
				details["trigger"] = TriggerEvent
				ev.engine.audit.RecordFor(ctx, SystemStarterEntry(d), AuditStart, d.Name, audit.ResultFailure, details)
				continue
			}
			if !ok {
				continue
			}
			inst, err := ev.engine.startTrigger(ctx, d.Name, TriggerEvent, input, true, details, depth+1)
			if err != nil {
				log.Warn().Err(err).Msg("workflow not started by an event")
				continue
			}
			log.Info().Str("workflowInstance", inst.ID).Msg("workflow started by an event")
		}
	}
}
