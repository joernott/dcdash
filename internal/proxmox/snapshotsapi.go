// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/httpx"
	"github.com/joernott/dcdash/internal/rbac"
)

// Snapshot API (task 20.3): listing needs read on the guest, creating, rolling back and
// deleting write.

func (s *Service) registerSnapshots(mux *http.ServeMux, base string) {
	g := base + "/{cluster}/guests/{type}/{vmid}/snapshots"
	mux.HandleFunc("GET "+g, s.handleSnapshots)
	mux.HandleFunc("POST "+g, s.handleCreateSnapshot)
	mux.HandleFunc("POST "+g+"/{snapshot}/rollback", s.handleRollbackSnapshot)
	mux.HandleFunc("DELETE "+g+"/{snapshot}", s.handleDeleteSnapshot)
}

// SnapshotInfo is a snapshot in GET .../snapshots.
type SnapshotInfo struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Parent      string    `json:"parent,omitempty"`
	Time        time.Time `json:"time,omitzero"`
	// RAM is true if the snapshot includes the memory of the running VM.
	RAM bool `json:"ram"`
	// Current marks the snapshot the guest's current state is based on.
	Current bool `json:"current"`
}

// SnapshotList is the response of GET .../snapshots.
type SnapshotList struct {
	Snapshots []SnapshotInfo `json:"snapshots"`
}

func (s *Service) handleSnapshots(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionRead)
	if !ok {
		return
	}
	snaps, parent, err := c.Snapshots(r.Context(), res.Node, res.Type, res.VMID)
	if err != nil {
		upstreamError(w, r, err)
		return
	}
	out := SnapshotList{Snapshots: make([]SnapshotInfo, 0, len(snaps))}
	for _, x := range snaps {
		info := SnapshotInfo{Name: x.Name, Description: strings.TrimSpace(x.Description), Parent: x.Parent,
			RAM: x.VMState != 0, Current: x.Name == parent}
		if x.SnapTime > 0 {
			info.Time = time.Unix(x.SnapTime, 0).UTC()
		}
		out.Snapshots = append(out.Snapshots, info)
	}
	// Oldest first, as in Proxmox.
	slices.SortStableFunc(out.Snapshots, func(a, b SnapshotInfo) int { return a.Time.Compare(b.Time) })
	httpx.WriteJSON(w, http.StatusOK, out)
}

// SnapshotRequest is the body of POST .../snapshots.
type SnapshotRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// RAM saves the memory of a running VM (not for containers).
	RAM bool `json:"ram"`
}

// maxSnapshotDescription limits the description of a snapshot.
const maxSnapshotDescription = 8192

// snapshotTask records the audit entry of a snapshot task and writes the response.
func (s *Service) snapshotTask(w http.ResponseWriter, r *http.Request, c *Cluster, res Resource, action string,
	details map[string]any, start func() (string, error)) {
	target := c.Name() + "/" + guestResource(res.Type, res.VMID)
	details["node"], details["name"] = res.Node, res.Name
	upid, err := start()
	if err != nil {
		details["error"] = err.Error()
		s.audit.RecordRequest(r, "proxmox.snapshot."+action, target, audit.ResultFailure, details)
		upstreamError(w, r, err)
		return
	}
	details["upid"] = upid
	s.audit.RecordRequest(r, "proxmox.snapshot."+action, target, audit.ResultSuccess, details)
	httpx.WriteJSON(w, http.StatusAccepted, TaskRef{UPID: upid, Node: res.Node})
}

func (s *Service) handleCreateSnapshot(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionWrite)
	if !ok {
		return
	}
	var req SnapshotRequest
	if !decode(w, r, &req) {
		return
	}
	switch {
	case !ValidSnapshotName(req.Name):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request",
			"name: a letter, then letters, digits, '-' and '_' (at most 40 characters), not \"current\"")
		return
	case len(req.Description) > maxSnapshotDescription || !utf8.ValidString(req.Description) || hasControl(strings.ReplaceAll(req.Description, "\n", "")):
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "description: invalid or too long")
		return
	case req.RAM && res.Type != TypeQEMU:
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "ram: only for virtual machines")
		return
	}
	details := map[string]any{"snapshot": req.Name, "description": req.Description, "ram": req.RAM}
	s.snapshotTask(w, r, c, res, "create", details, func() (string, error) {
		return c.CreateSnapshot(r.Context(), res.Node, res.Type, res.VMID, req.Name, req.Description, req.RAM)
	})
}

// RollbackRequest is the body of POST .../snapshots/{snapshot}/rollback.
type RollbackRequest struct {
	// Start starts the guest after the rollback.
	Start bool `json:"start"`
}

func (s *Service) handleRollbackSnapshot(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionWrite)
	if !ok {
		return
	}
	name := r.PathValue("snapshot")
	if !ValidSnapshotName(name) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid snapshot name")
		return
	}
	var req RollbackRequest
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	details := map[string]any{"snapshot": name, "start": req.Start}
	s.snapshotTask(w, r, c, res, "rollback", details, func() (string, error) {
		return c.RollbackSnapshot(r.Context(), res.Node, res.Type, res.VMID, name, req.Start)
	})
}

func (s *Service) handleDeleteSnapshot(w http.ResponseWriter, r *http.Request) {
	c, res, ok := s.guest(w, r, rbac.ActionWrite)
	if !ok {
		return
	}
	name := r.PathValue("snapshot")
	if !ValidSnapshotName(name) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid snapshot name")
		return
	}
	s.snapshotTask(w, r, c, res, "delete", map[string]any{"snapshot": name}, func() (string, error) {
		return c.DeleteSnapshot(r.Context(), res.Node, res.Type, res.VMID, name)
	})
}
