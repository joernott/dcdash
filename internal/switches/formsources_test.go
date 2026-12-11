// SPDX-License-Identifier: GPL-3.0-or-later

package switches_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

func TestFormSources(t *testing.T) {
	e := newAPIEnv(t)
	r := formsource.NewRegistry()
	r.Register(e.svc.FormSources()...)
	for _, c := range []struct {
		user, source string
		params       map[string]string
		want         []any
	}{
		{"ports", "switches", nil, []any{"sw1", "sw2"}},
		{"viewer", "switches", nil, []any{"sw1"}},
		{"other", "switches", nil, []any{}},
		{"ports", "switch.ports", map[string]string{"switch": "sw1"}, []any{"1/1/1", "1/1/3"}},
		{"other", "switch.ports", map[string]string{"switch": "sw1"}, []any{}},
		{"admin", "switch.ports", map[string]string{"switch": "nope"}, []any{}},
	} {
		set, _ := rbac.ParseSet(testUsers[c.user])
		got, err := r.Values(context.Background(), &rbac.Subject{Username: c.user, Permissions: set}, c.source, c.params)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s %v: %v, %v, want %v", c.user, c.source, c.params, got, err, c.want)
		}
	}
}
