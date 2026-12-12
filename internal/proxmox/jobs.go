// SPDX-License-Identifier: GPL-3.0-or-later

package proxmox

import (
	"context"
	"sync"
	"time"

	"github.com/joernott/dcdash/internal/audit"
)

// Job states and step states.
const (
	JobDone   = "done"
	JobFailed = "failed"

	StepPending = "pending"
	StepRunning = "running"
	StepDone    = "done"
	StepFailed  = "failed"
	StepSkipped = "skipped"
)

// jobTimeout limits a creation and the background NetBox update of a deletion.
const jobTimeout = 30 * time.Minute

// JobStep is a step of a creation: clone, configure, resize, create, netbox or start.
type JobStep struct {
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	State  string `json:"state"`
	UPID   string `json:"upid,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Job is the result of a creation (proxmox.guest.create), which runs its steps one after
// the other (ADR 0004; since task 26.2 within the action of a workflow).
type Job struct {
	Cluster string    `json:"cluster"`
	Type    string    `json:"type"`
	VMID    int       `json:"vmid"`
	Node    string    `json:"node"`
	Name    string    `json:"name"`
	State   string    `json:"state"`
	Error   string    `json:"error,omitempty"`
	Steps   []JobStep `json:"steps"`
}

// step is the work of a job step. It reports the ID of a Proxmox task it
// started with setUPID.
type step struct {
	name   string
	detail string
	// optional steps can fail without failing the job (the NetBox
	// write-back).
	optional bool
	run      func(ctx context.Context, setUPID func(string)) error
}

// taskStep is a step that starts a task (start returns its ID, or "" if the
// call was synchronous) and waits for it.
func taskStep(c *Cluster, name string, start func(ctx context.Context) (string, error)) step {
	return step{name: name, run: func(ctx context.Context, setUPID func(string)) error {
		upid, err := start(ctx)
		if err != nil || upid == "" {
			return err
		}
		setUPID(upid)
		return c.WaitTask(ctx, upid)
	}}
}

// jobStore keeps the guest IDs reserved by running creations and restores, and waits for
// the background work of deletions.
type jobStore struct {
	mu       sync.Mutex
	reserved map[string]map[int]bool // cluster -> vmid
	wg       sync.WaitGroup
}

func newJobStore() *jobStore {
	return &jobStore{reserved: map[string]map[int]bool{}}
}

// isReserved reports whether a running creation or restore holds the ID.
func (s *jobStore) isReserved(cluster string, vmid int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reserved[cluster][vmid]
}

// reserve holds an ID; it fails if the ID is held already.
func (s *jobStore) reserve(cluster string, vmid int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reserved[cluster] == nil {
		s.reserved[cluster] = map[int]bool{}
	}
	if s.reserved[cluster][vmid] {
		return false
	}
	s.reserved[cluster][vmid] = true
	return true
}

func (s *jobStore) release(cluster string, vmid int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.reserved[cluster], vmid)
}

// run runs the steps of job j and releases its ID (which must be reserved) when they have
// ended. report is told about each step. entry is the audit entry, written with the result.
func (s *jobStore) run(ctx context.Context, j *Job, steps []step, log *audit.Log, entry audit.Entry, report func(string)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jobTimeout)
	defer cancel()
	defer s.release(j.Cluster, j.VMID)
	for _, st := range steps {
		j.Steps = append(j.Steps, JobStep{Name: st.name, Detail: st.detail, State: StepPending})
	}
	var failed error
	for i, st := range steps {
		x := &j.Steps[i]
		if failed != nil {
			x.State = StepSkipped
			continue
		}
		x.State = StepRunning
		if report != nil {
			report(st.name)
		}
		err := st.run(ctx, func(upid string) { x.UPID = upid })
		if err != nil {
			x.State, x.Error = StepFailed, err.Error()
		} else {
			x.State = StepDone
		}
		if !st.optional {
			failed = err
		}
	}
	entry.Result = audit.ResultSuccess
	if failed != nil {
		entry.Result = audit.ResultFailure
		entry.Details["error"] = failed.Error()
	}
	tasks := []string{}
	for _, st := range j.Steps {
		if st.UPID != "" {
			tasks = append(tasks, st.UPID)
		}
	}
	entry.Details["tasks"] = tasks
	if log != nil {
		_ = log.Record(context.WithoutCancel(ctx), entry)
	}
	if failed != nil {
		j.State, j.Error = JobFailed, failed.Error()
	} else {
		j.State = JobDone
	}
}
