// SPDX-License-Identifier: GPL-3.0-or-later

package netbox

import (
	"context"
	"errors"
	"strconv"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/rbac"
)

// Workflow actions of the NetBox module (task 24.5.7).

// ActionGuestSync writes a Proxmox guest to NetBox; it audits netbox.apply.
const ActionGuestSync = "netbox.guest.sync"

// GuestRef names a Proxmox guest: the input of netbox.guest.sync.
type GuestRef struct {
	// Cluster is dcdash's name of the Proxmox cluster.
	Cluster string `json:"cluster"`
	// Type is qemu or lxc.
	Type string `json:"type"`
	VMID int    `json:"vmid"`
}

var specGuestSync = action.Spec{
	ID: ActionGuestSync, Description: "Writes the current state of a Proxmox guest (name, resources, disks, " +
		"interfaces, addresses) to NetBox, as the comparison view does. Needs proxmox:<cluster>:<type>/<vmid>:read and " +
		"either write on the guest or netbox:<netbox>:sync:write.",
	Input: GuestRef{}, Output: Result{}, Idempotent: true,
}

// ActionSpecs are the actions of the module.
func ActionSpecs() []action.Spec { return []action.Spec{specGuestSync, specTagCreate, specTagDelete} }

// Actions returns the actions bound to the service.
func (s *Service) Actions() []action.Action {
	return append([]action.Action{action.Bind(specGuestSync, s.actionSyncGuest)}, s.tagActions()...)
}

func (s *Service) actionSyncGuest(ctx context.Context, rc action.RunContext, in GuestRef) (Result, error) {
	if in.Type != "qemu" && in.Type != "lxc" {
		return Result{}, action.Errorf(action.ErrInvalid, "type must be qemu or lxc")
	}
	container := in.Type == "lxc"
	if _, ok := s.cfg.Clusters[in.Cluster]; !ok || rc.Subject == nil || !canReadGuest(rc.Subject, in.Cluster, container, in.VMID) {
		return Result{}, action.Errorf(action.ErrNotFound, "unknown guest %s/%s/%d", in.Cluster, in.Type, in.VMID)
	}
	guestWrite := rbac.P("proxmox", in.Cluster, in.Type+"/"+strconv.Itoa(in.VMID), rbac.ActionWrite)
	if sync := s.syncPermission(rbac.ActionWrite); !rc.Subject.Can(guestWrite) && !rc.Subject.Can(sync) {
		return Result{}, &rbac.DeniedError{Permission: guestWrite}
	}
	res, err := s.ApplyGuest(ctx, rc.Audit, in.Cluster, container, in.VMID)
	switch {
	case errors.Is(err, ErrNotFound):
		return Result{}, action.Errorf(action.ErrNotFound, "unknown guest %s/%s/%d", in.Cluster, in.Type, in.VMID)
	case errors.Is(err, ErrTemplate):
		return Result{}, action.Wrap(action.ErrInvalid, err)
	case errors.Is(err, ErrUnavailable):
		return Result{}, action.Wrap(action.ErrUnavailable, err)
	case err != nil:
		return Result{}, err
	case res.Status == StatusFailed:
		return *res, action.Errorf(action.ErrBackend, "NetBox: %s", res.Error)
	}
	return *res, nil
}
