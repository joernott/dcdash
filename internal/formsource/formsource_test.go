// SPDX-License-Identifier: GPL-3.0-or-later

package formsource

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/rbac"
)

var testSpecs = []Spec{
	{Name: "things", Description: "Things"},
	{Name: "thing.parts", Params: []string{"thing"}, Description: "Parts of a thing"},
	{Name: "broken", Description: "Fails"},
	{Name: "many", Description: "Too many"},
}

func testRegistry() *Registry {
	r := NewRegistry()
	r.Register(
		Bind(testSpecs, "things", func(_ context.Context, subj *rbac.Subject, _ map[string]string) ([]Option, error) {
			if subj.Username == "nobody" {
				return nil, nil
			}
			return []Option{{Value: "a", Label: "A"}, {Value: 2, Label: "Two"}}, nil
		}),
		Bind(testSpecs, "thing.parts", func(_ context.Context, _ *rbac.Subject, p map[string]string) ([]Option, error) {
			return []Option{{Value: p["thing"] + "/1", Label: "1"}}, nil
		}),
		Bind(testSpecs, "broken", func(context.Context, *rbac.Subject, map[string]string) ([]Option, error) {
			return nil, errors.New("backend down")
		}),
		Bind(testSpecs, "many", func(context.Context, *rbac.Subject, map[string]string) ([]Option, error) {
			return make([]Option, MaxOptions+5), nil
		}),
	)
	return r
}

func TestBindUnknownPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	Bind(testSpecs, "nope", nil)
}

func TestRegisterTwicePanics(t *testing.T) {
	r := testRegistry()
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	r.Register(Bind(testSpecs, "things", nil))
}

func TestSpecs(t *testing.T) {
	var names []string
	for _, s := range testRegistry().Specs() {
		names = append(names, s.Name)
	}
	if want := []string{"broken", "many", "thing.parts", "things"}; !reflect.DeepEqual(names, want) {
		t.Errorf("specs %v, want %v", names, want)
	}
}

func TestCheckParams(t *testing.T) {
	s := testSpecs[1]
	if err := s.CheckParams([]string{"thing"}); err != nil {
		t.Error(err)
	}
	if err := s.CheckParams(nil); err == nil || err.Error() != "thing.parts needs the parameters thing" {
		t.Errorf("missing: %v", err)
	}
	if err := testSpecs[0].CheckParams([]string{"x"}); err == nil || err.Error() != "things has no parameters" {
		t.Errorf("extra: %v", err)
	}
}

func TestOptions(t *testing.T) {
	r, ctx, subj := testRegistry(), context.Background(), &rbac.Subject{Username: "alice"}
	vals, err := r.Values(ctx, subj, "things", nil)
	if err != nil || !reflect.DeepEqual(vals, []any{"a", 2}) {
		t.Errorf("values %v, %v", vals, err)
	}
	opts, err := r.Options(ctx, subj, "thing.parts", map[string]string{"thing": "x"})
	if err != nil || len(opts) != 1 || opts[0].Value != "x/1" {
		t.Errorf("parts %v, %v", opts, err)
	}
	opts, err = r.Options(ctx, subj, "thing.parts", map[string]string{"thing": ""})
	if err != nil || opts == nil || len(opts) != 0 {
		t.Errorf("empty param: %#v, %v", opts, err)
	}
	opts, err = r.Options(ctx, &rbac.Subject{Username: "nobody"}, "things", nil)
	if err != nil || opts == nil || len(opts) != 0 {
		t.Errorf("none: %#v, %v", opts, err)
	}
	if opts, _ := r.Options(ctx, subj, "many", nil); len(opts) != MaxOptions {
		t.Errorf("many: %d options", len(opts))
	}
	for _, c := range []struct {
		name   string
		params map[string]string
		want   error
	}{
		{"nope", nil, ErrUnknown},
		{"thing.parts", nil, ErrParams},
		{"things", map[string]string{"x": "1"}, ErrParams},
	} {
		if _, err := r.Options(ctx, subj, c.name, c.params); !errors.Is(err, c.want) {
			t.Errorf("%s %v: %v, want %v", c.name, c.params, err, c.want)
		}
	}
}

func TestHandle(t *testing.T) {
	mux := http.NewServeMux()
	testRegistry().RegisterRoutes(mux)
	for _, c := range []struct {
		url   string
		login bool
		code  int
		body  string
	}{
		{"/api/v1/form-sources/things", true, http.StatusOK, `[{"value":"a","label":"A"},{"value":2,"label":"Two"}]`},
		{"/api/v1/form-sources/thing.parts?thing=x", true, http.StatusOK, `[{"value":"x/1","label":"1"}]`},
		{"/api/v1/form-sources/thing.parts?thing=", true, http.StatusOK, `[]`},
		{"/api/v1/form-sources/thing.parts", true, http.StatusBadRequest, ""},
		{"/api/v1/form-sources/nope", true, http.StatusNotFound, ""},
		{"/api/v1/form-sources/broken", true, http.StatusBadGateway, ""},
		{"/api/v1/form-sources/things", false, http.StatusUnauthorized, ""},
	} {
		req := httptest.NewRequest(http.MethodGet, c.url, nil)
		if c.login {
			req = req.WithContext(auth.WithSubject(req.Context(), &rbac.Subject{Username: "alice"}))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != c.code {
			t.Errorf("%s: status %d, want %d (%s)", c.url, rec.Code, c.code, rec.Body)
			continue
		}
		if c.body != "" {
			var got, want any
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			_ = json.Unmarshal([]byte(c.body), &want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: body %s, want %s", c.url, rec.Body, c.body)
			}
		}
	}
}
