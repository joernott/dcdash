// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/status"
)

// Service holds the workflow definitions and reloads them.
type Service struct {
	cfg     config.Workflows
	actions action.Catalog
	sources []formsource.Spec
	// roles are the names of the configured roles, which run_as may name; nil doesn't
	// check them.
	roles []string
	log   zerolog.Logger

	mu   sync.RWMutex
	defs []*Definition
	errs []string
}

// New loads the workflow files; actions are the actions they may use, sources the data
// sources their forms may use, roles the roles that run_as may name.
func New(cfg config.Workflows, actions action.Catalog, sources []formsource.Spec, roles []string, log zerolog.Logger) *Service {
	s := &Service{cfg: cfg, actions: actions, sources: sources, roles: roles, log: log.With().Str("component", "workflows").Logger()}
	s.Reload()
	return s
}

// Reload reads the workflow files again. Running instances keep the version they started
// with; new ones use the reloaded definitions.
func (s *Service) Reload() {
	defs, errs := Load(s.cfg.Dir, s.cfg.FormsDir, s.actions, s.sources)
	if s.roles != nil {
		var roleErrs []error
		defs, roleErrs = CheckRunAs(defs, s.roles)
		errs = append(errs, roleErrs...)
	}
	defs, hookErrs := CheckWebhooks(defs, s.cfg.WebhookNames())
	errs = append(errs, hookErrs...)
	msgs := make([]string, 0, len(errs))
	for _, err := range errs {
		msgs = append(msgs, err.Error())
	}
	s.mu.Lock()
	changed := !slices.Equal(versions(s.defs), versions(defs))
	invalid := !slices.Equal(s.errs, msgs)
	s.defs, s.errs = defs, msgs
	s.mu.Unlock()
	if invalid {
		for _, err := range errs {
			s.log.Warn().Err(err).Msg("invalid workflow file")
		}
	}
	if changed {
		s.log.Info().Int("workflows", len(defs)).Msg("workflows loaded")
	}
}

// versions identifies the loaded definitions by name and hash.
func versions(defs []*Definition) []string {
	out := make([]string, 0, len(defs))
	for _, d := range defs {
		out = append(out, d.Name+"@"+d.Hash)
	}
	return out
}

// Run reloads the workflows every reload interval until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	if s.cfg.ReloadInterval <= 0 {
		<-ctx.Done()
		return nil
	}
	t := time.NewTicker(s.cfg.ReloadInterval.D())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			s.Reload()
		}
	}
}

// Definitions returns the loaded workflows, sorted by name. They must not be changed.
func (s *Service) Definitions() []*Definition {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.defs)
}

// Get returns a workflow by name.
func (s *Service) Get(name string) (*Definition, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	i := slices.IndexFunc(s.defs, func(d *Definition) bool { return d.Name == name })
	if i < 0 {
		return nil, false
	}
	return s.defs[i], true
}

// Errors returns the problems of the invalid workflow files.
func (s *Service) Errors() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.errs)
}

// StatusChecks returns the check for the overview page.
func (s *Service) StatusChecks() []status.Check {
	return []status.Check{{Name: "workflows", Kind: "system", Detail: s.check}}
}

func (s *Service) check(context.Context) (status.Detail, error) {
	errs := s.Errors()
	if len(errs) > 0 {
		return status.Detail{}, &status.Error{Code: "workflows.invalid",
			Params: map[string]string{"count": strconv.Itoa(len(errs)), "first": errs[0]},
			Err:    fmt.Errorf("%d invalid workflow files: %s", len(errs), strings.Join(errs, "; "))}
	}
	n := len(s.Definitions())
	return status.Detail{Text: fmt.Sprintf("%d workflows", n), Code: "workflows.loaded",
		Params: map[string]string{"count": strconv.Itoa(n)}}, nil
}
