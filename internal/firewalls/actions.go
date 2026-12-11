// SPDX-License-Identifier: GPL-3.0-or-later

package firewalls

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/firewalls/opnsense"
	"github.com/joernott/dcdash/internal/rbac"
)

// Workflow actions of the firewalls module (task 24.5.6). They add entries to and remove
// entries from an existing alias; both write the audit action firewall.alias.update.

// Action IDs.
const (
	ActionAliasAdd    = "firewall.alias.add"
	ActionAliasRemove = "firewall.alias.remove"
)

// AliasEntries is the input of firewall.alias.add and firewall.alias.remove.
type AliasEntries struct {
	Firewall string `json:"firewall"`
	Alias    string `json:"alias"`
	// Entries are addresses, networks, ports, ... depending on the type of the alias.
	Entries []string `json:"entries"`
}

// AliasChange is the output of both actions.
type AliasChange struct {
	Firewall string `json:"firewall"`
	Alias    string `json:"alias"`
	// Changed are the entries that were added or removed; entries the alias already had
	// (or didn't have) are left out.
	Changed []string `json:"changed"`
	// Content are the entries of the alias after the change.
	Content []string `json:"content"`
}

var (
	specAliasAdd = action.Spec{
		ID: ActionAliasAdd, Description: "Adds entries (addresses, networks, ...) to an existing firewall alias and " +
			"applies the aliases. The undo removes the entries the alias didn't have. Needs firewall:<firewall>:alias/<alias>:write.",
		Input: AliasEntries{}, Output: AliasChange{}, Idempotent: true, Undo: ActionAliasRemove,
	}
	specAliasRemove = action.Spec{
		ID: ActionAliasRemove, Description: "Removes entries from an existing firewall alias and applies the aliases; " +
			"entries it doesn't have are no error. Needs firewall:<firewall>:alias/<alias>:write.",
		Input: AliasEntries{}, Output: AliasChange{}, Idempotent: true,
	}
)

// ActionSpecs are the actions of the module.
func ActionSpecs() []action.Spec { return []action.Spec{specAliasAdd, specAliasRemove} }

// Actions returns the actions bound to the service.
func (s *Service) Actions() []action.Action {
	add := action.WithUndo(action.Bind(specAliasAdd, func(ctx context.Context, rc action.RunContext, in AliasEntries) (AliasChange, error) {
		return s.changeAliasEntries(ctx, rc, in, true)
	}), func(in AliasEntries, out AliasChange) (any, error) {
		return AliasEntries{Firewall: in.Firewall, Alias: in.Alias, Entries: out.Changed}, nil
	})
	remove := action.Bind(specAliasRemove, func(ctx context.Context, rc action.RunContext, in AliasEntries) (AliasChange, error) {
		return s.changeAliasEntries(ctx, rc, in, false)
	})
	return []action.Action{add, remove}
}

// changeAliasEntries adds entries to an alias or removes them.
func (s *Service) changeAliasEntries(ctx context.Context, rc action.RunContext, in AliasEntries, add bool) (AliasChange, error) {
	x := s.firewalls[in.Firewall]
	if x == nil || rc.Subject == nil || !rc.Subject.Permissions.AllowsAny(Module, in.Firewall, rbac.ActionRead) {
		return AliasChange{}, action.Errorf(action.ErrNotFound, "firewall %q not found", in.Firewall)
	}
	entries := make([]string, 0, len(in.Entries))
	for _, e := range in.Entries {
		if e = canonicalEntry(e); e != "" && !slices.Contains(entries, e) {
			entries = append(entries, e)
		}
	}
	if perm := perm(x, AliasResource(in.Alias), rbac.ActionWrite); !rc.Subject.Can(perm) {
		return AliasChange{}, &rbac.DeniedError{Permission: perm}
	}
	x.writeMu.Lock()
	defer x.writeMu.Unlock()
	aliases, err := x.backend.Aliases(ctx)
	if err != nil {
		return AliasChange{}, actionError(err)
	}
	i := slices.IndexFunc(aliases, func(a opnsense.Alias) bool { return a.Name == in.Alias })
	if i < 0 {
		return AliasChange{}, action.Errorf(action.ErrNotFound, "alias %q not found", in.Alias)
	}
	old := aliases[i]
	if !slices.Contains(opnsense.AliasTypes, old.Type) {
		return AliasChange{}, action.Errorf(action.ErrInvalid, "aliases of type %s are changed in OPNsense", old.Type)
	}
	out := AliasChange{Firewall: in.Firewall, Alias: in.Alias, Changed: []string{}}
	has := func(e string) bool {
		return slices.ContainsFunc(old.Content, func(c string) bool { return canonicalEntry(c) == e })
	}
	content := slices.Clone(old.Content)
	for _, e := range entries {
		switch {
		case add && !has(e):
			content = append(content, e)
			out.Changed = append(out.Changed, e)
		case !add && has(e):
			content = slices.DeleteFunc(content, func(c string) bool { return canonicalEntry(c) == e })
			out.Changed = append(out.Changed, e)
		}
	}
	if len(out.Changed) == 0 {
		out.Content = old.Content
		return out, nil
	}
	req := AliasRequest{Name: old.Name, Type: old.Type, Enabled: old.Enabled, Content: content, Description: old.Description}
	if msg := req.normalize(); msg != "" {
		return AliasChange{}, action.Errorf(action.ErrInvalid, "%s", msg)
	}
	if err := s.updateAlias(ctx, rc.Audit, x, old, req); err != nil {
		return AliasChange{}, actionError(err)
	}
	out.Content = req.Content
	return out, nil
}

// canonicalEntry trims an entry and writes addresses and networks in their canonical
// form, so that 2001:DB8::1 and 2001:db8::1 are the same entry.
func canonicalEntry(e string) string {
	e = strings.TrimSpace(e)
	if a, err := netip.ParseAddr(e); err == nil {
		return a.String()
	}
	if p, err := netip.ParsePrefix(e); err == nil {
		return p.String()
	}
	return e
}

// actionError gives an error of a firewall its action error code.
func actionError(err error) error {
	var (
		ve *opnsense.ValidationError
		e  *opnsense.Error
	)
	switch {
	case errors.As(err, &ve):
		return action.Errorf(action.ErrInvalid, "the firewall rejected the change: %s", errorText(err))
	case errors.Is(err, opnsense.ErrUnavailable), errors.Is(err, opnsense.ErrUnauthorized):
		return action.Errorf(action.ErrUnavailable, "%s", errorText(err))
	case errors.Is(err, opnsense.ErrNotFound):
		return action.Errorf(action.ErrNotFound, "not found on the firewall")
	case errors.As(err, &e) && e.Status == http.StatusInternalServerError:
		return action.Errorf(action.ErrInvalid, "the firewall refused the change: %s", errorText(err))
	}
	return action.Errorf(action.ErrBackend, "%s", errorText(err))
}
