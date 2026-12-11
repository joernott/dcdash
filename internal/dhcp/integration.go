// SPDX-License-Identifier: GPL-3.0-or-later

package dhcp

import (
	"context"
	"fmt"
	"time"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/dhcp/kea"
	"github.com/joernott/dcdash/internal/rbac"
)

// Reservations requested by other modules, e.g. by the creation of a guest in
// the Proxmox module (task 11.14). PlanReservation checks the permission and
// the request when the user submits it; Create adds the reservation later.

// PlannedReservation is a checked reservation that is not created yet.
type PlannedReservation struct {
	s   *Service
	q   request
	res kea.Reservation
	// Target is the audit target, e.g. "kea4/192.0.2.0/24".
	Target string
}

// PlanReservation checks that subj may add the reservation to the server's
// subnet and that it is valid. A missing permission is an *rbac.DeniedError.
func (s *Service) PlanReservation(ctx context.Context, subj *rbac.Subject, server string, req ReservationRequest) (*PlannedReservation, error) {
	q, err := s.request(ctx, subj, server)
	if err != nil {
		return nil, err
	}
	res, known := resource(q.subnets, req.SubnetID)
	if !known {
		return nil, invalid("unknown subnet %d", req.SubnetID)
	}
	if perm := rbac.P(Module, server, res, rbac.ActionWrite); !subj.Can(perm) {
		return nil, &rbac.DeniedError{Permission: perm}
	}
	if !q.info.Capabilities.ReservationWrite && len(s.partners(server)) == 0 {
		return nil, errNoHostDatabase
	}
	r, err := q.reservation(req)
	if err != nil {
		return nil, err
	}
	return &PlannedReservation{s: s, q: q, res: r, Target: target(server, subnetName(q.subnets, r.SubnetID))}, nil
}

// request reads the state of a server for a change by subj outside of an HTTP request.
func (s *Service) request(ctx context.Context, subj *rbac.Subject, server string) (request, error) {
	srv, ok := s.servers[server]
	if !ok {
		return request{}, invalid("unknown DHCP server %q", server)
	}
	info, subnets, err := s.state(ctx, srv, false)
	if err != nil {
		return request{}, fmt.Errorf("DHCP server %s: %w", server, err)
	}
	return request{srv: srv, name: server, subj: subj, info: info, subnets: subnets}, nil
}

// Family returns "v4" or "v6" for a known server, "" otherwise.
func (s *Service) Family(server string) string {
	if srv, ok := s.servers[server]; ok {
		return srv.backend.Family()
	}
	return ""
}

// Describe names the reservation for the progress of a job.
func (p *PlannedReservation) Describe() string {
	addr := p.res.IPAddress
	if addr == "" && len(p.res.IPAddresses) > 0 {
		addr = p.res.IPAddresses[0]
	}
	if addr == "" {
		addr = p.res.HWAddress
	}
	return addr + " (" + p.q.name + ")"
}

// Create adds the reservation and records it in the audit log as
// dhcp.reservation.create, with the actor of entry.
func (p *PlannedReservation) Create(ctx context.Context, entry audit.Entry) error {
	entry.Time = time.Time{}
	_, _, err := p.s.createReservation(ctx, entry, p.q, p.res, nil)
	return err
}
