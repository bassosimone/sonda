// SPDX-License-Identifier: GPL-3.0-or-later

// Package jobcontrol keeps track of the pending and running workflows.
//
// The jobs live in memory, so a restart of scand drops them.
package jobcontrol

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/scand/journal"
	"github.com/google/uuid"
)

// JobID is the unique identifier of a [*Job] (a UUIDv7).
type JobID string

// State is the state of a [*Job].
type State string

const (
	// StatePending means that the job did not start yet.
	StatePending = State("pending")

	// StateRunning means that the job is running.
	StateRunning = State("running")
)

// Job is a pending or running workflow.
type Job struct {
	// Workflow is the workflow file name (e.g., `ndt.yml`).
	Workflow string

	id       JobID
	buffer   *journal.Buffer // set by SetBuffer
	running  bool
	cancel   context.CancelFunc // set by Start
	canceled bool
	rerun    bool // triggered after being canceled
}

// historySize is the number of terminated jobs we remember.
const historySize = 16

// Jobs contains the pending and running jobs, at most one per workflow, and
// the last [historySize] terminated jobs.
//
// Construct using [NewJobs].
type Jobs struct {
	mu         sync.Mutex
	jobs       map[string]*Job
	p          uint64 // counts the terminated jobs
	terminated [historySize]*Job
}

// NewJobs returns a [*Jobs] without jobs.
func NewJobs() *Jobs {
	return &Jobs{
		mu:         sync.Mutex{},
		jobs:       map[string]*Job{},
		p:          0,
		terminated: [historySize]*Job{},
	}
}

// Add creates a pending job for workflow, unless the workflow already
// has a pending or running job. When the running job is canceled, the
// workflow runs again after it.
//
// It returns the job ID, and [StateRunning] when the running job serves the request, and
// [StatePending] when the workflow has yet to run.
//
// This method is concurrency safe.
func (js *Jobs) Add(workflow string) (JobID, State) {
	js.mu.Lock()
	defer js.mu.Unlock()
	job, found := js.jobs[workflow]
	switch {
	case !found:
		job = newPendingJob(workflow)
		js.jobs[workflow] = job
	case job.canceled:
		// TODO(bassosimone): we return the ID of the canceled job, but
		// the workflow runs again as a new job with another ID.
		job.rerun = true
	case job.running:
		return job.id, StateRunning
	}
	return job.id, StatePending
}

func newPendingJob(workflow string) *Job {
	return &Job{
		Workflow: workflow,
		id:       JobID(runtimex.PanicOnError1(uuid.NewV7()).String()),
		buffer:   nil,
		running:  false,
		cancel:   nil,
		canceled: false,
		rerun:    false,
	}
}

// Info describes a [*Job].
type Info struct {
	ID       JobID
	State    State
	Workflow string
}

// List returns the pending and running jobs, sorted by workflow.
//
// This method is concurrency safe.
func (js *Jobs) List() []Info {
	js.mu.Lock()
	defer js.mu.Unlock()
	infos := make([]Info, 0, len(js.jobs))
	for _, workflow := range slices.Sorted(maps.Keys(js.jobs)) {
		job := js.jobs[workflow]
		state := StatePending
		if job.running {
			state = StateRunning
		}
		infos = append(infos, Info{ID: job.id, State: state, Workflow: workflow})
	}
	return infos
}

// Start marks the job for workflow as running, and returns a context for the
// run. It creates the job when scheduled is true. It returns false when there
// is no job to run. Otherwise, the caller must call [*Jobs.Done].
//
// This method is concurrency safe.
func (js *Jobs) Start(ctx context.Context, workflow string, scheduled bool) (context.Context, *Job, bool) {
	js.mu.Lock()
	defer js.mu.Unlock()
	job, found := js.jobs[workflow]
	if !found && !scheduled {
		return nil, nil, false
	}
	if !found {
		job = newPendingJob(workflow)
		js.jobs[workflow] = job
	}
	runtimex.Assert(!job.running)
	job.running = true
	ctx, job.cancel = context.WithCancel(ctx)
	return ctx, job, true
}

// SetBuffer binds the running job to the buffer containing its events. The
// caller must call it at most once per job.
//
// This method is concurrency safe.
func (js *Jobs) SetBuffer(job *Job, buffer *journal.Buffer) {
	js.mu.Lock()
	defer js.mu.Unlock()
	runtimex.Assert(job.running && job.buffer == nil)
	job.buffer = buffer
}

// Done moves the running job to the terminated jobs, possibly evicting the
// oldest one, and cancels its context. When the job
// was triggered after being canceled, it replaces it with a pending job.
//
// This method is concurrency safe.
func (js *Jobs) Done(job *Job) {
	js.mu.Lock()
	defer js.mu.Unlock()
	runtimex.Assert(job.running && js.jobs[job.Workflow] == job)
	delete(js.jobs, job.Workflow)
	job.running = false
	js.terminated[js.p%historySize] = job
	js.p++
	if job.rerun {
		js.jobs[job.Workflow] = newPendingJob(job.Workflow)
	}
	job.cancel()
}

// Cancel removes the pending job with the given ID, or cancels the context of
// the running one. It returns false when there is no such pending or running job.
//
// It never removes a running job: the caller of [*Jobs.Start] owns it
// until [*Jobs.Done].
//
// This method is concurrency safe.
func (js *Jobs) Cancel(id JobID) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	for workflow, job := range js.jobs {
		switch {
		case job.id != id:
			continue
		case job.running:
			job.canceled = true
			job.rerun = false
			job.cancel()
		default:
			delete(js.jobs, workflow)
		}
		return true
	}
	return false
}
