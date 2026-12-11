// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "time"

// Workflows configures the workflow files (see docs/adr/0011-workflow-engine.md).
type Workflows struct {
	// Dir holds one YAML or JSON file per workflow. A missing directory means no
	// workflows.
	Dir string `yaml:"dir"`
	// ReloadInterval is how often the directory is read again (0 disables
	// reloading).
	ReloadInterval Duration `yaml:"reload_interval"`
}

func defaultWorkflows() Workflows {
	return Workflows{Dir: "/etc/dcdash/workflows", ReloadInterval: Duration(time.Minute)}
}

func (w Workflows) validate(add func(string, ...any)) {
	if w.Dir == "" {
		add("workflows.dir: required")
	}
	if w.ReloadInterval < 0 {
		add("workflows.reload_interval: must not be negative")
	}
}
