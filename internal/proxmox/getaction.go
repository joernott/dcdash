// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/rbac"
)

// ActionGuestGet reads a guest for a workflow (task 26.5), for example its MAC addresses
// before it is deleted.
const ActionGuestGet = "proxmox.guest.get"

// GuestOutput is the output of proxmox.guest.get.
type GuestOutput struct {
	Cluster string `json:"cluster"`
	Type    string `json:"type"`
	VMID    int    `json:"vmid"`
	Node    string `json:"node"`
	Name    string `json:"name"`
	// Status is running, stopped, ... as Proxmox reports it.
	Status string `json:"status"`
	// Networks are the network devices with their MAC addresses and static addresses.
	Networks []GuestNetwork `json:"networks"`
	// Projects are the projects of the guest (its tags that are projects).
	Projects []string `json:"projects"`
}

var specGuestGet = action.Spec{
	ID: ActionGuestGet, Description: "Reads a guest: node, name, status, network devices (MAC addresses, VLANs, " +
		"static addresses) and projects. Needs proxmox:<cluster>:<type>/<vmid>:read.",
	Input: GuestRef{}, Output: GuestOutput{}, Idempotent: true,
}

func (s *Service) actionGetGuest(ctx context.Context, rc action.RunContext, in GuestRef) (GuestOutput, error) {
	c, res, err := s.actionGuest(ctx, rc.Subject, in, rbac.ActionRead)
	if err != nil {
		return GuestOutput{}, err
	}
	g, err := s.NetBoxGuest(ctx, c.Name(), res.Type == TypeLXC, res.VMID)
	if err != nil {
		return GuestOutput{}, actionError(err)
	}
	out := GuestOutput{Cluster: c.Name(), Type: res.Type, VMID: res.VMID, Node: res.Node, Name: g.Name, Status: res.Status,
		Networks: []GuestNetwork{}, Projects: append([]string{}, g.Projects...)}
	for _, n := range g.Networks {
		out.Networks = append(out.Networks, GuestNetwork{Name: n.Name, MAC: n.MAC, VLAN: n.VLAN, Addresses: append([]string{}, n.Addresses...)})
	}
	return out, nil
}
