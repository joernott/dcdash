// SPDX-License-Identifier: GPL-3.0-or-later

package switches

import (
	"context"
	"slices"
	"strings"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/switches/aoscx"
)

// Workflow actions for the VLANs of a switch (task 26.5). They write the same audit entries
// as the switch page, save the configuration and write the VLAN to NetBox.

// Action IDs.
const (
	ActionVLANCreate = "switch.vlan.create"
	ActionVLANDelete = "switch.vlan.delete"
)

// VLANInput is the input of switch.vlan.create.
type VLANInput struct {
	Switch string `json:"switch"`
	ID     int    `json:"id"`
	Name   string `json:"name"`
}

// VLANRef names a VLAN: the input of switch.vlan.delete.
type VLANRef struct {
	Switch string `json:"switch"`
	ID     int    `json:"id"`
}

// VLANOutput is the output of both actions.
type VLANOutput struct {
	Switch string `json:"switch"`
	ID     int    `json:"id"`
	Name   string `json:"name"`
	// Changed is false if the VLAN existed already with that name (create) or didn't exist
	// (delete).
	Changed bool `json:"changed"`
	ChangeResult
}

var (
	specVLANCreate = action.Spec{
		ID: ActionVLANCreate, Description: "Creates a VLAN on a switch; a VLAN with the ID and name is no error, " +
			"another name is a conflict. Saves the configuration and writes the VLAN to NetBox. Undo: " +
			"switch.vlan.delete. Needs switch:<switch>:vlan/<id>:write.",
		Input: VLANInput{}, Output: VLANOutput{}, Idempotent: true, Undo: ActionVLANDelete,
	}
	specVLANDelete = action.Spec{
		ID: ActionVLANDelete, Description: "Deletes a VLAN that no port uses; a missing VLAN is no error. Saves " +
			"the configuration and updates NetBox. Needs switch:<switch>:vlan/<id>:write.",
		Input: VLANRef{}, Output: VLANOutput{}, Idempotent: true,
	}
)

// vlanActions are the VLAN actions bound to the service.
func (s *Service) vlanActions() []action.Action {
	create := action.WithUndo(action.Bind(specVLANCreate, s.actionCreateVLAN), func(_ VLANInput, out VLANOutput) (any, error) {
		if !out.Changed {
			return nil, action.ErrNothingToUndo
		}
		return VLANRef{Switch: out.Switch, ID: out.ID}, nil
	})
	return []action.Action{create, action.Bind(specVLANDelete, s.actionDeleteVLAN)}
}

// vlanSwitch returns the switch of a VLAN action if the subject may change the VLAN.
func (s *Service) vlanSwitch(subj *rbac.Subject, name string, id int) (*sw, error) {
	x, err := s.visible(subj, name)
	if err != nil {
		return nil, err
	}
	if id < 2 || id > 4094 {
		return nil, action.Errorf(action.ErrInvalid, "the VLAN ID must be between 2 and 4094")
	}
	if p := rbac.P(Module, name, VLANResource(id), rbac.ActionWrite); !subj.Can(p) {
		return nil, &rbac.DeniedError{Permission: p}
	}
	return x, nil
}

func (s *Service) actionCreateVLAN(ctx context.Context, rc action.RunContext, in VLANInput) (VLANOutput, error) {
	x, err := s.vlanSwitch(rc.Subject, in.Switch, in.ID)
	if err != nil {
		return VLANOutput{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if msg := validateVLANName(in.Name); msg != "" {
		return VLANOutput{}, action.Errorf(action.ErrInvalid, "%s", msg)
	}
	x.writeMu.Lock()
	defer x.writeMu.Unlock()
	vlans, err := x.backend.VLANs(ctx)
	if err != nil {
		return VLANOutput{}, actionError(err)
	}
	out := VLANOutput{Switch: in.Switch, ID: in.ID, Name: in.Name}
	if i := slices.IndexFunc(vlans, func(v aoscx.VLAN) bool { return v.ID == in.ID }); i >= 0 {
		if vlans[i].Name != in.Name {
			return VLANOutput{}, action.Errorf(action.ErrConflict, "VLAN %d exists on %s with the name %q", in.ID, in.Switch, vlans[i].Name)
		}
		return out, nil
	}
	tgt := in.Switch + "/" + VLANResource(in.ID)
	details := map[string]any{"id": in.ID, "name": in.Name}
	if err := x.backend.CreateVLAN(ctx, in.ID, in.Name); err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, rc.Audit, AuditVLANCreate, tgt, audit.ResultFailure, details)
		return VLANOutput{}, actionError(err)
	}
	out.Changed, out.ChangeResult = true, s.save(ctx, x, details)
	out.NetBox = s.netboxVLAN(ctx, rc.Audit, x, in.ID, in.Name, false)
	s.audit.RecordFor(ctx, rc.Audit, AuditVLANCreate, tgt, audit.ResultSuccess, withNetBox(details, out.NetBox))
	return out, nil
}

func (s *Service) actionDeleteVLAN(ctx context.Context, rc action.RunContext, in VLANRef) (VLANOutput, error) {
	x, err := s.vlanSwitch(rc.Subject, in.Switch, in.ID)
	if err != nil {
		return VLANOutput{}, err
	}
	x.writeMu.Lock()
	defer x.writeMu.Unlock()
	vlans, err := x.backend.VLANs(ctx)
	if err != nil {
		return VLANOutput{}, actionError(err)
	}
	out := VLANOutput{Switch: in.Switch, ID: in.ID}
	i := slices.IndexFunc(vlans, func(v aoscx.VLAN) bool { return v.ID == in.ID })
	if i < 0 {
		return out, nil
	}
	out.Name = vlans[i].Name
	ports, err := x.backend.Ports(ctx)
	if err != nil {
		return VLANOutput{}, actionError(err)
	}
	if u := usage(in.ID, ports); len(u) > 0 {
		return VLANOutput{}, action.Errorf(action.ErrConflict, "the VLAN is used by %s", strings.Join(u, ", "))
	}
	tgt := in.Switch + "/" + VLANResource(in.ID)
	details := map[string]any{"id": in.ID, "name": out.Name}
	if err := x.backend.DeleteVLAN(ctx, in.ID); err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, rc.Audit, AuditVLANDelete, tgt, audit.ResultFailure, details)
		return VLANOutput{}, actionError(err)
	}
	out.Changed, out.ChangeResult = true, s.save(ctx, x, details)
	out.NetBox = s.netboxVLAN(ctx, rc.Audit, x, in.ID, out.Name, true)
	s.audit.RecordFor(ctx, rc.Audit, AuditVLANDelete, tgt, audit.ResultSuccess, withNetBox(details, out.NetBox))
	return out, nil
}
