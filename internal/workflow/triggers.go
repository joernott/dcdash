// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Kinds of triggers: how an instance was started without a user (Starter.Trigger).
const (
	TriggerSchedule = "schedule"
	TriggerAPI      = "api"     // an API token (task 27.3)
	TriggerWebhook  = "webhook" // a signed request (task 27.4)
	TriggerEvent    = "event"   // an audit entry (task 27.5)
)

// The names the expressions of a webhook trigger can use.
const (
	VarPayload = "payload" // the JSON body of the request
	VarHeaders = "headers" // the request headers, by lower-case name
	VarEvent   = "event"   // the audit entry of an event trigger
)

// eventPattern is an audit action, optionally ending with * (any action with this prefix).
var eventPattern = regexp.MustCompile(`^([a-z0-9_]+\.)*([a-z0-9_]+|\*)$`)

// Trigger starts a workflow without a user (ADR 0011, W3, Sprint 27). The instance runs as
// the role run_as of the definition.
type Trigger struct {
	// Schedule is a cron expression with five fields (minute, hour, day of month, month,
	// day of week) in Timezone (default: the time zone of the server).
	Schedule string `yaml:"schedule"`
	Timezone string `yaml:"timezone"`
	// Overlap allows a run while an instance of an earlier run hasn't ended.
	Overlap bool `yaml:"overlap"`
	// Input are the start variables, checked against the input schema. For a webhook they
	// are templates over payload and headers, checked when a request comes.
	Input map[string]any `yaml:"input"`
	// Webhook names a webhook of the configuration (workflows.webhooks); When is the
	// condition under which a request starts the workflow (default: always).
	Webhook string `yaml:"webhook"`
	When    string `yaml:"when"`
	// Event is the audit action that starts the workflow; a trailing * matches every
	// action with that prefix (task 27.5).
	Event string `yaml:"event"`

	Line     int `yaml:"-"`
	schedule cron.Schedule
	location *time.Location
	when     *condition
	input    evaluator
}

// allHours are the bits of the hours 0 to 23 of a cron.SpecSchedule.
const allHours = 1<<24 - 1

// cronParser parses the five standard fields and the descriptors (@daily, @hourly, ...).
var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Kind returns the kind of the trigger.
func (t *Trigger) Kind() string {
	switch {
	case t.Webhook != "":
		return TriggerWebhook
	case t.Event != "":
		return TriggerEvent
	}
	return TriggerSchedule
}

// Matches reports whether an event trigger listens to the audit action.
func (t *Trigger) Matches(action string) bool {
	if prefix, ok := strings.CutSuffix(t.Event, "*"); ok {
		return strings.HasPrefix(action, prefix)
	}
	return t.Event == action
}

// WebhookInput evaluates a webhook trigger for a request: ok is false if its condition
// doesn't hold; input are the start variables.
func (t *Trigger) WebhookInput(payload any, headers map[string]any) (input map[string]any, ok bool, err error) {
	return t.evaluate(Env{VarPayload: payload, VarHeaders: headers})
}

// EventInput evaluates an event trigger for an event, like WebhookInput.
func (t *Trigger) EventInput(event map[string]any) (input map[string]any, ok bool, err error) {
	return t.evaluate(Env{VarEvent: event})
}

func (t *Trigger) evaluate(env Env) (input map[string]any, ok bool, err error) {
	if t.when != nil {
		if ok, err := t.when.Eval(env); err != nil || !ok {
			return nil, false, err
		}
	}
	if t.input == nil {
		return map[string]any{}, true, nil
	}
	v, err := t.input(env)
	if err != nil {
		return nil, false, fmt.Errorf("input: %w", err)
	}
	input, _ = v.(map[string]any)
	return input, true, nil
}

// validateWebhook checks and compiles a webhook or event trigger.
func (t *Trigger) validateWebhook(p *problems, at string) {
	known := []string{VarPayload, VarHeaders}
	if t.Event != "" {
		known = []string{VarEvent}
		if t.Webhook != "" {
			p.add(nil, "%s: either webhook or event", at)
		}
		if !eventPattern.MatchString(t.Event) {
			p.add(nil, "%s: event %q: an audit action like dns.record.create, or a prefix ending with * (dns.*)", at, t.Event)
		}
	}
	if t.Schedule != "" || t.Timezone != "" || t.Overlap {
		p.add(nil, "%s: %s triggers have no schedule, timezone or overlap", at, t.Kind())
	}
	c := compiler{known: known, only: true}
	if t.When != "" {
		w, err := c.condition(t.When, false)
		if err != nil {
			p.add(nil, "%s: when: %v", at, err)
		}
		t.when = w
	}
	if t.Input != nil {
		ev, err := c.value(t.Input, false)
		if err != nil {
			p.add(nil, "%s: input: %v", at, err)
		}
		t.input = ev
	}
}

// Next returns the first time after t at which the schedule fires. As in cron, a schedule
// with fixed hours fires once at a wall-clock time that the change back from summer time
// repeats (at its first occurrence); one that runs every hour fires in both hours.
func (t *Trigger) Next(after time.Time) time.Time {
	if t.schedule == nil {
		return time.Time{}
	}
	n := t.schedule.Next(after.In(t.location))
	for i := 0; i < 2 && repeated(n, t.schedule); i++ {
		n = t.schedule.Next(n)
	}
	return n.UTC()
}

// repeated reports whether the wall-clock time of n already happened an hour earlier (the
// change back from summer time) and the schedule fired then.
func repeated(n time.Time, s cron.Schedule) bool {
	if spec, ok := s.(*cron.SpecSchedule); !ok || spec.Hour&allHours == allHours {
		return false
	}
	earlier := n.Add(-time.Hour)
	if earlier.Format("2006-01-02 15:04") != n.Format("2006-01-02 15:04") {
		return false
	}
	return s.Next(earlier.Add(-time.Second)).Equal(earlier)
}

// validateTriggers checks the triggers: they need run_as; a schedule needs a valid cron
// expression and time zone and input that the input schema accepts; a webhook valid
// expressions.
func (d *Definition) validateTriggers(p *problems) {
	if len(d.Triggers) > 0 && d.RunAs == "" {
		p.add(nil, "triggers: need run_as, the role the instances run as")
	}
	for i := range d.Triggers {
		t := &d.Triggers[i]
		at := fmt.Sprintf("triggers[%d] (line %d)", i, t.Line)
		if t.Webhook != "" || t.Event != "" {
			t.validateWebhook(p, at)
			continue
		}
		if t.When != "" {
			p.add(nil, "%s: when: only for webhooks and events", at)
		}
		if t.Schedule == "" {
			p.add(nil, "%s: schedule, webhook or event: required", at)
			continue
		}
		s, err := cronParser.Parse(t.Schedule)
		if err != nil {
			p.add(nil, "%s: schedule %q: %v", at, t.Schedule, err)
			continue
		}
		loc := time.Local
		if t.Timezone != "" {
			if loc, err = time.LoadLocation(t.Timezone); err != nil {
				p.add(nil, "%s: timezone %q: unknown", at, t.Timezone)
				continue
			}
		}
		t.schedule, t.location = s, loc
		if d.inputSchema != nil {
			if _, err := checkInput(d, t.Input); err != nil {
				p.add(nil, "%s: input: %v", at, err)
			}
		}
	}
}
