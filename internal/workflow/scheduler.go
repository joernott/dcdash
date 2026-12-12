// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// scheduleTick is how often the scheduler looks for due schedules; a run starts at most
// this late.
const scheduleTick = 15 * time.Second

// DefinitionList returns the loaded definitions (Service).
type DefinitionList interface {
	Definitions() []*Definition
}

// Scheduler starts the workflows whose schedules are due (task 27.2). The next run is
// computed from the time dcdash started or the file changed: runs missed while dcdash
// didn't run are not repeated.
type Scheduler struct {
	defs   DefinitionList
	engine *Engine
	now    func() time.Time
	log    zerolog.Logger

	mu   sync.Mutex
	next map[string]scheduled
}

type scheduled struct {
	hash string
	at   time.Time
}

// NewScheduler returns the scheduler of the workflows' schedules.
func NewScheduler(defs DefinitionList, engine *Engine, log zerolog.Logger) *Scheduler {
	return &Scheduler{defs: defs, engine: engine, now: time.Now, log: log.With().Str("component", "workflows").Logger(),
		next: map[string]scheduled{}}
}

// Run looks for due schedules until ctx ends.
func (s *Scheduler) Run(ctx context.Context) error {
	t := time.NewTicker(scheduleTick)
	defer t.Stop()
	s.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			s.Tick(ctx)
		}
	}
}

func scheduleKey(name string, i int) string { return name + "#" + strconv.Itoa(i) }

// Tick starts the workflows whose schedules are due, and plans the next runs of new and
// changed files.
func (s *Scheduler) Tick(ctx context.Context) {
	now := s.now()
	type due struct {
		name  string
		i     int
		trig  *Trigger
		hash  string
		after time.Time
	}
	var fire []due
	s.mu.Lock()
	seen := map[string]bool{}
	for _, d := range s.defs.Definitions() {
		for i := range d.Triggers {
			t := &d.Triggers[i]
			if t.Kind() != TriggerSchedule {
				continue
			}
			key := scheduleKey(d.Name, i)
			seen[key] = true
			sc, ok := s.next[key]
			switch {
			case !ok || sc.hash != d.Hash:
				s.next[key] = scheduled{hash: d.Hash, at: t.Next(now)}
			case !now.Before(sc.at):
				fire = append(fire, due{name: d.Name, i: i, trig: t, hash: d.Hash, after: sc.at})
				s.next[key] = scheduled{hash: d.Hash, at: t.Next(now)}
			}
		}
	}
	for key := range s.next {
		if !seen[key] {
			delete(s.next, key)
		}
	}
	s.mu.Unlock()

	for _, f := range fire {
		log := s.log.With().Str("workflow", f.name).Str("schedule", f.trig.Schedule).Logger()
		inst, err := s.engine.StartTrigger(ctx, f.name, TriggerSchedule, f.trig.Input, f.trig.Overlap,
			map[string]any{"schedule": f.trig.Schedule, "due": f.after.UTC().Format(time.RFC3339)})
		switch {
		case errors.Is(err, ErrOverlap):
			log.Info().Msg("scheduled run skipped: the last one hasn't ended")
		case err != nil:
			log.Warn().Err(err).Msg("scheduled run failed to start")
		default:
			log.Info().Str("instance", inst.ID).Msg("scheduled run started")
		}
	}
}

// Next returns the next run of every schedule of the workflow, by the index of its trigger;
// zero if it isn't planned yet.
func (s *Scheduler) Next(name string) map[int]time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int]time.Time{}
	for key, sc := range s.next {
		if n, i, ok := splitKey(key); ok && n == name {
			out[i] = sc.at
		}
	}
	return out
}

func splitKey(key string) (string, int, bool) {
	for j := len(key) - 1; j >= 0; j-- {
		if key[j] == '#' {
			i, err := strconv.Atoi(key[j+1:])
			return key[:j], i, err == nil
		}
	}
	return "", 0, false
}
