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

// Pending returns the names of the workflows with a pending job. The caller
// owns the returned map, which does not change when the jobs change.
//
// This method is concurrency safe.
func (js *Jobs) Pending() map[string]bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	names := make(map[string]bool, len(js.jobs))
	for name, job := range js.jobs {
		if !job.running {
			names[name] = true
		}
	}
	return names
}

// Start marks the job for workflow as running, creating it if needed, and
// returns a context for the run. The caller must call [*Jobs.Done].
//
// This method is concurrency safe.
func (js *Jobs) Start(ctx context.Context, workflow string) (context.Context, *Job) {
	js.mu.Lock()
	defer js.mu.Unlock()
	job, found := js.jobs[workflow]
	if !found {
		job = &Job{Workflow: workflow, running: false, cancel: nil}
		js.jobs[workflow] = job
	}
	runtimex.Assert(!job.running)
	job.running = true
	ctx, job.cancel = context.WithCancel(ctx)
	return ctx, job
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
