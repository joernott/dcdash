// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/joernott/dcdash/internal/rbac"
)

// Limits of a definition.
const (
	maxElements = 500
	maxRetries  = 10
	// maxWait is the longest timer: the default lifetime of an instance (ADR 0011).
	maxWait = 30 * 24 * time.Hour
)

var (
	idPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	// Actions are named <module>.<object>.<verb>, e.g. dns.record.create.
	actionPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][A-Za-z0-9]*){1,3}$`)
	// Forms are named like workflows: their file names.
	formPattern    = namePattern
	errorCodeRegex = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// allowedFields are the fields each element type may have, besides id and type.
var allowedFields = map[string][]string{
	TypeStartEvent:       {"name", "next", "form"},
	TypeEndEvent:         {"name", "terminate"},
	TypeServiceTask:      {"name", "next", "action", "input", "output", "retries", "timeout", "poll", "compensation"},
	TypeUserTask:         {"name", "next", "form"},
	TypeExclusiveGateway: {"name", "flows"},
	TypeParallelGateway:  {"name", "next"},
	TypeTimerEvent:       {"name", "next", "wait"},
	TypeBoundaryEvent:    {"name", "next", "attached_to", "event", "error_code", "after"},
	TypeThrowEvent:       {"name", "next", "compensate", "task"},
	TypeCallActivity:     {"name", "next", "workflow", "input", "output", "timeout"},
}

// setFields lists the fields of an element that are set, by their names in the file.
func (e *Element) setFields() []string {
	var out []string
	add := func(set bool, name string) {
		if set {
			out = append(out, name)
		}
	}
	add(len(e.Name) > 0, "name")
	add(len(e.Next) > 0, "next")
	add(len(e.Flows) > 0, "flows")
	add(e.Action != "", "action")
	add(e.Workflow != "", "workflow")
	add(e.Form != "", "form")
	add(e.Input != nil, "input")
	add(e.Output != nil, "output")
	add(e.Retries != 0, "retries")
	add(e.Timeout != 0, "timeout")
	add(e.Compensation != "", "compensation")
	add(e.Terminate, "terminate")
	add(e.Wait != 0, "wait")
	add(e.Poll != nil, "poll")
	add(e.AttachedTo != "", "attached_to")
	add(e.Event != "", "event")
	add(e.ErrorCode != "", "error_code")
	add(e.After != 0, "after")
	add(e.Compensate, "compensate")
	add(e.Task != "", "task")
	return out
}

// problems collects the errors of a definition.
type problems []error

func (p *problems) add(e *Element, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if e != nil {
		where := fmt.Sprintf("element %q", e.ID)
		if e.ID == "" {
			where = "element"
		}
		if e.Line > 0 {
			where += fmt.Sprintf(" (line %d)", e.Line)
		}
		msg = where + ": " + msg
	}
	*p = append(*p, errors.New(msg))
}

// validate checks a parsed definition and indexes its elements. It reports all problems.
func (d *Definition) validate() error {
	var p problems
	if err := d.Title.Validate(true); err != nil {
		p.add(nil, "title: %v", err)
	}
	if err := d.Description.Validate(false); err != nil {
		p.add(nil, "description: %v", err)
	}
	if d.Input != nil {
		s, err := compileSchema(d.Input)
		if err != nil {
			p.add(nil, "input: %v", err)
		}
		d.inputSchema = s
		d.secretInputs = secretProperties(d.Input)
	}
	d.validateUI(&p)
	d.validateRunAs(&p)
	d.validateTriggers(&p)
	switch {
	case len(d.Elements) == 0:
		p.add(nil, "elements: required")
	case len(d.Elements) > maxElements:
		p.add(nil, "elements: at most %d", maxElements)
	}

	d.byID = make(map[string]*Element, len(d.Elements))
	for i := range d.Elements {
		e := &d.Elements[i]
		switch {
		case !idPattern.MatchString(e.ID):
			p.add(e, "id: a letter, then letters, digits, '_' or '-' (at most 64)")
		case d.byID[e.ID] != nil:
			p.add(e, "id: used twice (line %d)", d.byID[e.ID].Line)
		default:
			d.byID[e.ID] = e
		}
		e.validate(&p)
	}
	if len(p) == 0 {
		d.validateGraph(&p)
	}
	if len(p) == 0 {
		d.compileExpressions(&p, nil)
	}
	return errors.Join(p...)
}

// compileExpressions checks the names of the output variables and compiles all
// expressions. Expressions may only use the reserved names, the variables set by an output
// mapping and the fields of the forms of user tasks. Without the forms (fields is nil), a
// definition that uses forms accepts any name; CheckForms compiles it again with them.
func (d *Definition) compileExpressions(p *problems, fields []string) compiler {
	c := compiler{known: slices.Clone(fields)}
	for i := range d.Elements {
		e := &d.Elements[i]
		if e.Form != "" && fields == nil {
			c.open = true
		}
		for name := range e.Output {
			if err := validVarName(name); err != nil {
				p.add(e, "output %s: %v", name, err)
			} else if !slices.Contains(c.known, name) {
				c.known = append(c.known, name)
			}
		}
	}
	if len(*p) > 0 {
		return c
	}
	for i := range d.Elements {
		e := &d.Elements[i]
		if e.Input != nil {
			ev, err := c.value(e.Input, false)
			if err != nil {
				p.add(e, "input: %v", err)
			}
			e.input = ev
		}
		for name, src := range e.Output {
			ev, err := c.template(src, true)
			if err != nil {
				p.add(e, "output %s: %v", name, err)
				continue
			}
			if e.output == nil {
				e.output = map[string]evaluator{}
			}
			e.output[name] = ev
		}
		if e.Poll != nil {
			cond, err := c.condition(e.Poll.Until, true)
			if err != nil {
				p.add(e, "poll.until: %v", err)
			}
			e.Poll.until = cond
		}
		for j := range e.Flows {
			f := &e.Flows[j]
			if f.When == "" {
				continue
			}
			cond, err := c.condition(f.When, false)
			if err != nil {
				p.add(e, "flows[%d].when: %v", j, err)
			}
			f.when = cond
		}
	}
	return c
}

// validate checks the fields of an element by its type.
func (e *Element) validate(p *problems) {
	allowed, ok := allowedFields[e.Type]
	if !ok {
		types := make([]string, 0, len(allowedFields))
		for t := range allowedFields {
			types = append(types, t)
		}
		slices.Sort(types)
		p.add(e, "type: %q is not one of %s", e.Type, strings.Join(types, ", "))
		return
	}
	for _, f := range e.setFields() {
		if !slices.Contains(allowed, f) {
			p.add(e, "%s: not allowed on a %s", f, e.Type)
		}
	}
	if err := e.Name.Validate(false); err != nil {
		p.add(e, "name: %v", err)
	}
	if e.Type != TypeParallelGateway && len(e.Next) > 1 {
		p.add(e, "next: only one element; use a parallelGateway to fork")
	}

	switch e.Type {
	case TypeStartEvent, TypeUserTask:
		if e.Form != "" && !formPattern.MatchString(e.Form) {
			p.add(e, "form: %q is not a form name", e.Form)
		}
		if e.Type == TypeUserTask && e.Form == "" {
			p.add(e, "form: required")
		}
	case TypeServiceTask:
		if !actionPattern.MatchString(e.Action) {
			p.add(e, "action: required, named <module>.<object>.<verb>, e.g. dns.record.create")
		}
		if e.Retries < 0 || e.Retries > maxRetries {
			p.add(e, "retries: 0 to %d", maxRetries)
		}
		if e.Timeout < 0 {
			p.add(e, "timeout: must not be negative")
		}
		if e.Compensation == e.ID && e.ID != "" {
			p.add(e, "compensation: a task can't compensate itself")
		}
		if e.Poll != nil {
			e.Poll.validate(e, p)
		}
	case TypeExclusiveGateway:
		e.validateFlows(p)
	case TypeParallelGateway:
		if len(e.Next) == 0 {
			p.add(e, "next: required")
		}
	case TypeTimerEvent:
		if e.Wait <= 0 || e.Wait.D() > maxWait {
			p.add(e, "wait: required, at most %s", maxWait)
		}
	case TypeBoundaryEvent:
		switch e.Event {
		case EventError:
			if e.After != 0 {
				p.add(e, "after: only for timer events")
			}
			if e.ErrorCode != "" && !errorCodeRegex.MatchString(e.ErrorCode) {
				p.add(e, "error_code: lower-case letters, digits and '_'")
			}
		case EventTimer:
			if e.After <= 0 || e.After.D() > maxWait {
				p.add(e, "after: required for timer events, at most %s", maxWait)
			}
			if e.ErrorCode != "" {
				p.add(e, "error_code: only for error events")
			}
		default:
			p.add(e, "event: %s or %s", EventError, EventTimer)
		}
		if e.AttachedTo == "" {
			p.add(e, "attached_to: required")
		}
	case TypeThrowEvent:
		if !e.Compensate {
			p.add(e, "compensate: required (the only kind of throw event)")
		}
	case TypeCallActivity:
		if !namePattern.MatchString(e.Workflow) {
			p.add(e, "workflow: required, the name of a workflow")
		}
		if e.Timeout < 0 {
			p.add(e, "timeout: must not be negative")
		}
	}
}

// minPollInterval keeps polls from hammering a backend.
const minPollInterval = time.Second

func (pl *Poll) validate(e *Element, p *problems) {
	if strings.TrimSpace(pl.Until) == "" {
		p.add(e, "poll.until: required")
	}
	if pl.Every.D() < minPollInterval {
		p.add(e, "poll.every: required, at least %s", minPollInterval)
	}
	if pl.Timeout <= 0 || pl.Timeout.D() > maxWait {
		p.add(e, "poll.timeout: required, at most %s", maxWait)
	} else if pl.Every > pl.Timeout {
		p.add(e, "poll.every: longer than poll.timeout")
	}
}

func (e *Element) validateFlows(p *problems) {
	if len(e.Flows) == 0 {
		p.add(e, "flows: required")
		return
	}
	defaults := 0
	for i, f := range e.Flows {
		if f.To == "" {
			p.add(e, "flows[%d].to: required", i)
		}
		switch {
		case f.Default:
			defaults++
			if f.When != "" {
				p.add(e, "flows[%d]: the default flow has no condition", i)
			}
		case strings.TrimSpace(f.When) == "":
			p.add(e, "flows[%d].when: required (or default: true)", i)
		}
	}
	if defaults > 1 {
		p.add(e, "flows: at most one default flow")
	}
}

// targets returns the elements that follow e in the sequence flow.
func (e *Element) targets() []string {
	if e.Type == TypeExclusiveGateway {
		out := make([]string, 0, len(e.Flows))
		for _, f := range e.Flows {
			out = append(out, f.To)
		}
		return out
	}
	return e.Next
}

// attachable are the element types that can carry boundary events.
var attachable = []string{TypeServiceTask, TypeUserTask, TypeCallActivity}

// validateGraph checks the references between the elements and the paths from the start
// event to the end events.
func (d *Definition) validateGraph(p *problems) {
	var (
		start    *Element
		ends     int
		incoming = map[string]int{}
		handlers = map[string]bool{} // compensation tasks
		boundary = map[string][]string{}
	)
	for i := range d.Elements {
		e := &d.Elements[i]
		switch e.Type {
		case TypeStartEvent:
			if start != nil {
				p.add(e, "only one startEvent (the other: %q)", start.ID)
			}
			start = e
		case TypeEndEvent:
			ends++
		}
		for _, t := range e.targets() {
			switch target, ok := d.byID[t]; {
			case !ok:
				p.add(e, "%q: no such element", t)
			case target.Type == TypeStartEvent || target.Type == TypeBoundaryEvent:
				p.add(e, "%q: a %s has no incoming flow", t, target.Type)
			default:
				incoming[t]++
			}
		}
		if e.Compensation != "" {
			switch h, ok := d.byID[e.Compensation]; {
			case !ok:
				p.add(e, "compensation: %q: no such element", e.Compensation)
			case h.Type != TypeServiceTask:
				p.add(e, "compensation: %q must be a serviceTask", e.Compensation)
			default:
				handlers[h.ID] = true
			}
		}
		if e.Type == TypeBoundaryEvent {
			switch t, ok := d.byID[e.AttachedTo]; {
			case !ok:
				p.add(e, "attached_to: %q: no such element", e.AttachedTo)
			case !slices.Contains(attachable, t.Type):
				p.add(e, "attached_to: %q is a %s, not a task", e.AttachedTo, t.Type)
			default:
				boundary[t.ID] = append(boundary[t.ID], e.ID)
			}
		}
	}
	if start == nil {
		p.add(nil, "elements: a startEvent is required")
	}
	if ends == 0 {
		p.add(nil, "elements: an endEvent is required")
	}
	for i := range d.Elements {
		e := &d.Elements[i]
		if e.Type == TypeThrowEvent && e.Task != "" {
			if t, ok := d.byID[e.Task]; !ok || t.Type != TypeServiceTask {
				p.add(e, "task: %q is not a serviceTask", e.Task)
			}
		}
		if handlers[e.ID] {
			if incoming[e.ID] > 0 || len(e.Next) > 0 || e.Compensation != "" || len(boundary[e.ID]) > 0 {
				p.add(e, "a compensation task has no incoming or outgoing flow, compensation or boundary events")
			}
			continue
		}
		if e.Type != TypeStartEvent && e.Type != TypeBoundaryEvent && e.Type != TypeEndEvent && len(e.targets()) == 0 {
			p.add(e, "next: required")
		}
	}
	if len(*p) > 0 || start == nil {
		return
	}
	d.incoming, d.boundaries = incoming, boundary

	// Every element is reachable from the start event (boundary events through their task)
	// and has a path to an end event. Compensation tasks are run by compensation instead.
	next := func(id string) []string {
		return append(slices.Clone(d.byID[id].targets()), boundary[id]...)
	}
	reached := walk([]string{start.ID}, next)
	prev := map[string][]string{}
	var endIDs []string
	for i := range d.Elements {
		e := &d.Elements[i]
		for _, t := range next(e.ID) {
			prev[t] = append(prev[t], e.ID)
		}
		if e.Type == TypeEndEvent {
			endIDs = append(endIDs, e.ID)
		}
	}
	toEnd := walk(endIDs, func(id string) []string { return prev[id] })
	for i := range d.Elements {
		e := &d.Elements[i]
		switch {
		case handlers[e.ID]:
		case !reached[e.ID]:
			p.add(e, "not reachable from the start event")
		case !toEnd[e.ID]:
			p.add(e, "no path to an end event")
		}
	}
}

// walk returns the elements reachable from the given ones.
func walk(from []string, next func(string) []string) map[string]bool {
	seen := map[string]bool{}
	queue := slices.Clone(from)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		queue = append(queue, next(id)...)
	}
	return seen
}

// validateRunAs checks the role of instances started by a trigger: not root, and no user
// tasks, because they wait for the user who started the instance (task 27.1).
func (d *Definition) validateRunAs(p *problems) {
	if d.RunAs == "" {
		return
	}
	if d.RunAs == rbac.RootRole {
		p.add(nil, "run_as: %s can't be used; give the workflow a role with the permissions it needs", rbac.RootRole)
	}
	for i := range d.Elements {
		if e := &d.Elements[i]; e.Type == TypeUserTask {
			p.add(e, "a workflow with run_as runs without a user and can't have user tasks")
		}
	}
}
