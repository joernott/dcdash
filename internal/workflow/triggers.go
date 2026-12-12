// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"fmt"
	"time"

	"github.com/robfig/cron/v3"
)

// Kinds of triggers: how an instance was started without a user (Starter.Trigger).
const (
	TriggerSchedule = "schedule"
	TriggerAPI      = "api" // an API token (task 27.3)
)

// Trigger starts a workflow without a user (ADR 0011, W3, Sprint 27). The instance runs as
// the role run_as of the definition.
type Trigger struct {
	// Schedule is a cron expression with five fields (minute, hour, day of month, month,
	// day of week) in Timezone (default: the time zone of the server).
	Schedule string `yaml:"schedule"`
	Timezone string `yaml:"timezone"`
	// Overlap allows a run while an instance of an earlier run hasn't ended.
	Overlap bool `yaml:"overlap"`
	// Input are the start variables, checked against the input schema.
	Input map[string]any `yaml:"input"`

	Line     int `yaml:"-"`
	schedule cron.Schedule
	location *time.Location
}

// allHours are the bits of the hours 0 to 23 of a cron.SpecSchedule.
const allHours = 1<<24 - 1

// cronParser parses the five standard fields and the descriptors (@daily, @hourly, ...).
var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Kind returns the kind of the trigger.
func (t *Trigger) Kind() string { return TriggerSchedule }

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

// validateTriggers checks the triggers: they need run_as, a valid schedule and time zone,
// and input that the input schema accepts.
func (d *Definition) validateTriggers(p *problems) {
	if len(d.Triggers) > 0 && d.RunAs == "" {
		p.add(nil, "triggers: need run_as, the role the instances run as")
	}
	for i := range d.Triggers {
		t := &d.Triggers[i]
		at := fmt.Sprintf("triggers[%d] (line %d)", i, t.Line)
		if t.Schedule == "" {
			p.add(nil, "%s: schedule: required", at)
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
