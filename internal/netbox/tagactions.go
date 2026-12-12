// SPDX-License-Identifier: GPL-3.0-or-later

package netbox

import (
	"context"
	"regexp"
	"slices"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/rbac"
)

// Workflow actions for NetBox tags (task 26.5).

// Action IDs; they are also the audit actions.
const (
	ActionTagCreate = "netbox.tag.create"
	ActionTagDelete = "netbox.tag.delete"
)

// TagInput is the input of netbox.tag.create.
type TagInput struct {
	Slug string `json:"slug"`
	// Name defaults to the slug.
	Name string `json:"name,omitempty"`
	// Color is six hex digits, default 9e9e9e.
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
}

// TagRef names a tag: the input of netbox.tag.delete.
type TagRef struct {
	Slug string `json:"slug"`
}

// TagOutput is the output of both actions.
type TagOutput struct {
	Slug string `json:"slug"`
	ID   int64  `json:"id,omitempty"`
	// Changed is false if the tag existed already (create) or didn't exist (delete).
	Changed bool `json:"changed"`
}

var (
	tagSlugPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,99}$`)
	tagColorPattern = regexp.MustCompile(`^[0-9a-f]{6}$`)

	specTagCreate = action.Spec{
		ID: ActionTagCreate, Description: "Creates a tag in NetBox; an existing tag with the slug is no error and is " +
			"left unchanged. Undo: netbox.tag.delete (only if the tag was created). Needs netbox:<netbox>:sync:write " +
			"and the write-back (netbox.write_back).",
		Input: TagInput{}, Output: TagOutput{}, Idempotent: true, Undo: ActionTagDelete,
	}
	specTagDelete = action.Spec{
		ID: ActionTagDelete, Description: "Deletes a tag from NetBox; a missing tag is no error. The dcdash tag " +
			"(netbox.tag) can't be deleted. Needs netbox:<netbox>:sync:write and the write-back.",
		Input: TagRef{}, Output: TagOutput{}, Idempotent: true,
	}
)

// tagActions are the tag actions bound to the service.
func (s *Service) tagActions() []action.Action {
	create := action.WithUndo(action.Bind(specTagCreate, s.actionCreateTag), func(_ TagInput, out TagOutput) (any, error) {
		if !out.Changed {
			return nil, action.ErrNothingToUndo
		}
		return TagRef{Slug: out.Slug}, nil
	})
	return []action.Action{create, action.Bind(specTagDelete, s.actionDeleteTag)}
}

// tagAllowed checks the permission, the write-back and the slug of a tag action.
func (s *Service) tagAllowed(subj *rbac.Subject, slug string) error {
	if subj == nil || !subj.Permissions.AllowsAny(Module, s.cfg.Name, rbac.ActionRead) {
		return action.Errorf(action.ErrNotFound, "NetBox %s not found", s.cfg.Name)
	}
	if p := s.syncPermission(rbac.ActionWrite); !subj.Can(p) {
		return &rbac.DeniedError{Permission: p}
	}
	if !s.cfg.WriteBack {
		return action.Errorf(action.ErrInvalid, "the write-back to NetBox is off (netbox.write_back)")
	}
	if !tagSlugPattern.MatchString(slug) {
		return action.Errorf(action.ErrInvalid, "slug: lower-case letters, digits, '-' and '_', at most 100")
	}
	if slug == s.cfg.Tag {
		return action.Errorf(action.ErrInvalid, "slug: %s is the tag of dcdash (netbox.tag)", slug)
	}
	return nil
}

func (s *Service) findTag(ctx context.Context, slug string) (TagObject, bool, error) {
	tags, err := s.client.Tags(ctx)
	if err != nil {
		return TagObject{}, false, action.Wrap(action.ErrUnavailable, err)
	}
	i := slices.IndexFunc(tags, func(t TagObject) bool { return t.Slug == slug })
	if i < 0 {
		return TagObject{}, false, nil
	}
	return tags[i], true, nil
}

func (s *Service) actionCreateTag(ctx context.Context, rc action.RunContext, in TagInput) (TagOutput, error) {
	if err := s.tagAllowed(rc.Subject, in.Slug); err != nil {
		return TagOutput{}, err
	}
	if in.Name == "" {
		in.Name = in.Slug
	}
	if in.Color == "" {
		in.Color = "9e9e9e"
	}
	if !tagColorPattern.MatchString(in.Color) || len(in.Name) > 100 || len(in.Description) > 200 {
		return TagOutput{}, action.Errorf(action.ErrInvalid, "color: six lower-case hex digits; name at most 100, description at most 200 characters")
	}
	cur, ok, err := s.findTag(ctx, in.Slug)
	if err != nil {
		return TagOutput{}, err
	}
	if ok {
		return TagOutput{Slug: in.Slug, ID: cur.ID}, nil
	}
	details := map[string]any{"name": in.Name, "color": in.Color, "description": in.Description}
	var created TagObject
	err = s.client.Create(ctx, pathTags, map[string]any{"slug": in.Slug, "name": in.Name, "color": in.Color,
		"description": in.Description}, &created)
	result := audit.ResultSuccess
	if err != nil {
		result, details["error"] = audit.ResultFailure, err.Error()
	}
	s.audit.RecordFor(ctx, rc.Audit, ActionTagCreate, s.cfg.Name+"/tag/"+in.Slug, result, details)
	if err != nil {
		return TagOutput{}, action.Wrap(action.ErrBackend, err)
	}
	return TagOutput{Slug: in.Slug, ID: created.ID, Changed: true}, nil
}

func (s *Service) actionDeleteTag(ctx context.Context, rc action.RunContext, in TagRef) (TagOutput, error) {
	if err := s.tagAllowed(rc.Subject, in.Slug); err != nil {
		return TagOutput{}, err
	}
	cur, ok, err := s.findTag(ctx, in.Slug)
	if err != nil || !ok {
		return TagOutput{Slug: in.Slug}, err
	}
	details := map[string]any{"name": cur.Name}
	err = s.client.Delete(ctx, pathTags, cur.ID, "")
	result := audit.ResultSuccess
	if err != nil {
		result, details["error"] = audit.ResultFailure, err.Error()
	}
	s.audit.RecordFor(ctx, rc.Audit, ActionTagDelete, s.cfg.Name+"/tag/"+in.Slug, result, details)
	if err != nil {
		return TagOutput{}, action.Wrap(action.ErrBackend, err)
	}
	return TagOutput{Slug: in.Slug, ID: cur.ID, Changed: true}, nil
}
