// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
)

// Snapshots of guests (task 20.3).

// Snapshot is an entry of GET .../snapshot.
type Snapshot struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Parent      string  `json:"parent"`
	SnapTime    int64   `json:"snaptime"`
	VMState     flexInt `json:"vmstate"`
}

// currentSnapshot is the pseudo entry Proxmox lists for the current state.
const currentSnapshot = "current"

// snapshotNamePattern is Proxmox's format of snapshot names (pve-configid, at most 40
// characters).
var snapshotNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)

// ValidSnapshotName reports whether name is a valid snapshot name.
func ValidSnapshotName(name string) bool {
	return snapshotNamePattern.MatchString(name) && name != currentSnapshot
}

// Snapshots returns the snapshots of a guest and the name of the snapshot the current
// state is based on ("" if none).
func (c *Cluster) Snapshots(ctx context.Context, node, typ string, vmid int) ([]Snapshot, string, error) {
	p, err := guestPath(node, typ, vmid)
	if err != nil {
		return nil, "", err
	}
	var all []Snapshot
	if err := c.do(ctx, http.MethodGet, p+"/snapshot", nil, &all); err != nil {
		return nil, "", err
	}
	out := make([]Snapshot, 0, len(all))
	parent := ""
	for _, s := range all {
		if s.Name == currentSnapshot {
			parent = s.Parent
			continue
		}
		out = append(out, s)
	}
	return out, parent, nil
}

func snapshotPath(node, typ string, vmid int, name string) (string, error) {
	p, err := guestPath(node, typ, vmid)
	if err != nil {
		return "", err
	}
	if name == "" {
		return p + "/snapshot", nil
	}
	if !ValidSnapshotName(name) {
		return "", fmt.Errorf("proxmox: invalid snapshot name %q", name)
	}
	return p + "/snapshot/" + name, nil
}

// CreateSnapshot takes a snapshot; vmState also saves the RAM of a running VM.
func (c *Cluster) CreateSnapshot(ctx context.Context, node, typ string, vmid int, name, description string, vmState bool) (string, error) {
	p, err := snapshotPath(node, typ, vmid, "")
	if err != nil {
		return "", err
	}
	if !ValidSnapshotName(name) {
		return "", fmt.Errorf("proxmox: invalid snapshot name %q", name)
	}
	form := url.Values{"snapname": {name}}
	if description != "" {
		form.Set("description", description)
	}
	if vmState && typ == TypeQEMU {
		form.Set("vmstate", "1")
	}
	return c.postTask(ctx, http.MethodPost, p, form)
}

// RollbackSnapshot returns the guest to a snapshot; start starts it afterwards.
func (c *Cluster) RollbackSnapshot(ctx context.Context, node, typ string, vmid int, name string, start bool) (string, error) {
	p, err := snapshotPath(node, typ, vmid, name)
	if err != nil {
		return "", err
	}
	var form url.Values
	if start {
		form = url.Values{"start": {"1"}}
	}
	return c.postTask(ctx, http.MethodPost, p+"/rollback", form)
}

// DeleteSnapshot deletes a snapshot.
func (c *Cluster) DeleteSnapshot(ctx context.Context, node, typ string, vmid int, name string) (string, error) {
	p, err := snapshotPath(node, typ, vmid, name)
	if err != nil {
		return "", err
	}
	return c.postTask(ctx, http.MethodDelete, p, nil)
}
