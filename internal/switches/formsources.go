// SPDX-License-Identifier: GPL-3.0-or-later

package switches

import (
	"context"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that switches offer (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "switches", Description: "Switches"},
		{Name: "switch.ports", Params: []string{"switch"}, Description: "Ports of a switch"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "switches", s.sourceSwitches),
		formsource.Bind(specs, "switch.ports", s.sourcePorts),
	}
}

func (s *Service) sourceSwitches(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	var out []formsource.Option
	for _, n := range s.order {
		if subj.Permissions.AllowsAny(Module, n, rbac.ActionRead) {
			out = append(out, formsource.Option{Value: n, Label: n})
		}
	}
	return out, nil
}

func (s *Service) sourcePorts(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	name := params["switch"]
	x, err := s.visible(subj, name)
	if err != nil {
		return nil, nil //nolint:nilerr // an unknown switch has no ports
	}
	ports, err := x.backend.Ports(ctx)
	if err != nil {
		return nil, err
	}
	var out []formsource.Option
	for _, p := range ports {
		if !subj.Can(rbac.P(Module, name, PortResource(p.Name), rbac.ActionRead)) {
			continue
		}
		label := p.Name
		if p.Description != "" {
			label += " (" + p.Description + ")"
		}
		out = append(out, formsource.Option{Value: p.Name, Label: label})
	}
	return out, nil
}
