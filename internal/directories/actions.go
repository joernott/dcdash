// SPDX-License-Identifier: GPL-3.0-or-later

package directories

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/directories/ad"
	"github.com/joernott/dcdash/internal/rbac"
)

// Workflow actions of the directories module (task 26.5): groups and their members. They
// write the same audit entries as the directory pages.

// Action IDs.
const (
	ActionGroupCreate  = "directory.group.create"
	ActionGroupDelete  = "directory.group.delete"
	ActionGroupMembers = "directory.group.members"
)

// GroupInput is the input of directory.group.create.
type GroupInput struct {
	Directory string `json:"directory"`
	// OU is the distinguished name of a container dcdash manages.
	OU          string `json:"ou"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Mail        string `json:"mail,omitempty"`
	// Scope is global (default), domainLocal or universal.
	Scope    string `json:"scope,omitempty"`
	Security bool   `json:"security,omitempty"`
}

// GroupRef names a group: the input of directory.group.delete.
type GroupRef struct {
	Directory string `json:"directory"`
	Name      string `json:"name"`
}

// GroupOutput is the output of directory.group.create and directory.group.members.
type GroupOutput struct {
	Directory string   `json:"directory"`
	Name      string   `json:"name"`
	DN        string   `json:"dn"`
	Members   []string `json:"members"`
}

// MembersInput is the input of directory.group.members.
type MembersInput struct {
	Directory string   `json:"directory"`
	Group     string   `json:"group"`
	Add       []string `json:"add,omitempty"`
	Remove    []string `json:"remove,omitempty"`
}

// DeleteOutput is the output of directory.group.delete.
type DeleteOutput struct {
	// Deleted is false if the group didn't exist.
	Deleted bool `json:"deleted"`
}

var (
	specGroupCreate = action.Spec{
		ID: ActionGroupCreate, Description: "Creates a group in a container dcdash manages. Undo: directory.group.delete. " +
			"Needs directory:<directory>:group/<name>:write.",
		Input: GroupInput{}, Output: GroupOutput{}, Undo: ActionGroupDelete,
	}
	specGroupDelete = action.Spec{
		ID: ActionGroupDelete, Description: "Deletes a group; a missing group is no error. Needs " +
			"directory:<directory>:group/<name>:write (admin for protected groups).",
		Input: GroupRef{}, Output: DeleteOutput{}, Idempotent: true,
	}
	specGroupMembers = action.Spec{
		ID: ActionGroupMembers, Description: "Adds members (account names of users, groups or computers) to a group " +
			"and removes others; existing members are no error. Needs directory:<directory>:group/<name>:write.",
		Input: MembersInput{}, Output: GroupOutput{}, Idempotent: true,
	}
)

// ActionSpecs are the actions of the module.
func ActionSpecs() []action.Spec {
	return []action.Spec{specGroupCreate, specGroupDelete, specGroupMembers}
}

// Actions returns the actions bound to the service.
func (s *Service) Actions() []action.Action {
	create := action.WithUndo(action.Bind(specGroupCreate, s.actionCreateGroup), func(_ GroupInput, out GroupOutput) (any, error) {
		return GroupRef{Directory: out.Directory, Name: out.Name}, nil
	})
	return []action.Action{create, action.Bind(specGroupDelete, s.actionDeleteGroup), action.Bind(specGroupMembers, s.actionMembers)}
}

// actionBackend returns the directory if the subject may see it.
func (s *Service) actionBackend(subj *rbac.Subject, name string) (Backend, error) {
	b := s.dirs[name]
	if b == nil || subj == nil || !subj.Permissions.AllowsAny(Module, name, rbac.ActionRead) {
		return nil, action.Errorf(action.ErrNotFound, "directory %q not found", name)
	}
	return b, nil
}

// actionGroup returns a group the subject may change.
func (s *Service) actionGroup(ctx context.Context, subj *rbac.Subject, ref GroupRef) (Backend, ad.Group, error) {
	b, err := s.actionBackend(subj, ref.Directory)
	if err != nil {
		return nil, ad.Group{}, err
	}
	if !subj.Can(perm(b, GroupResource(ref.Name), rbac.ActionRead)) {
		return nil, ad.Group{}, action.Errorf(action.ErrNotFound, "group %q not found", ref.Name)
	}
	g, err := b.Group(ctx, ref.Name)
	if err != nil {
		return nil, ad.Group{}, dirActionError(err)
	}
	if !may(subj, b, GroupResource(g.Name), g.Managed, g.Protected, rbac.ActionWrite) {
		if !g.Managed {
			return nil, ad.Group{}, action.Errorf(action.ErrForbidden, "the group %s is outside the containers dcdash manages", g.Name)
		}
		return nil, ad.Group{}, &rbac.DeniedError{Permission: perm(b, GroupResource(g.Name), rbac.ActionAdmin)}
	}
	return b, g, nil
}

func (s *Service) actionCreateGroup(ctx context.Context, rc action.RunContext, in GroupInput) (GroupOutput, error) {
	b, err := s.actionBackend(rc.Subject, in.Directory)
	if err != nil {
		return GroupOutput{}, err
	}
	if in.Scope == "" {
		in.Scope = ad.ScopeGlobal
	}
	msg := validName(in.Name, 64)
	if msg == "" {
		msg = validText(map[string]string{"description": in.Description, "mail": in.Mail})
	}
	if msg == "" && !slices.Contains(scopes, in.Scope) {
		msg = "scope: global, domainLocal or universal"
	}
	if msg == "" && !b.Config().Managed(in.OU) {
		msg = "ou: not a container dcdash manages"
	}
	if msg != "" {
		return GroupOutput{}, action.Errorf(action.ErrInvalid, "%s", msg)
	}
	if p := perm(b, GroupResource(in.Name), rbac.ActionWrite); !rc.Subject.Can(p) {
		return GroupOutput{}, &rbac.DeniedError{Permission: p}
	}
	tgt := b.Name() + "/" + GroupResource(in.Name)
	details := map[string]any{"ou": in.OU, "scope": in.Scope, "security": in.Security, "description": in.Description}
	g, err := b.CreateGroup(ctx, ad.NewGroup{OU: in.OU, Name: in.Name, Description: in.Description, Mail: in.Mail,
		Scope: in.Scope, Security: in.Security})
	if err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, rc.Audit, AuditGroupCreate, tgt, audit.ResultFailure, details)
		return GroupOutput{}, dirActionError(err)
	}
	s.audit.RecordFor(ctx, rc.Audit, AuditGroupCreate, tgt, audit.ResultSuccess, details)
	return groupOutput(b, g), nil
}

func (s *Service) actionDeleteGroup(ctx context.Context, rc action.RunContext, in GroupRef) (DeleteOutput, error) {
	b, g, err := s.actionGroup(ctx, rc.Subject, in)
	if action.Code(err) == action.ErrNotFound && b == nil && s.dirs[in.Directory] != nil &&
		rc.Subject.Can(rbac.P(Module, in.Directory, GroupResource(in.Name), rbac.ActionRead)) {
		return DeleteOutput{}, nil // the directory is visible: the group is gone
	}
	if err != nil {
		return DeleteOutput{}, err
	}
	tgt := b.Name() + "/" + GroupResource(g.Name)
	details := map[string]any{"dn": g.DN, "members": len(g.Members)}
	if err := b.DeleteGroup(ctx, g.Name); err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, rc.Audit, AuditGroupDelete, tgt, audit.ResultFailure, details)
		return DeleteOutput{}, dirActionError(err)
	}
	s.audit.RecordFor(ctx, rc.Audit, AuditGroupDelete, tgt, audit.ResultSuccess, details)
	return DeleteOutput{Deleted: true}, nil
}

func (s *Service) actionMembers(ctx context.Context, rc action.RunContext, in MembersInput) (GroupOutput, error) {
	if n := len(in.Add) + len(in.Remove); n == 0 || n > maxMembersChange {
		return GroupOutput{}, action.Errorf(action.ErrInvalid, "add or remove 1 to %d members", maxMembersChange)
	}
	for _, n := range slices.Concat(in.Add, in.Remove) {
		if validName(n, 64) != "" {
			return GroupOutput{}, action.Errorf(action.ErrInvalid, "invalid account name: %s", n)
		}
	}
	b, g, err := s.actionGroup(ctx, rc.Subject, GroupRef{Directory: in.Directory, Name: in.Group})
	if err != nil {
		return GroupOutput{}, err
	}
	// Existing members to add and missing ones to remove are left out.
	add := slices.DeleteFunc(slices.Clone(in.Add), func(n string) bool { return hasMember(g, n) })
	remove := slices.DeleteFunc(slices.Clone(in.Remove), func(n string) bool { return !hasMember(g, n) })
	if len(add)+len(remove) == 0 {
		return groupOutput(b, g), nil
	}
	tgt := b.Name() + "/" + GroupResource(g.Name)
	details := map[string]any{"add": add, "remove": remove}
	if err := b.SetMembers(ctx, g.Name, add, remove); err != nil {
		details["error"] = err.Error()
		s.audit.RecordFor(ctx, rc.Audit, AuditGroupMembers, tgt, audit.ResultFailure, details)
		return GroupOutput{}, dirActionError(err)
	}
	s.audit.RecordFor(ctx, rc.Audit, AuditGroupMembers, tgt, audit.ResultSuccess, details)
	g, err = b.Group(ctx, g.Name)
	if err != nil {
		return GroupOutput{}, dirActionError(err)
	}
	return groupOutput(b, g), nil
}

func groupOutput(b Backend, g ad.Group) GroupOutput {
	members := []string{}
	for _, m := range g.Members {
		members = append(members, m.Name)
	}
	return GroupOutput{Directory: b.Name(), Name: g.Name, DN: g.DN, Members: members}
}

func hasMember(g ad.Group, name string) bool {
	return slices.ContainsFunc(g.Members, func(m ad.Member) bool { return strings.EqualFold(m.Name, name) })
}

// dirActionError gives an error of a directory its action error code.
func dirActionError(err error) error {
	var e *ad.Error
	msg := err.Error()
	if errors.As(err, &e) && e.Message != "" {
		msg = e.Message
	}
	switch {
	case errors.Is(err, ad.ErrNotFound):
		return action.Errorf(action.ErrNotFound, "not found in the directory")
	case errors.Is(err, ad.ErrExists):
		return action.Errorf(action.ErrConflict, "already exists: %s", msg)
	case errors.Is(err, ad.ErrForbidden):
		return action.Errorf(action.ErrForbidden, "%s", msg)
	case errors.Is(err, ad.ErrInvalid), errors.Is(err, ad.ErrPolicy):
		return action.Errorf(action.ErrInvalid, "%s", msg)
	}
	return action.Wrap(action.ErrUnavailable, err)
}
