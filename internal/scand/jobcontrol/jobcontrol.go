// SPDX-License-Identifier: GPL-3.0-or-later

// Package jobcontrol keeps track of the pending and running workflows.
//
// The jobs live in memory, so a restart of scand drops them.
package jobcontrol

import (
	"context"
	"sync"

	"github.com/bassosimone/runtimex"
)

// Job is a pending or running workflow.
type Job struct {
	// Workflow is the workflow file name (e.g., `ndt.yml`).
	Workflow string

	running bool
	cancel  context.CancelFunc // set by Start
}

// Jobs contains the jobs, at most one per workflow.
//
// Construct using [NewJobs].
type Jobs struct {
	mu   sync.Mutex
	jobs map[string]*Job
}

// NewJobs returns a [*Jobs] without jobs.
func NewJobs() *Jobs {
	return &Jobs{
		mu:   sync.Mutex{},
		jobs: map[string]*Job{},
	}
}

// Add creates a pending job for workflow, unless the workflow already
// has a pending or running job.
//
// This method is concurrency safe.
func (js *Jobs) Add(workflow string) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if _, found := js.jobs[workflow]; !found {
		js.jobs[workflow] = &Job{Workflow: workflow, running: false, cancel: nil}
	}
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
		job = &Job{Workflow: workflow, running: false, cancel: nil}
		js.jobs[workflow] = job
	}
	runtimex.Assert(!job.running)
	job.running = true
	ctx, job.cancel = context.WithCancel(ctx)
	return ctx, job, true
}

// Done removes the running job and cancels its context.
//
// This method is concurrency safe.
func (js *Jobs) Done(job *Job) {
	js.mu.Lock()
	defer js.mu.Unlock()
	runtimex.Assert(job.running && js.jobs[job.Workflow] == job)
	delete(js.jobs, job.Workflow)
	job.cancel()
}

// Cancel removes the pending job for workflow, or cancels the context of
// the running job. It does nothing when the workflow has no job.
//
// This method is concurrency safe.
func (js *Jobs) Cancel(workflow string) {
	js.mu.Lock()
	defer js.mu.Unlock()
	job, found := js.jobs[workflow]
	switch {
	case !found:
		// nothing
	case job.running:
		job.cancel()
	default:
		delete(js.jobs, workflow)
	}
}
