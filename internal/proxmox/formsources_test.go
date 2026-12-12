// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"
	"reflect"
	"testing"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/rbac"
)

func TestFormSources(t *testing.T) {
	e := newProvEnv(t)
	r := formsource.NewRegistry()
	r.Register(e.svc.FormSources()...)
	values := func(user, source string, params map[string]string) []any {
		t.Helper()
		set, _ := rbac.ParseSet(provUsers[user])
		v, err := r.Values(context.Background(), &rbac.Subject{Username: user, Permissions: set}, source, params)
		if err != nil {
			t.Fatalf("%s %s: %v", user, source, err)
		}
		return v
	}
	lab := func(node string) map[string]string { return map[string]string{"cluster": "lab", "node": node} }
	for _, c := range []struct {
		user, source string
		params       map[string]string
		want         []any
	}{
		{"creator", "proxmox.clusters", nil, []any{"lab"}},
		{"creator", "proxmox.nodes", map[string]string{"cluster": "lab"}, []any{"pve1", "pve2"}},
		{"creator", "proxmox.templates", map[string]string{"cluster": "lab"}, []any{9000}},
		{"creator", "proxmox.bridges", lab("pve1"), []any{"vmbr0"}},
		{"creator", "proxmox.storages", lab("pve1"), []any{"local-lvm", "ceph"}},
		{"creator", "proxmox.isos", lab("pve1"), []any{"local:iso/debian-13.4.0-amd64-netinst.iso", "local:iso/virtio-win.iso"}},
		{"creator", "proxmox.ostemplates", lab("pve1"), []any{"local:vztmpl/debian-13-standard_13.1-2_amd64.tar.zst"}},
		{"other", "proxmox.isos", lab("pve1"), []any{}},
		{"admin", "proxmox.isos", map[string]string{"cluster": "off", "node": "pve1"}, []any{}},
	} {
		if got := values(c.user, c.source, c.params); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s %v: %v, want %v", c.user, c.source, c.params, got, c.want)
		}
	}
}
