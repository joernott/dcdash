// SPDX-License-Identifier: GPL-3.0-or-later

package dns

import (
	"context"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that DNS offers (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "dns.providers", Description: "DNS providers"},
		{Name: "dns.zones", Params: []string{"provider"}, Description: "Zones of a DNS provider"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "dns.providers", s.sourceProviders),
		formsource.Bind(specs, "dns.zones", s.sourceZones),
	}
}

func (s *Service) sourceProviders(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	var out []formsource.Option
	for _, n := range s.order {
		if subj.Permissions.AllowsAny(Module, n, rbac.ActionRead) {
			out = append(out, formsource.Option{Value: n, Label: n})
		}
	}
	return out, nil
}

func (s *Service) sourceZones(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	name := params["provider"]
	p, ok := s.providers[name]
	if !ok || !subj.Permissions.AllowsAny(Module, name, rbac.ActionRead) {
		return nil, nil
	}
	zones, err := p.Zones(ctx)
	if err != nil {
		return nil, err
	}
	var out []formsource.Option
	for _, z := range zones {
		if subj.Can(rbac.P(Module, name, z.Name, rbac.ActionRead)) {
			out = append(out, formsource.Option{Value: z.Name, Label: z.Name})
		}
	}
	return out, nil
}
