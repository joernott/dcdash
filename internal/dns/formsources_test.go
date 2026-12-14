// SPDX-License-Identifier: GPL-3.0-or-later

package dns_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/joernott/dcdash/internal/dns"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

func TestFormSources(t *testing.T) {
	e := newAPIEnv(t)
	r := formsource.NewRegistry()
	r.Register(e.svc.FormSources()...)
	ctx := context.Background()
	values := func(user, source string, params map[string]string) []any {
		t.Helper()
		set, _ := rbac.ParseSet(testUsers[user])
		v, err := r.Values(ctx, &rbac.Subject{Username: user, Permissions: set}, source, params)
		if err != nil {
			t.Fatalf("%s %s: %v", user, source, err)
		}
		return v
	}
	for _, c := range []struct {
		user, source string
		params       map[string]string
		want         []any
	}{
		{"viewer", "dns.providers", nil, []any{"cf"}},
		{"other", "dns.providers", nil, []any{}},
		{"viewer", "dns.zones", map[string]string{"provider": "cf"}, []any{"example.net", "example.org"}},
		{"editor", "dns.zones", map[string]string{"provider": "cf"}, []any{"example.org"}},
		{"other", "dns.zones", map[string]string{"provider": "cf"}, []any{}},
		{"admin", "dns.zones", map[string]string{"provider": "nope"}, []any{}},
		// The test provider has forward zones only.
		{"viewer", "dns.reversezones", map[string]string{"provider": "cf"}, []any{}},
		{"viewer", "dns.forwardzones", map[string]string{"provider": "cf"}, []any{"example.net", "example.org"}},
	} {
		if got := values(c.user, c.source, c.params); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s %v: %v, want %v", c.user, c.source, c.params, got, c.want)
		}
	}
}

func TestIsReverseZone(t *testing.T) {
	for name, want := range map[string]bool{
		"2.0.192.in-addr.arpa": true, "10.IN-ADDR.ARPA.": true, "8.b.d.0.1.0.0.2.ip6.arpa": true,
		"in-addr.arpa": true, "example.net": false, "static.dcdash.test": false, "notin-addr.arpa": false,
	} {
		if got := dns.IsReverseZone(name); got != want {
			t.Errorf("IsReverseZone(%q) = %v", name, got)
		}
	}
}
