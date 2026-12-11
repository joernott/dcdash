// SPDX-License-Identifier: GPL-3.0-or-later

package dhcp

import (
	"context"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that DHCP offers (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "dhcp.servers", Description: "DHCP servers"},
		{Name: "dhcp.subnets", Params: []string{"server"}, Description: "Subnets of a DHCP server (value: subnet ID)"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "dhcp.servers", s.sourceServers),
		formsource.Bind(specs, "dhcp.subnets", s.sourceSubnets),
	}
}

func (s *Service) sourceServers(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	var out []formsource.Option
	for _, n := range s.order {
		if subj.Permissions.AllowsAny(Module, n, rbac.ActionRead) {
			out = append(out, formsource.Option{Value: n, Label: n})
		}
	}
	return out, nil
}

func (s *Service) sourceSubnets(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	name := params["server"]
	srv, ok := s.servers[name]
	if !ok || !subj.Permissions.AllowsAny(Module, name, rbac.ActionRead) {
		return nil, nil
	}
	_, subnets, err := s.state(ctx, srv, false)
	if err != nil {
		return nil, err
	}
	var out []formsource.Option
	for _, sn := range subnets {
		if !subj.Can(rbac.P(Module, name, sn.Prefix, rbac.ActionRead)) {
			continue
		}
		label := sn.Prefix
		if sn.SharedNetwork != nil && *sn.SharedNetwork != "" {
			label += " (" + *sn.SharedNetwork + ")"
		}
		out = append(out, formsource.Option{Value: int(sn.ID), Label: label})
	}
	return out, nil
}
