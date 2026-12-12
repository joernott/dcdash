// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
)

const wfScheduled = `
title: Scheduled
run_as: ops
input:
  type: object
  properties:
    value: {type: integer}
triggers:
  - schedule: "0 6 * * 1-5"
    timezone: Europe/Berlin
    input: {value: 7}
elements:
  - {id: start, type: startEvent, next: work}
  - {id: work, type: serviceTask, action: test.item.wait, input: {value: "${input.value}"}, next: end}
  - {id: end, type: endEvent}
`

func TestTriggerValidation(t *testing.T) {
	d, err := Parse("scheduled", []byte(wfScheduled))
	if err != nil {
		t.Fatal(err)
	}
	tr := &d.Triggers[0]
	if tr.Line != 9 || tr.Kind() != TriggerSchedule {
		t.Errorf("trigger %+v", tr)
	}
	// Friday 2026-12-11 07:00 in Berlin (06:00 UTC): the next run is Monday 06:00 in Berlin.
	if n := tr.Next(time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)); !n.Equal(time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC)) {
		t.Errorf("next %v", n)
	}
	// In summer, Berlin is UTC+2.
	if n := tr.Next(time.Date(2027, 7, 1, 12, 0, 0, 0, time.UTC)); !n.Equal(time.Date(2027, 7, 2, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("next in summer %v", n)
	}

	for _, c := range []struct{ name, from, to, want string }{
		{"without run_as", "run_as: ops\n", "", "triggers: need run_as"},
		{"bad schedule", `"0 6 * * 1-5"`, `"61 * * * *"`, `schedule "61 * * * *"`},
		{"six fields", `"0 6 * * 1-5"`, `"0 0 6 * * 1-5"`, "schedule"},
		{"bad time zone", "Europe/Berlin", "Mars/Olympus", `timezone "Mars/Olympus": unknown`},
		{"bad input", "{value: 7}", "{value: seven}", "triggers[0] (line 9): input:"},
		{"no schedule", `schedule: "0 6 * * 1-5"`, "overlap: true", "schedule, webhook or event: required"},
		{"unknown field", "timezone:", "zone:", "field zone not found in a trigger"},
	} {
		_, err := Parse("scheduled", []byte(strings.Replace(wfScheduled, c.from, c.to, 1)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := Parse("daily", []byte(strings.Replace(wfScheduled, `"0 6 * * 1-5"`, "\"@daily\"", 1))); err != nil {
		t.Errorf("descriptor: %v", err)
	}
}

// defList serves the definitions of a test environment to the scheduler.
type defList struct{ env *testEnv }

func (l defList) Definitions() []*Definition {
	var out []*Definition
	for _, d := range l.env.defs {
		out = append(out, d)
	}
	return out
}

func TestScheduler(t *testing.T) {
	env := newTestEnv(t, "scheduled", wfScheduled)
	ctx := context.Background()
	s := NewScheduler(defList{env}, env.e, zerolog.Nop())
	s.now = env.clock.Now // Friday 2026-12-11 10:00 UTC

	// The first tick plans the next run; nothing is due yet.
	s.Tick(ctx)
	next := s.Next("scheduled")
	if !next[0].Equal(time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC)) {
		t.Fatalf("next %v", next)
	}
	list := func() []Instance {
		l, err := env.e.List(ctx, Filter{Workflow: "scheduled"})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if len(list()) != 0 {
		t.Fatal("started too early")
	}

	// Monday 06:00 in Berlin: the run starts as the role, with the input of the trigger.
	env.clock.Add(67 * time.Hour)
	s.Tick(ctx)
	env.settle()
	l := list()
	if len(l) != 1 {
		t.Fatalf("instances %+v", l)
	}
	want := Starter{Username: "workflow:scheduled", Source: audit.SourceSystem, Role: "ops", Trigger: TriggerSchedule}
	if l[0].Starter != want {
		t.Errorf("starter %+v", l[0].Starter)
	}
	if got := env.get(t, l[0].ID).Instance.Input["value"]; fmt.Sprint(got) != "7" {
		t.Errorf("input %v", got)
	}
	if a := env.audited(t, AuditStart); len(a) != 1 || a[0].Actor != "workflow:scheduled" || a[0].Details["trigger"] != TriggerSchedule ||
		a[0].Details["schedule"] != "0 6 * * 1-5" {
		t.Errorf("audit %+v", a)
	}
	if n := s.Next("scheduled")[0]; !n.Equal(time.Date(2026, 12, 15, 5, 0, 0, 0, time.UTC)) {
		t.Errorf("next after the run %v", n)
	}

	// The instance still waits on Tuesday: the run is skipped.
	env.clock.Add(24 * time.Hour)
	s.Tick(ctx)
	if len(list()) != 1 {
		t.Error("overlapping run")
	}
	if a := env.audited(t, AuditStart); len(a) != 1 {
		t.Errorf("a skipped run is audited: %+v", a)
	}

	// A changed file plans again: no run of the old plan.
	d, _ := env.defs.Get("scheduled")
	changed, err := Parse("scheduled", []byte(strings.Replace(wfScheduled, "overlap", "overlap", 1)+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	changed.Triggers[0].Overlap = true
	env.defs["scheduled"] = changed
	env.clock.Add(24 * time.Hour)
	s.Tick(ctx)
	if len(list()) != 1 || d.Hash == changed.Hash {
		t.Error("a changed file ran at once")
	}
	// With overlap, the next run starts although the first one waits.
	env.clock.Add(24 * time.Hour)
	s.Tick(ctx)
	env.settle()
	if len(list()) != 2 {
		t.Errorf("overlap: %d instances", len(list()))
	}

	// A removed workflow is forgotten.
	delete(env.defs, "scheduled")
	s.Tick(ctx)
	if len(s.Next("scheduled")) != 0 {
		t.Error("removed workflow still planned")
	}
}

func TestStartTriggerFailure(t *testing.T) {
	env := newTestEnv(t, "scheduled", wfScheduled, "seq", wfSequence)
	ctx := context.Background()
	if _, err := env.e.StartTrigger(ctx, "seq", TriggerSchedule, nil, false, nil); err == nil {
		t.Error("trigger start of a workflow without run_as")
	}
	if a := env.audited(t, AuditStart); len(a) != 1 || a[0].Result != audit.ResultFailure || a[0].Actor != "workflow:seq" ||
		a[0].Target != "seq" {
		t.Errorf("audit of the failure %+v", a)
	}
	if _, err := env.e.StartTrigger(ctx, "nope", TriggerSchedule, nil, false, nil); !errors.Is(err, ErrUnknownWorkflow) {
		t.Errorf("unknown: %v", err)
	}
}

// TestAPITriggers shows the schedules of a workflow with the next and the last run.
func TestAPITriggers(t *testing.T) {
	env := newTestEnv(t, "scheduled", wfScheduled)
	ctx := context.Background()
	s := NewScheduler(defList{env}, env.e, zerolog.Nop())
	s.now = env.clock.Now
	s.Tick(ctx)
	env.clock.Add(67 * time.Hour)
	s.Tick(ctx)
	env.settle()

	a := serveAPIOf(t, env, NewAPI(env.defs, env.e, nil).WithScheduler(s))
	var l []DefinitionInfo
	if st, _ := a.do(t, "carol", "GET", "/api/v1/workflows", nil, &l); st != http.StatusOK || len(l) != 1 {
		t.Fatalf("%d %+v", st, l)
	}
	tr := l[0].Triggers
	if l[0].RunAs != "ops" || len(tr) != 1 || tr[0].Kind != TriggerSchedule || tr[0].Schedule != "0 6 * * 1-5" ||
		tr[0].Timezone != "Europe/Berlin" || tr[0].Next == nil || !tr[0].Next.Equal(time.Date(2026, 12, 15, 5, 0, 0, 0, time.UTC)) ||
		tr[0].Last == nil || !tr[0].Last.Equal(env.clock.Now()) {
		t.Errorf("triggers %+v", tr)
	}
}

// TestScheduleDST checks the runs at the changes of summer time in Berlin.
func TestScheduleDST(t *testing.T) {
	d, err := Parse("dst", []byte(strings.Replace(wfScheduled, `"0 6 * * 1-5"`, `"30 2 * * *"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	tr := &d.Triggers[0]
	// 2027-03-28: 02:00 becomes 03:00, so 02:30 doesn't exist that day.
	if n := tr.Next(time.Date(2027, 3, 27, 12, 0, 0, 0, time.UTC)); !n.Equal(time.Date(2027, 3, 29, 0, 30, 0, 0, time.UTC)) {
		t.Errorf("spring: %v", n)
	}
	// 2026-10-25: 03:00 becomes 02:00, so 02:30 happens twice; it runs once.
	first := tr.Next(time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC))
	if second := tr.Next(first); !first.Equal(time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)) ||
		!second.Equal(time.Date(2026, 10, 26, 1, 30, 0, 0, time.UTC)) {
		t.Errorf("autumn: %v then %v", first, second)
	}
	// Every 15 minutes still runs in both hours.
	d, _ = Parse("dst", []byte(strings.Replace(wfScheduled, `"0 6 * * 1-5"`, `"*/15 * * * *"`, 1)))
	q := &d.Triggers[0]
	at := time.Date(2026, 10, 25, 0, 50, 0, 0, time.UTC) // 02:50 summer time
	var runs []string
	for range 6 {
		at = q.Next(at)
		runs = append(runs, at.Format("15:04"))
	}
	if got := strings.Join(runs, " "); got != "01:00 01:15 01:30 01:45 02:00 02:15" {
		t.Errorf("every 15 minutes: %s", got)
	}
}
