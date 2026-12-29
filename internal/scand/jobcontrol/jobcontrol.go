// SPDX-License-Identifier: GPL-3.0-or-later

// Package jobcontrol keeps track of the workflow runs that clients asked for.
//
// The jobs live in memory, so a restart of scand drops them.
package jobcontrol

import "sync"

// Job is a request to run a workflow at the next scan.
type Job struct {
	// Workflow is the workflow file name (e.g., `ndt.yml`).
	Workflow string
}

// Jobs contains the pending jobs, at most one per workflow.
//
// Construct using [NewJobs].
type Jobs struct {
	mu      sync.Mutex
	pending map[string]*Job
}

// NewJobs returns a [*Jobs] without pending jobs.
func NewJobs() *Jobs {
	return &Jobs{
		mu:      sync.Mutex{},
		pending: map[string]*Job{},
	}
}

// Add creates a pending job for workflow, unless one already exists.
//
// This method is concurrency safe.
func (js *Jobs) Add(workflow string) {
	js.mu.Lock()
	defer js.mu.Unlock()
	if _, found := js.pending[workflow]; !found {
		js.pending[workflow] = &Job{Workflow: workflow}
	}
}

// Pending returns the names of the workflows with a pending job. The caller
// owns the returned map, which does not change when the jobs change.
//
// This method is concurrency safe.
func (js *Jobs) Pending() map[string]bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	names := make(map[string]bool, len(js.pending))
	for name := range js.pending {
		names[name] = true
	}
	return names
}

// Remove removes the pending job for workflow, if it exists.
//
// This method is concurrency safe.
func (js *Jobs) Remove(workflow string) {
	js.mu.Lock()
	defer js.mu.Unlock()
	delete(js.pending, workflow)
}
