// SPDX-License-Identifier: GPL-3.0-or-later

package firewalls

import (
	"context"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that firewalls offer (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "firewalls", Description: "Firewalls"},
		{Name: "firewall.aliases", Params: []string{"firewall"}, Description: "Aliases of a firewall"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "firewalls", s.sourceFirewalls),
		formsource.Bind(specs, "firewall.aliases", s.sourceAliases),
	}
}

func (s *Service) sourceFirewalls(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	var out []formsource.Option
	for _, n := range s.order {
		if subj.Permissions.AllowsAny(Module, n, rbac.ActionRead) {
			out = append(out, formsource.Option{Value: n, Label: n})
		}
	}
	return out, nil
}

func (s *Service) sourceAliases(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	name := params["firewall"]
	x := s.firewalls[name]
	if x == nil || !subj.Permissions.AllowsAny(Module, name, rbac.ActionRead) {
		return nil, nil
	}
	aliases, err := x.backend.Aliases(ctx)
	if err != nil {
		return nil, err
	}
	var out []formsource.Option
	for _, a := range aliases {
		if !subj.Can(perm(x, AliasResource(a.Name), rbac.ActionRead)) {
			continue
		}
		label := a.Name
		if a.Description != "" {
			label += " (" + a.Description + ")"
		}
		out = append(out, formsource.Option{Value: a.Name, Label: label})
	}
	return out, nil
}
