// SPDX-License-Identifier: GPL-3.0-or-later

package dns

import (
	"context"
	"strings"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/rbac"
)

// ActionRecordFind looks records up for a workflow (task 26.5), for example the records of a
// guest that is deleted.
const ActionRecordFind = "dns.record.find"

// FindInput is the input of dns.record.find; empty fields match every record.
type FindInput struct {
	Provider string `json:"provider"`
	Zone     string `json:"zone"`
	// Name is the fully qualified name or a name relative to the zone ("www", "@").
	Name    string `json:"name,omitempty"`
	Type    string `json:"type,omitempty"`
	Content string `json:"content,omitempty"`
}

// FindOutput is the output of dns.record.find.
type FindOutput struct {
	Provider string   `json:"provider"`
	Zone     string   `json:"zone"`
	Records  []Record `json:"records"`
}

// maxFound limits the records dns.record.find returns.
const maxFound = 500

var specRecordFind = action.Spec{
	ID: ActionRecordFind, Description: "Finds the records of a zone by name, type and content (empty fields match " +
		"all; at most 500 records). Their IDs are the input of dns.record.delete. Needs dns:<provider>:<zone>:read.",
	Input: FindInput{}, Output: FindOutput{}, Idempotent: true,
}

func (s *Service) actionFindRecords(ctx context.Context, rc action.RunContext, in FindInput) (FindOutput, error) {
	p, ok := s.providers[in.Provider]
	if !ok {
		return FindOutput{}, action.Errorf(action.ErrInvalid, "unknown DNS provider %q", in.Provider)
	}
	zone := NormalizeName(in.Zone)
	if !ValidZoneName(zone) {
		return FindOutput{}, action.Errorf(action.ErrInvalid, "invalid zone name %q", in.Zone)
	}
	if perm := rbac.P(Module, p.Name(), zone, rbac.ActionRead); !rc.Subject.Can(perm) {
		return FindOutput{}, &rbac.DeniedError{Permission: perm}
	}
	set, err := p.Records(ctx, zone)
	if err != nil {
		return FindOutput{}, actionError(err)
	}
	match := recordFilter(zone, in.Name, in.Type, in.Content)
	out := FindOutput{Provider: p.Name(), Zone: zone, Records: []Record{}}
	for _, r := range set.Records {
		if match(r) {
			out.Records = append(out.Records, r)
			if len(out.Records) == maxFound {
				break
			}
		}
	}
	return out, nil
}

// recordFilter matches the records of a zone by name (fully qualified or relative to the
// zone, "@" for the apex), type and content (trailing dots and case ignored); empty fields
// match every record. Used by dns.record.find and the record list (task 29.3).
func recordFilter(zone, name, typ, content string) func(Record) bool {
	name = NormalizeName(name)
	switch {
	case name == "@":
		name = zone
	case name != "" && name != zone && !strings.HasSuffix(name, "."+zone):
		name += "." + zone
	}
	content = strings.TrimSuffix(content, ".")
	return func(r Record) bool {
		return (name == "" || NormalizeName(r.Name) == name) && (typ == "" || strings.EqualFold(r.Type, typ)) &&
			(content == "" || strings.EqualFold(strings.TrimSuffix(r.Content, "."), content))
	}
}
