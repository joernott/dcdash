// SPDX-License-Identifier: GPL-3.0-or-later

package directories

import (
	"context"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that directories offer (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{
		{Name: "directories", Description: "Directories (Active Directory domains)"},
		{Name: "directory.groups", Params: []string{"directory"}, Description: "Groups of a directory (sAMAccountName)"},
	}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	specs := FormSourceSpecs()
	return []formsource.Source{
		formsource.Bind(specs, "directories", s.sourceDirectories),
		formsource.Bind(specs, "directory.groups", s.sourceGroups),
	}
}

func (s *Service) sourceDirectories(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	var out []formsource.Option
	for _, n := range s.order {
		if subj.Permissions.AllowsAny(Module, n, rbac.ActionRead) {
			out = append(out, formsource.Option{Value: n, Label: n})
		}
	}
	return out, nil
}

func (s *Service) sourceGroups(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]formsource.Option, error) {
	b := s.dirs[params["directory"]]
	if b == nil || !subj.Permissions.AllowsAny(Module, b.Name(), rbac.ActionRead) {
		return nil, nil
	}
	groups, _, err := b.Groups(ctx, "", formsource.MaxOptions)
	if err != nil {
		return nil, err
	}
	var out []formsource.Option
	for _, g := range groups {
		if !subj.Can(perm(b, GroupResource(g.Name), rbac.ActionRead)) {
			continue
		}
		label := g.Name
		if g.Description != "" {
			label += " (" + g.Description + ")"
		}
		out = append(out, formsource.Option{Value: g.Name, Label: label})
	}
	return out, nil
}
