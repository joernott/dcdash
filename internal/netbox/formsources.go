// SPDX-License-Identifier: GPL-3.0-or-later

package netbox

import (
	"context"
	"errors"
	"net/url"
	"strconv"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that NetBox offers (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "netbox.vlans", Description: "VLANs in the configured VLAN group or site (value: VLAN ID)"},
		{Name: "netbox.prefixes", Params: []string{"vlan"}, Description: "Prefixes of a VLAN (VLAN ID) in the configured VRF"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "netbox.vlans", s.sourceVLANs),
		formsource.Bind(specs, "netbox.prefixes", s.sourcePrefixes),
	}
}

func (s *Service) canIPAM(subj *rbac.Subject) bool {
	return subj.Can(rbac.P(Module, s.cfg.Name, ResourceIPAM, rbac.ActionRead))
}

func (s *Service) sourceVLANs(ctx context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	if !s.canIPAM(subj) {
		return nil, nil
	}
	q, err := s.vlanQuery(ctx, 0)
	if err != nil {
		return nil, err
	}
	vlans, err := s.client.VLANs(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]formsource.Option, 0, len(vlans))
	for _, v := range vlans {
		label := strconv.Itoa(v.VID)
		if v.Name != "" {
			label += " " + v.Name
		}
		out = append(out, formsource.Option{Value: v.VID, Label: label})
	}
	return out, nil
}

func (s *Service) sourcePrefixes(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	vid, err := strconv.Atoi(params["vlan"])
	if err != nil || vid < 1 || vid > 4094 || !s.canIPAM(subj) {
		return nil, nil //nolint:nilerr // an invalid VLAN has no prefixes
	}
	q, err := s.vlanQuery(ctx, vid)
	if err != nil {
		return nil, err
	}
	vlans, err := s.client.VLANs(ctx, q)
	if err != nil || len(vlans) == 0 {
		return nil, err
	}
	vrf, err := s.vrfFilter(ctx)
	if err != nil {
		return nil, err
	}
	prefixes, err := s.client.Prefixes(ctx, url.Values{"vlan_id": {strconv.FormatInt(vlans[0].ID, 10)}, "vrf_id": {vrf}})
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]formsource.Option, 0, len(prefixes))
	for _, p := range prefixes {
		label := p.Prefix
		if p.Description != "" {
			label += " (" + p.Description + ")"
		}
		out = append(out, formsource.Option{Value: p.Prefix, Label: label})
	}
	return out, nil
}
