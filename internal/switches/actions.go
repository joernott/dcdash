// SPDX-License-Identifier: GPL-3.0-or-later

package switches

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/switches/aoscx"
)

// Workflow actions of the switches module (task 24.5.5).

// Action IDs; switch.port.configure writes the audit action switch.port.update.
const (
	ActionMACFind       = "switch.mac.find"
	ActionPortGet       = "switch.port.get"
	ActionPortConfigure = "switch.port.configure"
)

// MACFindInput is the input of switch.mac.find.
type MACFindInput struct {
	// MAC is a MAC address or a part of it with at least 4 hex digits; separators
	// ":", "-" and "." are ignored.
	MAC string `json:"mac"`
	// Switch limits the search to one switch.
	Switch string `json:"switch,omitempty"`
}

// MACFindOutput is the output of switch.mac.find.
type MACFindOutput struct {
	Query string `json:"query"`
	// Found: the address was seen on an access port; Switch, Port and VLAN are that port
	// (the first one if there are several).
	Found  bool   `json:"found"`
	Switch string `json:"switch,omitempty"`
	Port   string `json:"port,omitempty"`
	VLAN   int    `json:"vlan,omitempty"`
	// Results are all ports the address was seen on, uplinks included; Errors the
	// switches that could not be searched.
	Results []MACResult   `json:"results"`
	Errors  []SwitchError `json:"errors"`
}

// PortRef names a port: the input of switch.port.get.
type PortRef struct {
	Switch string `json:"switch"`
	Port   string `json:"port"`
}

// PortOutput is a port in the outputs of the actions.
type PortOutput struct {
	Switch string `json:"switch"`
	aoscx.Port
	// Uplink: a trunk or a port to another switch (LLDP).
	Uplink bool `json:"uplink"`
}

// PortConfigureInput is the input of switch.port.configure; missing fields stay unchanged.
type PortConfigureInput struct {
	Switch      string  `json:"switch"`
	Port        string  `json:"port"`
	Enabled     *bool   `json:"enabled,omitempty"`
	Description *string `json:"description,omitempty"`
	// Mode is "access" or "trunk".
	Mode *string `json:"mode,omitempty"`
	// VLAN is the access VLAN or the native VLAN of a trunk.
	VLAN *int `json:"vlan,omitempty"`
	// TrunkVLANs are the allowed VLANs of a trunk; an empty list allows all.
	TrunkVLANs *[]int `json:"trunkVlans,omitempty"`
}

// PortConfigureOutput is the output of switch.port.configure.
type PortConfigureOutput struct {
	// Port is the port after the change, Before the port before it.
	Port   PortOutput `json:"port"`
	Before PortOutput `json:"before"`
	// Saved: the switch saved the configuration; SaveError says why not.
	Saved     bool           `json:"saved"`
	SaveError string         `json:"saveError,omitempty"`
	NetBox    *netbox.Result `json:"netbox,omitempty"`
}

var (
	specMACFind = action.Spec{
		ID: ActionMACFind, Description: "Finds the switch ports a MAC address was seen on, on all switches the user " +
			"may read or on one switch. Needs switch:<switch>:port/<port>:read for the ports.",
		Input: MACFindInput{}, Output: MACFindOutput{}, Idempotent: true,
	}
	specPortGet = action.Spec{
		ID: ActionPortGet, Description: "Reads the configuration and state of a switch port (link, VLANs, " +
			"neighbors). Needs switch:<switch>:port/<port>:read.",
		Input: PortRef{}, Output: PortOutput{}, Idempotent: true,
	}
	specPortConfigure = action.Spec{
		ID: ActionPortConfigure, Description: "Changes a switch port (enabled, description, mode and VLANs), saves " +
			"the configuration and writes the port to NetBox. The undo restores the changed settings. Needs " +
			"switch:<switch>:port/<port>:write, or operate if only enabled is changed.",
		Input: PortConfigureInput{}, Output: PortConfigureOutput{}, Idempotent: true, Undo: ActionPortConfigure,
	}
)

// ActionSpecs are the actions of the module.
func ActionSpecs() []action.Spec {
	return []action.Spec{specMACFind, specPortGet, specPortConfigure, specVLANCreate, specVLANDelete}
}

// Actions returns the actions bound to the service.
func (s *Service) Actions() []action.Action {
	configure := action.WithUndo(action.Bind(specPortConfigure, s.actionConfigurePort), undoPortConfigure)
	return append([]action.Action{action.Bind(specMACFind, s.actionFindMAC), action.Bind(specPortGet, s.actionGetPort), configure},
		s.vlanActions()...)
}

// visible returns a switch the subject may see.
func (s *Service) visible(subj *rbac.Subject, name string) (*sw, error) {
	x := s.switches[name]
	if x == nil || subj == nil || !subj.Permissions.AllowsAny(Module, name, rbac.ActionRead) {
		return nil, action.Errorf(action.ErrNotFound, "switch %q not found", name)
	}
	return x, nil
}

func (s *Service) actionFindMAC(ctx context.Context, rc action.RunContext, in MACFindInput) (MACFindOutput, error) {
	q := normalizeMAC(in.MAC)
	if len(q) < minMACQuery {
		return MACFindOutput{}, action.Errorf(action.ErrInvalid, "the MAC address needs at least %d hex digits", minMACQuery)
	}
	if in.Switch != "" {
		if _, err := s.visible(rc.Subject, in.Switch); err != nil {
			return MACFindOutput{}, err
		}
	}
	res := s.findMACs(ctx, rc.Subject, q, in.Switch)
	if in.Switch != "" && len(res.Errors) > 0 {
		return MACFindOutput{}, action.Errorf(action.ErrUnavailable, "searching %s failed: %s", in.Switch, res.Errors[0].Error)
	}
	out := MACFindOutput{Query: q, Results: res.Results, Errors: res.Errors}
	// The results start with the access ports.
	if len(res.Results) > 0 && !res.Results[0].Uplink {
		r := res.Results[0]
		out.Found, out.Switch, out.Port, out.VLAN = true, r.Switch, r.Port, r.VLAN
	}
	return out, nil
}

func (s *Service) actionGetPort(ctx context.Context, rc action.RunContext, in PortRef) (PortOutput, error) {
	x, err := s.visible(rc.Subject, in.Switch)
	if err != nil {
		return PortOutput{}, err
	}
	if perm := rbac.P(Module, in.Switch, PortResource(in.Port), rbac.ActionRead); !rc.Subject.Can(perm) {
		return PortOutput{}, &rbac.DeniedError{Permission: perm}
	}
	p, err := x.backend.Port(ctx, in.Port)
	if err != nil {
		return PortOutput{}, actionError(err)
	}
	return portOutput(in.Switch, p), nil
}

func (s *Service) actionConfigurePort(ctx context.Context, rc action.RunContext, in PortConfigureInput) (PortConfigureOutput, error) {
	x, err := s.visible(rc.Subject, in.Switch)
	if err != nil {
		return PortConfigureOutput{}, err
	}
	u := PortUpdate{Enabled: in.Enabled, Description: in.Description, Mode: in.Mode, VLAN: in.VLAN, TrunkVLANs: in.TrunkVLANs}
	if u == (PortUpdate{}) {
		return PortConfigureOutput{}, action.Errorf(action.ErrInvalid, "nothing to change")
	}
	act := rbac.ActionWrite
	if u.onlyEnabled() {
		act = rbac.ActionOperate
	}
	if perm := rbac.P(Module, in.Switch, PortResource(in.Port), act); !rc.Subject.Can(perm) {
		return PortConfigureOutput{}, &rbac.DeniedError{Permission: perm}
	}
	res, err := s.updatePort(ctx, rc.Audit, x, in.Port, u)
	if err != nil {
		return PortConfigureOutput{}, actionError(err)
	}
	return PortConfigureOutput{Port: portOutput(in.Switch, res.Port.Port), Before: portOutput(in.Switch, res.Before),
		Saved: res.Saved, SaveError: res.SaveError, NetBox: res.NetBox}, nil
}

// undoPortConfigure restores the settings the change touched.
func undoPortConfigure(in PortConfigureInput, out PortConfigureOutput) (any, error) {
	b := out.Before
	undo := PortConfigureInput{Switch: in.Switch, Port: in.Port}
	if in.Enabled != nil {
		undo.Enabled = &b.Enabled
	}
	if in.Description != nil {
		undo.Description = &b.Description
	}
	if in.Mode != nil || in.VLAN != nil || in.TrunkVLANs != nil {
		undo.Mode = &b.Mode
		if b.VLAN != 0 {
			undo.VLAN = &b.VLAN
		}
		if b.Mode == aoscx.ModeTrunk {
			trunk := []int{}
			if !b.AllVLANs {
				trunk = append(trunk, b.TrunkVLANs...)
			}
			undo.TrunkVLANs = &trunk
		}
	}
	return undo, nil
}

func portOutput(name string, p aoscx.Port) PortOutput {
	return PortOutput{Switch: name, Port: p, Uplink: p.Uplink()}
}

// actionError gives an error of a switch its action error code.
func actionError(err error) error {
	var (
		invalid invalidPortError
		e       *aoscx.Error
	)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, aoscx.ErrNotFound):
		return action.Errorf(action.ErrNotFound, "port not found")
	case errors.As(err, &invalid):
		return action.Wrap(action.ErrInvalid, err)
	case errors.Is(err, aoscx.ErrUnavailable), errors.Is(err, aoscx.ErrUnauthorized), errors.Is(err, aoscx.ErrSessionLimit):
		return action.Errorf(action.ErrUnavailable, "%s", errorText(err))
	case errors.As(err, &e) && e.Status == http.StatusBadRequest:
		return action.Errorf(action.ErrInvalid, "the switch rejected the change: %s", e.Text)
	}
	return action.Wrap(action.ErrBackend, fmt.Errorf("%s", errorText(err)))
}
