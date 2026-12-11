// SPDX-License-Identifier: GPL-3.0-or-later

// Package workflow runs workflows: processes of a BPMN 2.0 subset, defined in YAML or JSON
// files, whose tasks call the actions of the dcdash modules and ask the user with forms (see
// docs/adr/0011-workflow-engine.md and docs/workflows.md).
package workflow

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	"github.com/joernott/dcdash/internal/config"
)

// Element types: the BPMN element names (ADR 0011, "Elements").
const (
	TypeStartEvent       = "startEvent"
	TypeEndEvent         = "endEvent"
	TypeServiceTask      = "serviceTask"
	TypeUserTask         = "userTask"
	TypeExclusiveGateway = "exclusiveGateway"
	TypeParallelGateway  = "parallelGateway"
	TypeTimerEvent       = "intermediateTimerEvent"
	TypeBoundaryEvent    = "boundaryEvent"
	TypeThrowEvent       = "intermediateThrowEvent"
	TypeCallActivity     = "callActivity"
)

// Events of boundary events.
const (
	EventError = "error"
	EventTimer = "timer"
)

// Definition is a workflow file. A loaded definition is shared and must not be changed.
type Definition struct {
	// Name is the file name without its extension.
	Name string `yaml:"-"`
	// Hash is the SHA-256 of the file content (hex): the version of the definition.
	Hash string `yaml:"-"`
	// File is the path the definition was read from, ModTime its modification time.
	File    string    `yaml:"-"`
	ModTime time.Time `yaml:"-"`

	Title       Text `yaml:"title"`
	Description Text `yaml:"description"`
	// Input is the JSON Schema of the start variables (type object).
	Input    map[string]any `yaml:"input"`
	Elements []Element      `yaml:"elements"`

	inputSchema *jsonschema.Schema
	// secretInputs are the start variables the input schema marks as secret.
	secretInputs []string
	byID         map[string]*Element
	// content is the file content, stored with the instances that use this version.
	content []byte
	// incoming counts the flows into each element (a parallel gateway with more than one
	// joins); boundaries are the boundary events of each task, in file order.
	incoming   map[string]int
	boundaries map[string][]string
}

// Content returns the file content of the definition.
func (d *Definition) Content() []byte { return d.content }

// Element returns an element by its ID.
func (d *Definition) Element(id string) (*Element, bool) {
	e, ok := d.byID[id]
	return e, ok
}

// InputSchema returns the compiled schema of the start variables; nil if the definition
// has none.
func (d *Definition) InputSchema() *jsonschema.Schema { return d.inputSchema }

// SecretInputs returns the start variables that the input schema marks as secret
// (writeOnly, or format password), sorted.
func (d *Definition) SecretInputs() []string { return d.secretInputs }

// secretProperties returns the properties of a JSON Schema marked as secret, sorted.
func secretProperties(schema map[string]any) []string {
	props, _ := schema["properties"].(map[string]any)
	var out []string
	for name, p := range props {
		s, _ := p.(map[string]any)
		if wo, _ := s["writeOnly"].(bool); wo || s["format"] == "password" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// Element is an element of a workflow. Which fields an element may have depends on its type
// (see allowedFields); the sequence flows are written on their source element.
type Element struct {
	ID   string `yaml:"id"`
	Type string `yaml:"type"`
	Name Text   `yaml:"name"`

	// Next are the elements that follow; several only on a parallel gateway (fork).
	Next Targets `yaml:"next"`
	// Flows are the outgoing flows of an exclusive gateway.
	Flows []Flow `yaml:"flows"`

	// Action is the action of a service task, Workflow the workflow of a call activity,
	// Form the form of a user task or a start event.
	Action   string `yaml:"action"`
	Workflow string `yaml:"workflow"`
	Form     string `yaml:"form"`
	// Input maps the input of an action or a called workflow; values may contain
	// expressions. Output maps instance variables to expressions over the result.
	Input   map[string]any    `yaml:"input"`
	Output  map[string]string `yaml:"output"`
	Retries int               `yaml:"retries"`
	Timeout config.Duration   `yaml:"timeout"`
	// Poll repeats the action of a service task until a condition on its result holds.
	Poll *Poll `yaml:"poll"`
	// Compensation is the ID of the service task that undoes this task.
	Compensation string `yaml:"compensation"`

	// Terminate ends all tokens of the instance (end event).
	Terminate bool `yaml:"terminate"`

	// Wait is the duration of a timer event.
	Wait config.Duration `yaml:"wait"`

	// Boundary event: attached to a task; an error (optionally with a code) or a timer
	// that fires After a duration.
	AttachedTo string          `yaml:"attached_to"`
	Event      string          `yaml:"event"`
	ErrorCode  string          `yaml:"error_code"`
	After      config.Duration `yaml:"after"`

	// Throw event: compensate all completed tasks, or only Task.
	Compensate bool   `yaml:"compensate"`
	Task       string `yaml:"task"`

	// Line is the line of the element in its file, for error messages.
	Line int `yaml:"-"`

	// The compiled expressions (expr.go).
	input  evaluator
	output map[string]evaluator
}

// EvalInput evaluates the input mapping of a service task or call activity.
func (e *Element) EvalInput(env Env) (map[string]any, error) {
	if e.input == nil {
		return map[string]any{}, nil
	}
	v, err := e.input(env)
	if err != nil {
		return nil, fmt.Errorf("%s: input: %w", e.ID, err)
	}
	return v.(map[string]any), nil
}

// EvalOutput evaluates the output mapping with the result of an action or a called
// workflow; it returns the instance variables to set.
func (e *Element) EvalOutput(env Env, result any) (map[string]any, error) {
	out := make(map[string]any, len(e.output))
	if len(e.output) == 0 {
		return out, nil
	}
	env = withResult(env, result)
	for name, ev := range e.output {
		v, err := ev(env)
		if err != nil {
			return nil, fmt.Errorf("%s: output %s: %w", e.ID, name, err)
		}
		out[name] = v
	}
	return out, nil
}

// Poll repeats the action of a service task every Every until Until, a condition on its
// result, holds; after Timeout the task fails with the error code "timeout". Only actions
// that are safe to repeat can be polled (ADR 0011, amended by task 24.5).
type Poll struct {
	Until   string          `yaml:"until"`
	Every   config.Duration `yaml:"every"`
	Timeout config.Duration `yaml:"timeout"`

	until *condition
}

// ErrorTimeout is the error code of a poll that timed out.
const ErrorTimeout = "timeout"

// EvalPoll evaluates the condition of a poll with the result of the action. A task
// without poll is done after one run.
func (e *Element) EvalPoll(env Env, result any) (bool, error) {
	if e.Poll == nil || e.Poll.until == nil {
		return true, nil
	}
	ok, err := e.Poll.until.Eval(withResult(env, result))
	if err != nil {
		return false, fmt.Errorf("%s: poll.until: %w", e.ID, err)
	}
	return ok, nil
}

// withResult returns a copy of env with the result of an action.
func withResult(env Env, result any) Env {
	out := make(Env, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	out[VarResult] = result
	return out
}

// Flow is an outgoing flow of an exclusive gateway: taken if When is true; the Default
// flow is taken if no other one is.
type Flow struct {
	To      string `yaml:"to"`
	When    string `yaml:"when"`
	Default bool   `yaml:"default"`

	when *condition
}

// Taken evaluates the condition of the flow; the default flow is never taken by its
// condition.
func (f *Flow) Taken(env Env) (bool, error) {
	if f.when == nil {
		return false, nil
	}
	return f.when.Eval(env)
}

// Text is a text in several languages: {en: ..., de: ...}. A plain string is English.
type Text map[string]string

// Languages of texts; English is required, the others fall back to it.
var languages = []string{"en", "de"}

// UnmarshalYAML accepts a string or a mapping of languages.
func (t *Text) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*t = Text{"en": n.Value}
		return nil
	}
	m := map[string]string{}
	if err := n.Decode(&m); err != nil {
		return err
	}
	*t = m
	return nil
}

// In returns the text in a language, or the English one.
func (t Text) In(lang string) string {
	if s, ok := t[lang]; ok && s != "" {
		return s
	}
	return t["en"]
}

// maxTextLength limits titles, names and descriptions.
const maxTextLength = 500

func (t Text) validate(required bool) error {
	if len(t) == 0 {
		if required {
			return errors.New("required")
		}
		return nil
	}
	for lang, s := range t {
		if !slices.Contains(languages, lang) {
			return fmt.Errorf("unknown language %q (en, de)", lang)
		}
		if len(s) > maxTextLength {
			return fmt.Errorf("%s: at most %d characters", lang, maxTextLength)
		}
	}
	if t["en"] == "" {
		return errors.New("the English text (en) is required")
	}
	return nil
}

// Targets are element IDs: one as a string, or a list.
type Targets []string

// UnmarshalYAML accepts a string or a list of strings.
func (t *Targets) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*t = Targets{n.Value}
		return nil
	}
	var s []string
	if err := n.Decode(&s); err != nil {
		return err
	}
	*t = s
	return nil
}
