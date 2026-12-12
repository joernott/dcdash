// SPDX-License-Identifier: GPL-3.0-or-later

package dns

import (
	"context"
	"errors"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/rbac"
)

// Workflow actions of the DNS module (task 24.5.3).

// RecordInput is the input of dns.record.create.
type RecordInput struct {
	// Provider is the name of the DNS provider (dns.providers[].name).
	Provider string `json:"provider"`
	Zone     string `json:"zone"`
	// Name is the fully qualified name, or a name relative to the zone ("www", "@").
	Name    string `json:"name"`
	Type    string `json:"type"`
	TTL     uint32 `json:"ttl,omitempty"`
	Content string `json:"content"`
	// Proxied and Comment are Cloudflare settings.
	Proxied *bool  `json:"proxied,omitempty"`
	Comment string `json:"comment,omitempty"`
}

// RecordOutput is the output of dns.record.create.
type RecordOutput struct {
	Provider string `json:"provider"`
	Zone     string `json:"zone"`
	Record
	// NetBox is the result of the NetBox write-back of an A or AAAA record, if any.
	NetBox *netbox.Result `json:"netbox,omitempty"`
}

// RecordRef names a record: the input of dns.record.delete.
type RecordRef struct {
	Provider string `json:"provider"`
	Zone     string `json:"zone"`
	ID       string `json:"id"`
}

// DeleteOutput is the output of dns.record.delete.
type DeleteOutput struct {
	// Deleted is false if the record didn't exist.
	Deleted bool           `json:"deleted"`
	NetBox  *netbox.Result `json:"netbox,omitempty"`
}

var (
	specRecordCreate = action.Spec{
		ID: AuditRecordCreate, Description: "Creates a DNS record in a zone. An A or AAAA record also sets the DNS name " +
			"of its address in NetBox. Needs dns:<provider>:<zone>:write.",
		Input: RecordInput{}, Output: RecordOutput{}, Undo: AuditRecordDelete,
	}
	specRecordDelete = action.Spec{
		ID: AuditRecordDelete, Description: "Deletes a DNS record by its ID; a record that doesn't exist is no error " +
			"(deleted: false). Needs dns:<provider>:<zone>:write.",
		Input: RecordRef{}, Output: DeleteOutput{}, Idempotent: true,
	}
)

// ActionSpecs are the actions of the module.
func ActionSpecs() []action.Spec {
	return []action.Spec{specRecordCreate, specRecordDelete, specRecordFind}
}

// Actions returns the actions bound to the service.
func (s *Service) Actions() []action.Action {
	create := action.Bind(specRecordCreate, s.actionCreateRecord)
	create = action.WithUndo(create, func(in RecordInput, out RecordOutput) (any, error) {
		return RecordRef{Provider: out.Provider, Zone: out.Zone, ID: out.ID}, nil
	})
	return []action.Action{create, action.Bind(specRecordDelete, s.actionDeleteRecord), action.Bind(specRecordFind, s.actionFindRecords)}
}

func (s *Service) actionCreateRecord(ctx context.Context, rc action.RunContext, in RecordInput) (RecordOutput, error) {
	pl, err := s.PlanRecord(rc.Subject, in.Provider, in.Zone, RecordRequest{
		Name: in.Name, Type: in.Type, TTL: in.TTL, Content: in.Content, Proxied: in.Proxied, Comment: in.Comment})
	if err != nil {
		return RecordOutput{}, actionError(err)
	}
	rc.Report(pl.Describe())
	rec, nb, err := pl.create(ctx, rc.Audit)
	if err != nil {
		return RecordOutput{}, actionError(err)
	}
	return RecordOutput{Provider: pl.p.Name(), Zone: pl.zone, Record: rec, NetBox: nb}, nil
}

func (s *Service) actionDeleteRecord(ctx context.Context, rc action.RunContext, in RecordRef) (DeleteOutput, error) {
	p, ok := s.providers[in.Provider]
	if !ok {
		return DeleteOutput{}, action.Errorf(action.ErrInvalid, "unknown DNS provider %q", in.Provider)
	}
	zone := NormalizeName(in.Zone)
	if !ValidZoneName(zone) {
		return DeleteOutput{}, action.Errorf(action.ErrInvalid, "invalid zone name %q", in.Zone)
	}
	if in.ID == "" {
		return DeleteOutput{}, action.Errorf(action.ErrInvalid, "id: required")
	}
	if perm := rbac.P(Module, p.Name(), zone, rbac.ActionWrite); !rc.Subject.Can(perm) {
		return DeleteOutput{}, &rbac.DeniedError{Permission: perm}
	}
	// A missing zone is an error; a missing record was deleted already.
	rec, ok, err := s.recordExists(ctx, p, zone, in.ID)
	if err != nil || !ok {
		return DeleteOutput{}, actionError(err)
	}
	_, _, nb, err := s.deleteRecord(ctx, rc.Audit, p, zone, in.ID, rec.Version)
	if err != nil {
		return DeleteOutput{}, actionError(err)
	}
	return DeleteOutput{Deleted: true, NetBox: nb}, nil
}

// recordExists reports whether a record exists; an error if its zone can't be read.
func (s *Service) recordExists(ctx context.Context, p Provider, zone, id string) (Record, bool, error) {
	set, err := p.Records(ctx, zone)
	if err != nil {
		return Record{}, false, err
	}
	for _, r := range set.Records {
		if r.ID == id {
			return r, true, nil
		}
	}
	return Record{}, false, nil
}

// actionError gives a provider error its action error code; nil stays nil.
func actionError(err error) error {
	if err == nil {
		return nil
	}
	var ve *ValidationError
	switch {
	case errors.As(err, &ve), errors.Is(err, ErrUnsupported):
		return action.Wrap(action.ErrInvalid, err)
	case errors.Is(err, ErrNotFound):
		return action.Wrap(action.ErrNotFound, err)
	case errors.Is(err, ErrConflict), errors.Is(err, ErrExists):
		return action.Wrap(action.ErrConflict, err)
	case errors.Is(err, ErrUnavailable):
		return action.Wrap(action.ErrUnavailable, err)
	}
	return err // denied permissions keep their type; the rest is ErrBackend
}
