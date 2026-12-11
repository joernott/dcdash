// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/rbac"
)

// Workflow actions of the Proxmox module (task 24.5.8). They return when the Proxmox task
// or the creation job has ended.

// Action IDs; they are also the audit actions (stop writes proxmox.guest.shutdown for a
// clean shutdown).
const (
	ActionGuestStart  = "proxmox.guest.start"
	ActionGuestStop   = "proxmox.guest.stop"
	ActionGuestDelete = "proxmox.guest.delete"
	ActionGuestCreate = "proxmox.guest.create"
)

// actionTaskTimeout limits the wait for a power or delete task.
const actionTaskTimeout = 10 * time.Minute

// GuestRef names a guest: the input of proxmox.guest.start.
type GuestRef struct {
	Cluster string `json:"cluster"`
	// Type is qemu or lxc.
	Type string `json:"type"`
	VMID int    `json:"vmid"`
}

// StopInput is the input of proxmox.guest.stop.
type StopInput struct {
	Cluster string `json:"cluster"`
	Type    string `json:"type"`
	VMID    int    `json:"vmid"`
	// Shutdown shuts the guest down cleanly (ACPI, init) instead of stopping it.
	Shutdown bool `json:"shutdown,omitempty"`
}

// DeleteInput is the input of proxmox.guest.delete.
type DeleteInput struct {
	Cluster string `json:"cluster"`
	Type    string `json:"type"`
	VMID    int    `json:"vmid"`
	// Stop stops a running guest first; otherwise a running guest is a conflict.
	Stop bool `json:"stop,omitempty"`
	// Purge also removes the guest from backup jobs, replication and HA.
	Purge bool `json:"purge,omitempty"`
}

// PowerOutput is the output of proxmox.guest.start and proxmox.guest.stop.
type PowerOutput struct {
	Node string `json:"node"`
	// Changed is false if the guest was running (start) or stopped (stop) already.
	Changed bool   `json:"changed"`
	UPID    string `json:"upid,omitempty"`
}

// DeleteOutput is the output of proxmox.guest.delete.
type DeleteOutput struct {
	// Deleted is false if the guest didn't exist.
	Deleted bool           `json:"deleted"`
	UPID    string         `json:"upid,omitempty"`
	NetBox  *netbox.Result `json:"netbox,omitempty"`
}

// CreateInput is the input of proxmox.guest.create: a create request without the
// reservations and records, which workflows add with the DHCP and DNS actions.
type CreateInput struct {
	Cluster string `json:"cluster"`
	Type    string `json:"type"`
	// Node is ignored for clones; they are created on the template's node.
	Node string `json:"node,omitempty"`
	// VMID 0 takes the next free ID.
	VMID int    `json:"vmid,omitempty"`
	Name string `json:"name"`
	// VMs: Source is "template" (Template, Full) or "iso" (ISO, OSType).
	Source     string `json:"source,omitempty"`
	Template   int    `json:"template,omitempty"`
	Full       bool   `json:"full,omitempty"`
	ISO        string `json:"iso,omitempty"`
	OSType     string `json:"osType,omitempty"`
	OSTemplate string `json:"osTemplate,omitempty"`
	Cores      int    `json:"cores"`
	// Memory in MiB, Disk in GiB (0 keeps the size of a template).
	Memory      int64           `json:"memory"`
	Disk        int64           `json:"disk,omitempty"`
	Storage     string          `json:"storage,omitempty"`
	Networks    []CreateNetwork `json:"networks"`
	User        string          `json:"user,omitempty"`
	Password    string          `json:"password,omitempty"`
	SSHKeys     string          `json:"sshKeys,omitempty"`
	Start       bool            `json:"start,omitempty"`
	Description string          `json:"description,omitempty"`
	Tags        []string        `json:"tags,omitempty"`
	Projects    []string        `json:"projects,omitempty"`
}

// CreateOutput is the output of proxmox.guest.create.
type CreateOutput struct {
	Cluster string `json:"cluster"`
	Type    string `json:"type"`
	VMID    int    `json:"vmid"`
	Node    string `json:"node"`
	Name    string `json:"name"`
	JobID   string `json:"jobId"`
	// Networks are the network devices with their MAC addresses, for DHCP reservations.
	Networks []GuestNetwork `json:"networks"`
	// NetBox is the state of the write-back step: ok, failed or missing if the cluster
	// isn't written to NetBox.
	NetBox string `json:"netbox,omitempty"`
}

// GuestNetwork is a network device of a created guest.
type GuestNetwork struct {
	// Name is netN of a VM or the name of a container's device.
	Name string `json:"name"`
	MAC  string `json:"mac"`
	// VLAN is the tag, 0 for untagged; Addresses are the static addresses.
	VLAN      int      `json:"vlan"`
	Addresses []string `json:"addresses"`
}

var (
	specGuestStart = action.Spec{
		ID: ActionGuestStart, Description: "Starts a guest and waits for the task; a running guest is left alone " +
			"(changed: false). Needs proxmox:<cluster>:<type>/<vmid>:operate.",
		Input: GuestRef{}, Output: PowerOutput{}, Idempotent: true,
	}
	specGuestStop = action.Spec{
		ID: ActionGuestStop, Description: "Stops a guest, or shuts it down cleanly with shutdown: true, and waits for " +
			"the task; a stopped guest is left alone (changed: false). Needs proxmox:<cluster>:<type>/<vmid>:operate.",
		Input: StopInput{}, Output: PowerOutput{}, Idempotent: true,
	}
	specGuestDelete = action.Spec{
		ID: ActionGuestDelete, Description: "Deletes a stopped guest (with stop: true also a running one) and removes " +
			"it from NetBox; a missing guest is no error (deleted: false). Needs provisioning on the cluster and " +
			"proxmox:<cluster>:<type>/<vmid>:admin.",
		Input: DeleteInput{}, Output: DeleteOutput{}, Idempotent: true,
	}
	specGuestCreate = action.Spec{
		ID: ActionGuestCreate, Description: "Creates a guest (clone of a template, VM from an ISO image or container) " +
			"like the creation dialog without DHCP reservations and DNS records, and returns when the creation job has " +
			"ended, with the MAC addresses of the guest. The undo deletes the guest. Needs provisioning on the cluster " +
			"and admin on the new guest.",
		Input: CreateInput{}, Output: CreateOutput{}, Undo: ActionGuestDelete, Secrets: []string{"password"},
	}
)

// ActionSpecs are the actions of the module.
func ActionSpecs() []action.Spec {
	return []action.Spec{specGuestStart, specGuestStop, specGuestDelete, specGuestCreate}
}

// Actions returns the actions bound to the service.
func (s *Service) Actions() []action.Action {
	create := action.WithUndo(action.Bind(specGuestCreate, s.actionCreate), func(_ CreateInput, out CreateOutput) (any, error) {
		return DeleteInput{Cluster: out.Cluster, Type: out.Type, VMID: out.VMID, Stop: true, Purge: true}, nil
	})
	return []action.Action{
		action.Bind(specGuestStart, func(ctx context.Context, rc action.RunContext, in GuestRef) (PowerOutput, error) {
			return s.actionPower(ctx, rc, in, "start")
		}),
		action.Bind(specGuestStop, func(ctx context.Context, rc action.RunContext, in StopInput) (PowerOutput, error) {
			act := "stop"
			if in.Shutdown {
				act = "shutdown"
			}
			return s.actionPower(ctx, rc, GuestRef{Cluster: in.Cluster, Type: in.Type, VMID: in.VMID}, act)
		}),
		action.Bind(specGuestDelete, s.actionDelete),
		create,
	}
}

// actionCluster returns a cluster the subject may see.
func (s *Service) actionCluster(subj *rbac.Subject, name string) (*Cluster, error) {
	c, ok := s.clusters[name]
	if !ok || subj == nil || !subj.Permissions.AllowsAny(Module, name, rbac.ActionRead) {
		return nil, action.Errorf(action.ErrNotFound, "cluster %q not found", name)
	}
	return c, nil
}

// actionGuest returns a guest after checking the permission act on it.
func (s *Service) actionGuest(ctx context.Context, subj *rbac.Subject, ref GuestRef, act rbac.Action) (*Cluster, Resource, error) {
	c, err := s.actionCluster(subj, ref.Cluster)
	if err != nil {
		return nil, Resource{}, err
	}
	if !IsGuestType(ref.Type) || ref.VMID <= 0 {
		return nil, Resource{}, action.Errorf(action.ErrInvalid, "type must be qemu or lxc and vmid positive")
	}
	if perm := rbac.P(Module, c.Name(), guestResource(ref.Type, ref.VMID), act); !subj.Can(perm) {
		return nil, Resource{}, &rbac.DeniedError{Permission: perm}
	}
	res, err := c.FindGuest(ctx, ref.Type, ref.VMID)
	if err != nil {
		return nil, Resource{}, actionError(err)
	}
	return c, res, nil
}

// running reports whether a guest runs.
func running(ctx context.Context, c *Cluster, res Resource) (bool, error) {
	st, err := c.GuestStatus(ctx, res.Node, res.Type, res.VMID)
	if err != nil {
		return false, err
	}
	return liveStatus(st) != "stopped", nil
}

// waitTask waits for a task of an action.
func waitTask(ctx context.Context, c *Cluster, upid string) error {
	ctx, cancel := context.WithTimeout(ctx, actionTaskTimeout)
	defer cancel()
	return actionError(c.WaitTask(ctx, upid))
}

func (s *Service) actionPower(ctx context.Context, rc action.RunContext, ref GuestRef, act string) (PowerOutput, error) {
	c, res, err := s.actionGuest(ctx, rc.Subject, ref, rbac.ActionOperate)
	if err != nil {
		return PowerOutput{}, err
	}
	on, err := running(ctx, c, res)
	if err != nil {
		return PowerOutput{}, actionError(err)
	}
	if on == (act == "start") {
		return PowerOutput{Node: res.Node}, nil
	}
	upid, err := s.powerAction(ctx, rc.Audit, c, res, act)
	if err != nil {
		return PowerOutput{}, actionError(err)
	}
	rc.Report(fmt.Sprintf("waiting for %s of %s", act, guestResource(res.Type, res.VMID)))
	if err := waitTask(ctx, c, upid); err != nil {
		return PowerOutput{}, err
	}
	return PowerOutput{Node: res.Node, Changed: true, UPID: upid}, nil
}

// provisioningCluster returns a cluster with provisioning on which the subject has admin.
func (s *Service) provisioningCluster(subj *rbac.Subject, name string) (*Cluster, error) {
	c, err := s.actionCluster(subj, name)
	if err != nil {
		return nil, err
	}
	if _, on := c.Provisioning(); !on {
		return nil, action.Errorf(action.ErrInvalid, "creating and deleting guests is not enabled for the cluster %s", name)
	}
	if !subj.Permissions.AllowsAny(Module, name, rbac.ActionAdmin) {
		return nil, &rbac.DeniedError{Permission: rbac.P(Module, name, "*", rbac.ActionAdmin)}
	}
	return c, nil
}

func (s *Service) actionDelete(ctx context.Context, rc action.RunContext, in DeleteInput) (DeleteOutput, error) {
	if _, err := s.provisioningCluster(rc.Subject, in.Cluster); err != nil {
		return DeleteOutput{}, err
	}
	c, res, err := s.actionGuest(ctx, rc.Subject, GuestRef{Cluster: in.Cluster, Type: in.Type, VMID: in.VMID}, rbac.ActionAdmin)
	if action.Code(err) == action.ErrNotFound {
		return DeleteOutput{}, nil // the cluster is visible: the guest is gone
	}
	if err != nil {
		return DeleteOutput{}, err
	}
	if res, err = withConfigName(ctx, c, res); err != nil {
		return DeleteOutput{}, actionError(err)
	}
	if in.Stop {
		if _, err := s.actionPower(ctx, rc, GuestRef{Cluster: in.Cluster, Type: in.Type, VMID: in.VMID}, "stop"); err != nil {
			return DeleteOutput{}, err
		}
	}
	upid, err := s.deleteGuest(ctx, rc.Audit, c, res, in.Purge)
	if err != nil {
		return DeleteOutput{}, actionError(err)
	}
	rc.Report("waiting for the deletion of " + guestResource(res.Type, res.VMID))
	if err := waitTask(ctx, c, upid); err != nil {
		return DeleteOutput{}, err
	}
	out := DeleteOutput{Deleted: true, UPID: upid}
	if s.netbox.Applies(c.Name()) {
		out.NetBox = s.netbox.DeleteGuest(ctx, rc.Audit, c.Name(), res.Type == TypeLXC, res.VMID, res.Name)
	}
	return out, nil
}

func (s *Service) actionCreate(ctx context.Context, rc action.RunContext, in CreateInput) (CreateOutput, error) {
	c, err := s.provisioningCluster(rc.Subject, in.Cluster)
	if err != nil {
		return CreateOutput{}, err
	}
	p, _ := c.Provisioning()
	if len(in.Networks) == 0 {
		return CreateOutput{}, action.Errorf(action.ErrInvalid, "networks: at least one network device")
	}
	req := CreateRequest{Type: in.Type, Node: in.Node, VMID: in.VMID, Name: in.Name, Source: in.Source, Template: in.Template,
		Full: in.Full, ISO: in.ISO, OSType: in.OSType, OSTemplate: in.OSTemplate, Cores: in.Cores, Memory: in.Memory,
		Disk: in.Disk, Storage: in.Storage, Networks: in.Networks, User: in.User, Password: in.Password, SSHKeys: in.SSHKeys,
		Start: in.Start, Description: in.Description, Tags: in.Tags, Projects: in.Projects}
	job, err := s.createGuest(ctx, rc.Audit, rc.Subject, c, p, req)
	if err != nil {
		return CreateOutput{}, actionError(err)
	}
	rc.Report(fmt.Sprintf("creating %s (job %s)", guestResource(job.Type, job.VMID), job.ID))
	job, err = s.jobs.wait(ctx, job.ID)
	if err != nil {
		return CreateOutput{}, action.Wrap(action.ErrBackend, fmt.Errorf("waiting for the creation job: %w", err))
	}
	if job.State == JobFailed {
		return CreateOutput{}, action.Errorf(action.ErrBackend, "creating %s failed: %s", guestResource(job.Type, job.VMID), job.Error)
	}
	out := CreateOutput{Cluster: c.Name(), Type: job.Type, VMID: job.VMID, Node: job.Node, Name: job.Name, JobID: job.ID,
		Networks: []GuestNetwork{}}
	for _, st := range job.Steps {
		if st.Name == "netbox" {
			out.NetBox = map[string]string{StepDone: netbox.StatusOK, StepFailed: netbox.StatusFailed}[st.State]
		}
	}
	g, err := s.NetBoxGuest(ctx, c.Name(), job.Type == TypeLXC, job.VMID)
	if err != nil {
		return out, actionError(err)
	}
	for _, n := range g.Networks {
		out.Networks = append(out.Networks, GuestNetwork{Name: n.Name, MAC: n.MAC, VLAN: n.VLAN, Addresses: append([]string{}, n.Addresses...)})
	}
	return out, nil
}

// actionError gives an error of the module its action error code.
func actionError(err error) error {
	var (
		re *requestError
		te *TaskError
		pe *Error
	)
	switch {
	case err == nil:
		return nil
	case errors.As(err, &re):
		switch re.status {
		case http.StatusBadRequest:
			return action.Errorf(action.ErrInvalid, "%s", re.message)
		case http.StatusConflict:
			return action.Errorf(action.ErrConflict, "%s", re.message)
		case http.StatusTooManyRequests:
			return action.Errorf(action.ErrUnavailable, "%s", re.message)
		}
	case errors.Is(err, ErrNotFound) || IsStatus(err, http.StatusNotFound):
		return action.Errorf(action.ErrNotFound, "not found in Proxmox")
	case errors.Is(err, ErrUnavailable):
		return action.Wrap(action.ErrUnavailable, err)
	case errors.As(err, &te):
		return action.Wrap(action.ErrBackend, err)
	case errors.Is(err, context.DeadlineExceeded):
		return action.Errorf(action.ErrUnavailable, "the Proxmox task took too long")
	case errors.As(err, &pe):
		return action.Errorf(action.ErrBackend, "Proxmox: %s", pe.Message)
	}
	return err
}
