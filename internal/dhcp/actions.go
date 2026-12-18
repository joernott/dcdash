// SPDX-License-Identifier: GPL-3.0-or-later

package dhcp

import (
	"context"
	"errors"
	"net/netip"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/dhcp/kea"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/rbac"
)

// Workflow actions of the DHCP module (task 24.5.4).

// ReservationInput is the input of dhcp.reservation.create.
type ReservationInput struct {
	// Server is the name of the DHCP server (dhcp.servers[].name).
	Server string `json:"server"`
	// The subnet by its Kea ID or by its prefix ("192.0.2.0/24"); 0 and no prefix is a
	// global reservation.
	SubnetID uint32 `json:"subnetId,omitempty"`
	Subnet   string `json:"subnet,omitempty"`
	// IdentifierType is hw-address, client-id (DHCPv4) or duid (DHCPv6).
	IdentifierType string   `json:"identifierType"`
	Identifier     string   `json:"identifier"`
	IPAddresses    []string `json:"ipAddresses,omitempty"`
	Prefixes       []string `json:"prefixes,omitempty"`
	Hostname       string   `json:"hostname,omitempty"`
	// NextServer and BootFileName are the boot fields of a DHCPv4 reservation (task 29.4).
	NextServer   string `json:"nextServer,omitempty"`
	BootFileName string `json:"bootFileName,omitempty"`
	// BootFileOption is option 67 (boot-file-name, always sent), e.g. for UEFI HTTP boot
	// (task 30.1).
	BootFileOption string `json:"bootFileOption,omitempty"`
}

// ReservationRef names a reservation: the input of dhcp.reservation.delete.
type ReservationRef struct {
	Server         string `json:"server"`
	SubnetID       uint32 `json:"subnetId,omitempty"`
	Subnet         string `json:"subnet,omitempty"`
	IdentifierType string `json:"identifierType"`
	Identifier     string `json:"identifier"`
}

// ReservationOutput is the output of dhcp.reservation.create.
type ReservationOutput struct {
	Server         string   `json:"server"`
	SubnetID       uint32   `json:"subnetId"`
	Subnet         string   `json:"subnet"`
	IdentifierType string   `json:"identifierType"`
	Identifier     string   `json:"identifier"`
	IPAddresses    []string `json:"ipAddresses"`
	Prefixes       []string `json:"prefixes,omitempty"`
	Hostname       string   `json:"hostname,omitempty"`
	NextServer     string   `json:"nextServer,omitempty"`
	BootFileName   string   `json:"bootFileName,omitempty"`
	BootFileOption string   `json:"bootFileOption,omitempty"`
	// StoredOn is the server that stores the reservation (an HA partner with the host
	// database, if the server itself has none).
	StoredOn string         `json:"storedOn"`
	NetBox   *netbox.Result `json:"netbox,omitempty"`
}

// DeleteOutput is the output of dhcp.reservation.delete.
type DeleteOutput struct {
	// Deleted is false if the reservation didn't exist.
	Deleted bool           `json:"deleted"`
	NetBox  *netbox.Result `json:"netbox,omitempty"`
}

var (
	specReservationCreate = action.Spec{
		ID: AuditReservationCreate, Description: "Creates a host reservation in the host database of a DHCP server " +
			"and writes its addresses to NetBox. Needs dhcp:<server>:<subnet>:write.",
		Input: ReservationInput{}, Output: ReservationOutput{}, Undo: AuditReservationDelete,
	}
	specReservationDelete = action.Spec{
		ID: AuditReservationDelete, Description: "Deletes a host reservation from the host database; one that doesn't " +
			"exist is no error (deleted: false). Needs dhcp:<server>:<subnet>:write.",
		Input: ReservationRef{}, Output: DeleteOutput{}, Idempotent: true,
	}
)

// ActionSpecs are the actions of the module.
func ActionSpecs() []action.Spec { return []action.Spec{specReservationCreate, specReservationDelete} }

// Actions returns the actions bound to the service.
func (s *Service) Actions() []action.Action {
	create := action.Bind(specReservationCreate, s.actionCreateReservation)
	create = action.WithUndo(create, func(_ ReservationInput, out ReservationOutput) (any, error) {
		return ReservationRef{Server: out.Server, SubnetID: out.SubnetID, IdentifierType: out.IdentifierType, Identifier: out.Identifier}, nil
	})
	return []action.Action{create, action.Bind(specReservationDelete, s.actionDeleteReservation)}
}

func (s *Service) actionCreateReservation(ctx context.Context, rc action.RunContext, in ReservationInput) (ReservationOutput, error) {
	q, err := s.request(ctx, rc.Subject, in.Server)
	if err != nil {
		return ReservationOutput{}, actionError(err)
	}
	subnetID, err := q.subnetID(in.SubnetID, in.Subnet)
	if err != nil {
		return ReservationOutput{}, actionError(err)
	}
	if err := q.permit(subnetID); err != nil {
		return ReservationOutput{}, err
	}
	res, err := q.reservation(ReservationRequest{SubnetID: subnetID, IdentifierType: in.IdentifierType, Identifier: in.Identifier,
		IPAddresses: in.IPAddresses, Prefixes: in.Prefixes, Hostname: in.Hostname,
		NextServer: optional(in.NextServer), BootFileName: optional(in.BootFileName),
		BootFileOption: optional(in.BootFileOption)})
	if err != nil {
		return ReservationOutput{}, actionError(err)
	}
	b, nb, err := s.createReservation(ctx, rc.Audit, q, res, nil)
	if err != nil {
		return ReservationOutput{}, actionError(err)
	}
	typ, id := res.Identifier()
	addrs := res.IPAddresses
	if res.IPAddress != "" {
		addrs = []string{res.IPAddress}
	}
	return ReservationOutput{Server: q.name, SubnetID: res.SubnetID, Subnet: subnetName(q.subnets, res.SubnetID),
		IdentifierType: typ, Identifier: id, IPAddresses: addrs, Prefixes: res.Prefixes, Hostname: res.Hostname,
		NextServer: bootServer(res.NextServer), BootFileName: res.BootFileName, BootFileOption: bootFileOption(res.Options),
		StoredOn: b.Name(), NetBox: nb}, nil
}

func (s *Service) actionDeleteReservation(ctx context.Context, rc action.RunContext, in ReservationRef) (DeleteOutput, error) {
	q, err := s.request(ctx, rc.Subject, in.Server)
	if err != nil {
		return DeleteOutput{}, actionError(err)
	}
	subnetID, err := q.subnetID(in.SubnetID, in.Subnet)
	if err != nil {
		return DeleteOutput{}, actionError(err)
	}
	if err := q.permit(subnetID); err != nil {
		return DeleteOutput{}, err
	}
	id, ok := normalizeHex(in.Identifier)
	if !ok {
		return DeleteOutput{}, action.Errorf(action.ErrInvalid, "the identifier must be hex bytes, e.g. aa:bb:cc:dd:ee:ff")
	}
	b, err := s.writeTarget(ctx, q)
	if err != nil {
		return DeleteOutput{}, actionError(err)
	}
	cur, found, err := b.Reservation(ctx, subnetID, in.IdentifierType, id, kea.SourceDatabase)
	switch {
	case err != nil:
		return DeleteOutput{}, actionError(err)
	case !found:
		if _, inConfig, _ := b.Reservation(ctx, subnetID, in.IdentifierType, id, kea.SourceConfig); inConfig {
			return DeleteOutput{}, action.Errorf(action.ErrConflict, "the reservation is in the configuration file and can't be deleted")
		}
		return DeleteOutput{}, nil
	}
	nb, err := s.deleteReservation(ctx, rc.Audit, q, b, cur)
	if err != nil {
		return DeleteOutput{}, actionError(err)
	}
	return DeleteOutput{Deleted: true, NetBox: nb}, nil
}

// subnetID returns the ID of a subnet given by its ID or its prefix (not both).
func (q request) subnetID(id uint32, prefix string) (uint32, error) {
	if prefix == "" {
		if _, ok := resource(q.subnets, id); !ok {
			return 0, invalid("unknown subnet %d", id)
		}
		return id, nil
	}
	if id != 0 {
		return 0, invalid("give subnetId or subnet, not both")
	}
	p, err := netip.ParsePrefix(prefix)
	if err != nil {
		return 0, invalid("%q is not a prefix", prefix)
	}
	for _, sn := range q.subnets {
		if sp, err := netip.ParsePrefix(sn.Prefix); err == nil && sp.Masked() == p.Masked() {
			return sn.ID, nil
		}
	}
	return 0, invalid("the server %s has no subnet %s", q.name, prefix)
}

// permit checks that the subject may change reservations of a subnet.
func (q request) permit(subnetID uint32) error {
	res, _ := resource(q.subnets, subnetID)
	if perm := rbac.P(Module, q.name, res, rbac.ActionWrite); !q.subj.Can(perm) {
		return &rbac.DeniedError{Permission: perm}
	}
	return nil
}

// actionError gives an error of the module its action error code; nil stays nil.
func actionError(err error) error {
	var ve *validationError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ve):
		return action.Wrap(action.ErrInvalid, err)
	case errors.Is(err, errNoHostDatabase), errors.Is(err, kea.ErrUnsupported):
		return action.Errorf(action.ErrInvalid, "reservations can only be changed on servers with a host database: %v", err)
	case errors.Is(err, kea.ErrConflict):
		return action.Wrap(action.ErrConflict, err)
	case errors.Is(err, kea.ErrUnavailable):
		return action.Wrap(action.ErrUnavailable, err)
	}
	return err // denied permissions keep their type; the rest is ErrBackend
}

// optional returns a pointer to s, or nil if it is empty: an empty input leaves a field out.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
