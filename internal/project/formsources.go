// SPDX-License-Identifier: GPL-3.0-or-later

package project

import (
	"context"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

// FormSourceSpecs are the data sources of forms that projects offer (task 25.5).
func FormSourceSpecs() []formsource.Spec {
	return []formsource.Spec{{Name: "projects", Description: "Projects (value: the name, which is also the tag)"}}
}

// FormSources returns the data sources of forms with their loaders.
func (s *Service) FormSources() []formsource.Source {
	return []formsource.Source{formsource.Bind(FormSourceSpecs(), "projects", s.sourceProjects)}
}

func (s *Service) sourceProjects(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]formsource.Option, error) {
	var out []formsource.Option
	for _, p := range s.Projects() {
		if !subj.Can(permission(p.Name, rbac.ActionRead)) {
			continue
		}
		label := p.Title
		if label == "" {
			label = p.Name
		}
		out = append(out, formsource.Option{Value: p.Name, Label: label})
	}
	return out, nil
}
