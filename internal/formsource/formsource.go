// SPDX-License-Identifier: GPL-3.0-or-later

// Package formsource holds the data sources of forms (ADR 0012): the options of selections
// that come from the systems dcdash manages, with the permissions of the user who sees the
// form. Each module offers its sources; a form names them as items: {source: <name>}.
package formsource

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/rs/zerolog/hlog"

	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
)

// MaxOptions limits the options of one source; more are cut off.
const MaxOptions = 2000

// Errors of the registry.
var (
	ErrUnknown = errors.New("unknown data source")
	// ErrParams means that a parameter of the source is missing or unknown.
	ErrParams = errors.New("invalid parameters")
)

// Option is an option of a selection.
type Option struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

// Spec describes a data source: its name (<objects> or <module>.<objects>, e.g. switches or
// switch.ports), the parameters it needs (other fields of the form) and what it returns.
type Spec struct {
	Name        string   `json:"name"`
	Params      []string `json:"params,omitempty"`
	Description string   `json:"description"`
}

// Loader returns the options of a source that the subject may see. The parameters are
// those of the spec, all set.
type Loader func(ctx context.Context, subj *rbac.Subject, params map[string]string) ([]Option, error)

// Source is a data source with its loader.
type Source struct {
	Spec
	Load Loader
}

// Bind gives the spec of the given name its loader; it panics if specs has no such name,
// so that a module's sources and their specs can't drift apart.
func Bind(specs []Spec, name string, load Loader) Source {
	i := slices.IndexFunc(specs, func(s Spec) bool { return s.Name == name })
	if i < 0 {
		panic("formsource: no spec " + name)
	}
	return Source{Spec: specs[i], Load: load}
}

// Registry holds the sources of the configured modules.
type Registry struct {
	sources map[string]Source
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{sources: map[string]Source{}} }

// Register adds sources; a name used twice panics.
func (r *Registry) Register(sources ...Source) {
	for _, s := range sources {
		if _, dup := r.sources[s.Name]; dup {
			panic("formsource: " + s.Name + " registered twice")
		}
		r.sources[s.Name] = s
	}
}

// Specs returns the specs of the registered sources, sorted by name.
func (r *Registry) Specs() []Spec {
	out := make([]Spec, 0, len(r.sources))
	for _, s := range r.sources {
		out = append(out, s.Spec)
	}
	SortSpecs(out)
	return out
}

// SortSpecs sorts specs by name.
func SortSpecs(specs []Spec) {
	slices.SortFunc(specs, func(a, b Spec) int { return cmp.Compare(a.Name, b.Name) })
}

// CheckParams checks that params are exactly the parameters of the spec.
func (s Spec) CheckParams(params []string) error {
	want, got := slices.Clone(s.Params), slices.Clone(params)
	sort.Strings(want)
	sort.Strings(got)
	if !slices.Equal(want, got) {
		if len(want) == 0 {
			return fmt.Errorf("%s has no parameters", s.Name)
		}
		return fmt.Errorf("%s needs the parameters %s", s.Name, strings.Join(want, ", "))
	}
	return nil
}

// Options loads the options of a source for the subject. Missing parameters are ErrParams;
// empty ones give no options (the field they come from isn't filled in yet).
func (r *Registry) Options(ctx context.Context, subj *rbac.Subject, name string, params map[string]string) ([]Option, error) {
	s, ok := r.sources[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknown, name)
	}
	args := map[string]string{}
	for _, p := range s.Params {
		v, ok := params[p]
		if !ok {
			return nil, fmt.Errorf("%w: %s needs %s", ErrParams, name, p)
		}
		if v == "" {
			return []Option{}, nil
		}
		args[p] = v
	}
	for p := range params {
		if !slices.Contains(s.Params, p) {
			return nil, fmt.Errorf("%w: %s has no parameter %s", ErrParams, name, p)
		}
	}
	opts, err := s.Load(ctx, subj, args)
	if err != nil {
		return nil, err
	}
	if opts == nil {
		opts = []Option{}
	}
	if len(opts) > MaxOptions {
		opts = opts[:MaxOptions]
	}
	return opts, nil
}

// Values returns the values of the options (workflow.FormSources): the server checks a
// submitted value against them.
func (r *Registry) Values(ctx context.Context, subj *rbac.Subject, name string, params map[string]string) ([]any, error) {
	opts, err := r.Options(ctx, subj, name, params)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(opts))
	for i, o := range opts {
		out[i] = o.Value
	}
	return out, nil
}

// RegisterRoutes adds the route GET /api/v1/form-sources/{source}: the options of a source for
// the user, with the parameters in the query.
func (r *Registry) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/form-sources/{source}", r.handle)
}

func (r *Registry) handle(w http.ResponseWriter, req *http.Request) {
	subj := auth.SubjectFromContext(req.Context())
	if subj == nil {
		httpx.WriteError(w, http.StatusUnauthorized, "not_authenticated", "not logged in")
		return
	}
	params := map[string]string{}
	for k, v := range req.URL.Query() {
		if len(v) > 0 {
			params[k] = v[0]
		}
	}
	opts, err := r.Options(req.Context(), subj, req.PathValue("source"), params)
	switch {
	case errors.Is(err, ErrUnknown):
		httpx.WriteError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrParams):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case err != nil:
		hlog.FromRequest(req).Warn().Err(err).Str("source", req.PathValue("source")).Msg("form data source failed")
		httpx.WriteError(w, http.StatusBadGateway, "upstream_error", err.Error())
	default:
		httpx.WriteJSON(w, http.StatusOK, opts)
	}
}
