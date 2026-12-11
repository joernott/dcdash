// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "time"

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
}

func defaultWorkflows() Workflows {
	return Workflows{Dir: "/etc/dcdash/workflows", FormsDir: "/etc/dcdash/forms", ReloadInterval: Duration(time.Minute), MaxInstances: 200,
		MaxInstancesPerUser: 10, MaxSteps: 1000, MaxLifetime: Duration(30 * 24 * time.Hour), Retention: Duration(90 * 24 * time.Hour)}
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
}
