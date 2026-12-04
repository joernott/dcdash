// SPDX-License-Identifier: GPL-3.0-or-later

package backup

import (
	"context"
	"time"

	"github.com/rs/zerolog"
)

// Job backs up all devices of a module; it audits and logs its results itself.
type Job func(ctx context.Context)

// NextRun returns the next time at hour:minute (local time of now) after now.
func NextRun(now time.Time, hour, minute int) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !next.After(now) {
		next = time.Date(now.Year(), now.Month(), now.Day()+1, hour, minute, 0, 0, now.Location())
	}
	return next
}

// Daily runs the jobs every day at hour:minute until ctx ends (task 19.6).
func Daily(hour, minute int, log zerolog.Logger, jobs ...Job) func(ctx context.Context) {
	return func(ctx context.Context) {
		for {
			next := NextRun(time.Now(), hour, minute)
			log.Info().Time("next", next).Msg("next scheduled backup")
			t := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			for _, j := range jobs {
				j(ctx)
			}
		}
	}
}
