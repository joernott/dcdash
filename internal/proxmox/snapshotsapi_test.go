// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"net/http"
	"testing"

	"github.com/joernott/dcdash/internal/proxmox/pvefake"
)

func init() {
	provUsers["operator5"] = []string{"proxmox:lab:qemu/5*:operate"}
	provUsers["console5"] = []string{"proxmox:lab:qemu/5*:console"}
}

const snaps5100 = "/lab/guests/qemu/5100/snapshots"

func (e *provEnv) snapshots(t *testing.T) []SnapshotInfo {
	t.Helper()
	var l SnapshotList
	if st, msg := e.do(t, "viewer", http.MethodGet, snaps5100, nil, &l); st != http.StatusOK {
		t.Fatalf("snapshots: %d %s", st, msg)
	}
	return l.Snapshots
}

func TestSnapshots(t *testing.T) {
	e := newProvEnv(t)
	if l := e.snapshots(t); len(l) != 0 {
		t.Fatalf("snapshots of a new guest: %+v", l)
	}
	var ref TaskRef
	if st, msg := e.do(t, "configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "before_update", Description: "line 1\nline 2"}, &ref); st != http.StatusAccepted || ref.UPID == "" {
		t.Fatalf("create: %d %s", st, msg)
	}
	if f := e.lastCall(t, http.MethodPost, "/qemu/5100/snapshot"); f.Get("snapname") != "before_update" || f.Get("description") != "line 1\nline 2" || f.Get("vmstate") != "" {
		t.Errorf("form: %v", f)
	}
	if st, msg := e.do(t, "configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "second"}, nil); st != http.StatusAccepted {
		t.Fatalf("second: %d %s", st, msg)
	}
	l := e.snapshots(t)
	if len(l) != 2 || l[0].Name != "before_update" || l[0].Description != "line 1\nline 2" || l[0].Current ||
		l[1].Name != "second" || l[1].Parent != "before_update" || !l[1].Current || l[1].Time.IsZero() {
		t.Fatalf("list: %+v", l)
	}

	// Rollback to the first; the current state is then based on it.
	if st, msg := e.do(t, "configurer", http.MethodPost, snaps5100+"/before_update/rollback", RollbackRequest{Start: true}, nil); st != http.StatusAccepted {
		t.Fatalf("rollback: %d %s", st, msg)
	}
	if f := e.lastCall(t, http.MethodPost, "/snapshot/before_update/rollback"); f.Get("start") != "1" {
		t.Errorf("rollback form: %v", f)
	}
	if g, _ := e.fake.Guest("qemu", 5100); g.Status != "running" {
		t.Errorf("status after rollback with start: %s", g.Status)
	}
	if l := e.snapshots(t); !l[0].Current || l[1].Current {
		t.Errorf("current after rollback: %+v", l)
	}
	// Without a body: no start.
	if st, msg := e.do(t, "configurer", http.MethodPost, snaps5100+"/second/rollback", nil, nil); st != http.StatusAccepted {
		t.Fatalf("rollback without body: %d %s", st, msg)
	}

	if st, msg := e.do(t, "configurer", http.MethodDelete, snaps5100+"/second", nil, nil); st != http.StatusAccepted {
		t.Fatalf("delete: %d %s", st, msg)
	}
	if l := e.snapshots(t); len(l) != 1 || l[0].Name != "before_update" {
		t.Errorf("after delete: %+v", l)
	}
	for action, n := range map[string]int{"proxmox.snapshot.create": 2, "proxmox.snapshot.rollback": 2, "proxmox.snapshot.delete": 1} {
		if l := e.entries(t, action); len(l) != n || l[0].Target != "lab/qemu/5100" || l[0].Result != "success" {
			t.Errorf("audit %s: %+v", action, l)
		}
	}

	// RAM of a running VM.
	if st, msg := e.do(t, "admin", http.MethodPost, "/lab/guests/qemu/101/snapshots", SnapshotRequest{Name: "with_ram", RAM: true}, nil); st != http.StatusAccepted {
		t.Fatalf("ram: %d %s", st, msg)
	}
	if f := e.lastCall(t, http.MethodPost, "/qemu/101/snapshot"); f.Get("vmstate") != "1" {
		t.Errorf("vmstate: %v", f)
	}
}

func TestSnapshotErrors(t *testing.T) {
	e := newProvEnv(t)
	e.fake.AddGuest(pvefake.Guest{Type: "lxc", VMID: 5200, Name: "ct", Node: "pve1", Status: "running"})
	if st, _ := e.do(t, "configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "base"}, nil); st != http.StatusAccepted {
		t.Fatal("setup")
	}
	for name, tc := range map[string]struct {
		user, method, path string
		body               any
		want               int
	}{
		"read only":        {"viewer", http.MethodPost, snaps5100, SnapshotRequest{Name: "x1"}, http.StatusForbidden},
		"operate":          {"operator5", http.MethodPost, snaps5100, SnapshotRequest{Name: "x1"}, http.StatusForbidden},
		"console":          {"console5", http.MethodDelete, snaps5100 + "/base", nil, http.StatusForbidden},
		"rollback no perm": {"operator5", http.MethodPost, snaps5100 + "/base/rollback", nil, http.StatusForbidden},
		"other guest":      {"configurer", http.MethodPost, "/lab/guests/qemu/101/snapshots", SnapshotRequest{Name: "x1"}, http.StatusForbidden},
		"name current":     {"configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "current"}, http.StatusBadRequest},
		"name digit":       {"configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "1st"}, http.StatusBadRequest},
		"name too long":    {"configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "a234567890123456789012345678901234567890x"}, http.StatusBadRequest},
		"name with space":  {"configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "a b"}, http.StatusBadRequest},
		"control chars":    {"configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "ok", Description: "a\x00b"}, http.StatusBadRequest},
		"ram container":    {"admin", http.MethodPost, "/lab/guests/lxc/5200/snapshots", SnapshotRequest{Name: "ok", RAM: true}, http.StatusBadRequest},
		"duplicate":        {"configurer", http.MethodPost, snaps5100, SnapshotRequest{Name: "base"}, http.StatusBadGateway},
		"unknown rollback": {"configurer", http.MethodPost, snaps5100 + "/nope/rollback", nil, http.StatusBadGateway},
		"invalid name":     {"configurer", http.MethodDelete, snaps5100 + "/1st", nil, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			if st, msg := e.do(t, tc.user, tc.method, tc.path, tc.body, nil); st != tc.want {
				t.Errorf("status %d (%s), want %d", st, msg, tc.want)
			}
		})
	}
}
