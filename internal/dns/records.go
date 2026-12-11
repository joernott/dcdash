// SPDX-License-Identifier: GPL-3.0-or-later

package dns

import (
	"context"
	"slices"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/netbox"
)

// The record changes shared by the API handlers, the creation of guests (PlannedRecord)
// and the workflow actions: each writes its audit entry with the actor of base and updates
// NetBox.

// Audit actions of record changes.
const (
	AuditRecordCreate = "dns.record.create"
	AuditRecordDelete = "dns.record.delete"
)

// createRecord adds a record with the version of its record set.
func (s *Service) createRecord(ctx context.Context, base audit.Entry, p Provider, zone string, rec Record, version string, projects *[]string) (Record, *netbox.Result, error) {
	target := recordTarget(p, zone)
	created, err := p.CreateRecord(ctx, zone, rec, version)
	if err != nil {
		d := recordDetails(rec, "")
		d["error"] = err.Error()
		s.audit.RecordFor(ctx, base, AuditRecordCreate, target, audit.ResultFailure, d)
		return Record{}, nil, err
	}
	s.audit.RecordFor(ctx, base, AuditRecordCreate, target, audit.ResultSuccess, recordDetails(created, created.ID))
	return created, s.recordChanged(ctx, netboxBase(base), target, created, nil, projects), nil
}

// deleteRecord deletes a record. It is looked up first, so that the audit entry shows what
// was deleted and NetBox can be updated; found is false if it wasn't there.
func (s *Service) deleteRecord(ctx context.Context, base audit.Entry, p Provider, zone, id, version string) (old Record, found bool, nb *netbox.Result, err error) {
	target := recordTarget(p, zone)
	details := map[string]any{"id": id}
	old, found = s.findRecord(ctx, p, zone, id)
	if found {
		details = recordDetails(old, id)
	}
	if err := p.DeleteRecord(ctx, zone, id, version); err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, base, AuditRecordDelete, target, audit.ResultFailure, details)
		return old, found, nil, err
	}
	s.audit.RecordFor(ctx, base, AuditRecordDelete, target, audit.ResultSuccess, details)
	if found {
		nb = s.recordDeleted(ctx, netboxBase(base), target, old)
	}
	return old, found, nb, nil
}

// findRecord looks up a record by ID; false if it can't be found (the change itself then
// reports the error).
func (s *Service) findRecord(ctx context.Context, p Provider, zone, id string) (Record, bool) {
	rs, err := p.Records(ctx, zone)
	if err != nil {
		return Record{}, false
	}
	i := slices.IndexFunc(rs.Records, func(x Record) bool { return x.ID == id })
	if i < 0 {
		return Record{}, false
	}
	return rs.Records[i], true
}

// netboxBase is base for the NetBox write-back, which sets its own action.
func netboxBase(base audit.Entry) audit.Entry {
	base.Action = ""
	return base
}
