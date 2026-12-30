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

	// StateTerminated means that the job is done, or that it was
	// canceled while running.
	StateTerminated = State("terminated")
)

// Job is a pending or running workflow.
type Job struct {
	// Workflow is the workflow name (e.g., `ndt`).
	Workflow string

	id      JobID
	buffer  *journal.Buffer // set by SetBuffer
	running bool
	cancel  context.CancelFunc // set by Start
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
// has a pending or running job.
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
	}
}

// Info describes a [*Job].
type Info struct {
	ID       JobID
	State    State
	Workflow string
}

// List returns the pending and running jobs, sorted by workflow, and
// then the terminated jobs we remember, the last terminated first.
//
// This method is concurrency safe.
func (js *Jobs) List() []Info {
	js.mu.Lock()
	defer js.mu.Unlock()
	infos := make([]Info, 0, len(js.jobs)+historySize)
	for _, workflow := range slices.Sorted(maps.Keys(js.jobs)) {
		job := js.jobs[workflow]
		infos = append(infos, Info{ID: job.id, State: job.liveState(), Workflow: workflow})
	}
	for n := uint64(1); n <= min(js.p, historySize); n++ {
		job := js.terminated[(js.p-n)%historySize]
		infos = append(infos, Info{ID: job.id, State: StateTerminated, Workflow: job.Workflow})
	}
	return infos
}

// liveState returns the state of a job that is not terminated.
func (job *Job) liveState() State {
	if job.running {
		return StateRunning
	}
	return StatePending
}

// Lookup returns the state and the buffer of the job with the given ID. It
// returns false when there is no such job. The buffer is nil when the
// job has no buffer (yet).
//
// This method is concurrency safe.
func (js *Jobs) Lookup(id JobID) (State, *journal.Buffer, bool) {
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, job := range js.jobs {
		if job.id == id {
			return job.liveState(), job.buffer, true
		}
	}
	for _, job := range js.terminated {
		if job != nil && job.id == id {
			return StateTerminated, job.buffer, true
		}
	}
	return "", nil, false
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

// Done moves the running job to the terminated jobs, unless [*Jobs.Cancel]
// already did it, and cancels its context.
//
// This method is concurrency safe.
func (js *Jobs) Done(job *Job) {
	js.mu.Lock()
	defer js.mu.Unlock()
	runtimex.Assert(job.running)
	if js.jobs[job.Workflow] == job { // false when canceled
		js.terminateLocked(job)
	}
	job.running = false
	job.cancel()
}

// terminateLocked moves the job to the terminated jobs, possibly
// evicting the oldest one.
func (js *Jobs) terminateLocked(job *Job) {
	delete(js.jobs, job.Workflow)
	js.terminated[js.p%historySize] = job
	js.p++
}

// Cancel forgets the pending job with the given ID, or cancels the context of the
// running one and moves it to the terminated jobs. It returns false when there
// is no such job.
//
// The caller of [*Jobs.Start] must still call [*Jobs.Done].
//
// This method is concurrency safe.
func (js *Jobs) Cancel(id JobID) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	for workflow, job := range js.jobs {
		if job.id != id {
			continue
		}
		if job.running {
			js.terminateLocked(job)
			job.cancel()
		} else {
			delete(js.jobs, workflow)
		}
		return true
	}
	return false
}
