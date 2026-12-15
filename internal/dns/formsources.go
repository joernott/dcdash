// SPDX-License-Identifier: GPL-3.0-or-later

package dns

import (
	"context"
	"strings"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that DNS offers (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "dns.providers", Description: "DNS providers"},
		{Name: "dns.zones", Params: []string{"provider"}, Description: "Zones of a DNS provider"},
		{Name: "dns.reversezones", Params: []string{"provider"}, Description: "Reverse zones (in-addr.arpa, ip6.arpa) of a DNS provider"},
		{Name: "dns.forwardzones", Params: []string{"provider"}, Description: "Forward zones (not in-addr.arpa or ip6.arpa) of a DNS provider"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "dns.providers", s.sourceProviders),
		formsource.Bind(specs, "dns.zones", s.sourceZones),
		formsource.Bind(specs, "dns.reversezones", s.sourceReverseZones),
		formsource.Bind(specs, "dns.forwardzones", s.sourceForwardZones),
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
	return s.zoneOptions(ctx, subj, params, allZones)
}

// sourceReverseZones offers only the reverse zones, for PTR records (task 28.8.4).
func (s *Service) sourceReverseZones(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	return s.zoneOptions(ctx, subj, params, reverseZones)
}

// sourceForwardZones offers only the forward zones, for A, AAAA and CNAME records (task 28.8.8).
func (s *Service) sourceForwardZones(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	return s.zoneOptions(ctx, subj, params, forwardZones)
}

// zoneKind selects the zones a source offers.
type zoneKind int

const (
	allZones zoneKind = iota
	reverseZones
	forwardZones
)

func (s *Service) zoneOptions(ctx context.Context, subj *rbac.Subject, params map[string]string, kind zoneKind) ([]formsource.Option, error) {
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
		if (kind == allZones || (kind == reverseZones) == IsReverseZone(z.Name)) && subj.Can(rbac.P(Module, name, z.Name, rbac.ActionRead)) {
			out = append(out, formsource.Option{Value: z.Name, Label: z.Name})
		}
	}
	return out, nil
}

// IsReverseZone reports whether a zone holds PTR records: below in-addr.arpa or ip6.arpa.
func IsReverseZone(name string) bool {
	n := strings.TrimSuffix(strings.ToLower(name), ".")
	return n == "in-addr.arpa" || n == "ip6.arpa" || strings.HasSuffix(n, ".in-addr.arpa") || strings.HasSuffix(n, ".ip6.arpa")
}
