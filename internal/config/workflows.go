// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Workflows configures the workflow files and the engine that runs them (see
// docs/adr/0011-workflow-engine.md).
type Workflows struct {
	// Dir holds one YAML or JSON file per workflow. A missing directory means no
	// workflows.
	Dir string `yaml:"dir"`
	// FormsDir holds one YAML or JSON file per form of a start event or user task
	// (docs/adr/0012-workflow-forms.md). A missing directory means no forms.
	FormsDir string `yaml:"forms_dir"`
	// ReloadInterval is how often the directory is read again (0 disables
	// reloading).
	ReloadInterval Duration `yaml:"reload_interval"`
	// MaxInstances limits the instances that haven't ended, in total and per user who
	// started them.
	MaxInstances        int `yaml:"max_instances"`
	MaxInstancesPerUser int `yaml:"max_instances_per_user"`
	// MaxSteps limits the elements an instance may enter (loops); more is an incident.
	MaxSteps int `yaml:"max_steps"`
	// MaxLifetime is how long an instance may run; then it gets an incident.
	MaxLifetime Duration `yaml:"max_lifetime"`
	// Retention is how long ended instances and their history are kept.
	Retention Duration `yaml:"retention"`
	// Webhooks receive signed requests that start workflows (task 27.4).
	Webhooks []Webhook `yaml:"webhooks"`
	// MaxEventDepth limits chains of workflows started by events of other workflows
	// (task 27.5): an instance started by an event of an instance at this depth isn't
	// started.
	MaxEventDepth int `yaml:"max_event_depth"`
}

// Webhook is an endpoint POST /api/v1/webhooks/<name>. A request must be signed with
// an HMAC of its body; the workflows whose triggers name the webhook start.
type Webhook struct {
	Name   string `yaml:"name"`
	Secret Secret `yaml:"secret"`
	// Header carries the signature (default X-Hook-Signature, as NetBox sends it).
	Header string `yaml:"header"`
	// Algorithm is the hash of the HMAC: sha512 (default, NetBox) or sha256.
	Algorithm string `yaml:"algorithm"`
	// Prefix precedes the hex signature in the header, e.g. "sha256=" (GitHub).
	Prefix string `yaml:"prefix"`
}

// Webhook defaults.
const (
	DefaultWebhookHeader    = "X-Hook-Signature"
	DefaultWebhookAlgorithm = "sha512"
	minWebhookSecret        = 16
)

// SignatureHeader returns the header of the signature.
func (w Webhook) SignatureHeader() string {
	if w.Header == "" {
		return DefaultWebhookHeader
	}
	return w.Header
}

// Hash returns the hash algorithm of the HMAC.
func (w Webhook) Hash() string {
	if w.Algorithm == "" {
		return DefaultWebhookAlgorithm
	}
	return w.Algorithm
}

// WebhookNames returns the names of the webhooks.
func (w Workflows) WebhookNames() []string {
	out := make([]string, 0, len(w.Webhooks))
	for _, h := range w.Webhooks {
		out = append(out, h.Name)
	}
	return out
}

var webhookName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func defaultWorkflows() Workflows {
	return Workflows{Dir: "/etc/dcdash/workflows", FormsDir: "/etc/dcdash/forms", ReloadInterval: Duration(time.Minute), MaxInstances: 200,
		MaxInstancesPerUser: 10, MaxSteps: 1000, MaxLifetime: Duration(30 * 24 * time.Hour), Retention: Duration(90 * 24 * time.Hour),
		MaxEventDepth: 3}
}

func (w Workflows) validate(add func(string, ...any)) {
	if w.Dir == "" {
		add("workflows.dir: required")
	}
	if w.FormsDir == "" {
		add("workflows.forms_dir: required")
	}
	if w.ReloadInterval < 0 {
		add("workflows.reload_interval: must not be negative")
	}
	if w.MaxInstances < 1 || w.MaxInstancesPerUser < 1 || w.MaxInstancesPerUser > w.MaxInstances {
		add("workflows.max_instances and max_instances_per_user: at least 1, per user at most the total")
	}
	if w.MaxSteps < 10 {
		add("workflows.max_steps: at least 10")
	}
	if w.MaxLifetime < Duration(time.Hour) {
		add("workflows.max_lifetime: at least 1h")
	}
	if w.Retention < Duration(24*time.Hour) {
		add("workflows.retention: at least 24h")
	}
	if w.MaxEventDepth < 1 || w.MaxEventDepth > 10 {
		add("workflows.max_event_depth: 1 to 10")
	}
	seen := map[string]bool{}
	for i, h := range w.Webhooks {
		pre := fmt.Sprintf("workflows.webhooks[%d]", i)
		switch {
		case !webhookName.MatchString(h.Name):
			add("%s.name: lower case letters, digits, '-' and '_' (at most 64)", pre)
		case seen[h.Name]:
			add("%s.name: %q is used twice", pre, h.Name)
		}
		seen[h.Name] = true
		if len(h.Secret.Value()) < minWebhookSecret {
			add("%s.secret: required, at least %d characters", pre, minWebhookSecret)
		}
		if a := h.Hash(); a != "sha256" && a != "sha512" {
			add("%s.algorithm: sha256 or sha512", pre)
		}
		if strings.ContainsAny(h.SignatureHeader(), " :\r\n") {
			add("%s.header: not a header name", pre)
		}
	}
}
