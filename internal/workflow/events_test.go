// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
)

// wfOnRecord starts when a DNS record is created in a zone of example.net.
const wfOnRecord = `
title: On record
run_as: ops
input:
  type: object
  required: [name]
  properties:
    name: {type: string}
    by: {type: string}
triggers:
  - event: dns.record.*
    when: 'event.action == "dns.record.create" and event.target endsWith "/example.net"'
    input: {name: "${event.details.name}", by: "${event.actor}"}
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
`

// wfLooper starts whenever any workflow starts: a chain that only the depth limit ends.
const wfLooper = `
title: Looper
run_as: ops
triggers:
  - event: workflow.start
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
`

const wfSeed = `
title: Seed
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
`

func TestEventTriggerValidation(t *testing.T) {
	d, err := Parse("on-record", []byte(wfOnRecord))
	if err != nil {
		t.Fatal(err)
	}
	tr := &d.Triggers[0]
	if tr.Kind() != TriggerEvent || !tr.Matches("dns.record.delete") || tr.Matches("dns.zone.create") {
		t.Errorf("trigger %+v", tr)
	}
	exact := Trigger{Event: "dns.record.create"}
	if !exact.Matches("dns.record.create") || exact.Matches("dns.record.created") {
		t.Error("exact match")
	}
	for _, c := range []struct{ name, from, to, want string }{
		{"bad pattern", "dns.record.*", "dns.*.create", "event \"dns.*.create\""},
		{"upper case", "dns.record.*", "DNS.record", "event \"DNS.record\""},
		{"and webhook", "event: dns.record.*", "event: dns.record.*\n    webhook: netbox", "either webhook or event"},
		{"overlap", "event: dns.record.*", "event: dns.record.*\n    overlap: true", "event triggers have no schedule"},
		{"payload", "event.details.name", "payload.name", "input:"},
	} {
		_, err := Parse("on-record", []byte(strings.Replace(wfOnRecord, c.from, c.to, 1)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// drain delivers the queued events until none are left.
func drain(ctx context.Context, ev *Events) {
	for {
		select {
		case e := <-ev.queue:
			ev.Deliver(ctx, e)
		default:
			return
		}
	}
}

func TestEvents(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, "on-record", wfOnRecord, "seed", wfSeed)
	ev := NewEvents(env.defs, env.e, 0, zerolog.Nop())
	env.audit.OnEntry(ev.Publish)

	record := func(action, target, result string) {
		env.audit.RecordFor(ctx, audit.Entry{Actor: "alice", ActorSource: "ldap"}, action, target, result,
			map[string]any{"name": "www", "type": "A"})
	}
	record("dns.record.create", "cf/example.net", audit.ResultFailure) // not successful
	record("dns.zone.create", "cf/example.net", audit.ResultSuccess)   // nobody subscribes
	if n := len(ev.queue); n != 0 {
		t.Fatalf("%d queued", n)
	}
	record("dns.record.delete", "cf/example.net", audit.ResultSuccess) // the condition doesn't hold
	record("dns.record.create", "cf/example.org", audit.ResultSuccess) // neither
	record("dns.record.create", "cf/example.net", audit.ResultSuccess)
	drain(ctx, ev)
	l, err := env.e.List(ctx, Filter{Workflow: "on-record"})
	if err != nil || len(l) != 1 {
		t.Fatalf("instances: %v %v", l, err)
	}
	inst := l[0]
	if inst.Starter.Trigger != TriggerEvent || inst.Starter.Depth != 1 || inst.Starter.Username != "workflow:on-record" {
		t.Errorf("starter: %+v", inst.Starter)
	}
	snap, _ := env.e.Get(ctx, inst.ID)
	if snap.Instance.Input["name"] != "www" || snap.Instance.Input["by"] != "alice" {
		t.Errorf("input: %+v", snap.Instance.Input)
	}
	e, _ := env.audit.Query(ctx, audit.Filter{Action: AuditStart, Actor: "workflow:on-record"})
	if len(e) != 1 || e[0].Details["event"] != "dns.record.create" || e[0].Details["depth"] != float64(1) {
		t.Errorf("start audit: %+v", e)
	}
}

func TestEventDepth(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, "looper", wfLooper, "seed", wfSeed)
	ev := NewEvents(env.defs, env.e, 3, zerolog.Nop())
	env.audit.OnEntry(ev.Publish)

	seed, err := env.e.Start(ctx, StartRequest{Workflow: "seed", Starter: testStarter})
	if err != nil {
		t.Fatal(err)
	}
	drain(ctx, ev)
	l, _ := env.e.List(ctx, Filter{Workflow: "looper"})
	depths := map[int]int{}
	for _, inst := range l {
		depths[inst.Starter.Depth]++
	}
	// seed (depth 0) -> looper 1 -> looper 2 -> looper 3; the fourth isn't started.
	if len(l) != 3 || depths[1] != 1 || depths[2] != 1 || depths[3] != 1 {
		t.Errorf("loopers: %d %v", len(l), depths)
	}
	refused, _ := env.audit.Query(ctx, audit.Filter{Action: AuditStart, Result: audit.ResultFailure})
	if len(refused) != 1 || !strings.Contains(refused[0].Details["error"].(string), "max_event_depth") {
		t.Errorf("refused: %+v", refused)
	}
	starts, _ := env.audit.Query(ctx, audit.Filter{Action: AuditStart, Actor: "workflow:looper", Result: audit.ResultSuccess})
	causes := map[string]bool{}
	for _, s := range starts {
		causes[s.Details["causedBy"].(string)] = true
	}
	if !causes[seed.ID] {
		t.Errorf("causedBy: %v", causes)
	}
}

func TestEventsRun(t *testing.T) {
	env := newTestEnv(t, "on-record", wfOnRecord)
	ev := NewEvents(env.defs, env.e, 0, zerolog.Nop())
	env.audit.OnEntry(ev.Publish)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- ev.Run(ctx) }()
	env.audit.RecordFor(ctx, audit.Entry{Actor: "bob", ActorSource: "ldap"}, "dns.record.create", "cf/example.net",
		audit.ResultSuccess, map[string]any{"name": "api"})
	deadline := time.Now().Add(5 * time.Second)
	for {
		if l, _ := env.e.List(context.Background(), Filter{Workflow: "on-record"}); len(l) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no instance")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
