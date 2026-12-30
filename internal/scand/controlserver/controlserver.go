// SPDX-License-Identifier: GPL-3.0-or-later

// Package controlserver implements [controlrpc.Handler].
package controlserver

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"

	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
	"github.com/bassosimone/sonda/internal/scand/workflows"
)

// workflowNameRegexp matches the workflow file names that we accept.
//
// It is stricter than [scan.Run], which loads any `*.yml` file, but it
// keeps the name inside the directory (e.g., it rejects "../x.yml").
var workflowNameRegexp = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*\.yml$`)

// Handler implements [controlrpc.Handler].
//
// Construct using [NewHandler].
type Handler struct {
	jobs   *jobcontrol.Jobs
	store  *workflows.Store
	wakeup chan<- struct{}
}

// NewHandler constructs a [*Handler] using the workflows in store, and
// adding the triggered jobs to jobs.
func NewHandler(jobs *jobcontrol.Jobs, store *workflows.Store, wakeup chan<- struct{}) *Handler {
	return &Handler{jobs: jobs, store: store, wakeup: wakeup}
}

var _ controlrpc.Handler = &Handler{}

// Cancel implements [controlrpc.Handler].
//
// It removes the pending job with the given ID, or cancels the running one.
// The scan does not ingest a cancelled run. This method does not wait for
// the run to stop.
//
// This method is concurrency safe.
func (h *Handler) Cancel(ctx context.Context, jobID jobcontrol.JobID) error {
	if !h.jobs.Cancel(jobID) {
		return fmt.Errorf("%w: no such pending or running job: %q", controlrpc.ErrNotFound, jobID)
	}
	return nil
}

// Disable implements [controlrpc.Handler].
//
// It updates the state of the workflow in the store. A run that is in
// progress is not affected. Then, it wakes up the scan loop, so that the
// next run sees the change and recomputes the next run time without this
// workflow.
//
// This method is concurrency safe.
func (h *Handler) Disable(ctx context.Context, workflow string) error {
	if err := h.checkWorkflowExists(workflow); err != nil {
		return err
	}
	if err := h.setEnabled(workflow, false); err != nil {
		return err
	}
	h.wakeupScanLoop()
	return nil
}

// Enable implements [controlrpc.Handler].
//
// It updates the state of the workflow in the store. Then, it
// wakes up the scan loop, so that the workflow runs at once if it is
// due. See also [*Handler.Disable].
//
// This method is concurrency safe.
func (h *Handler) Enable(ctx context.Context, workflow string) error {
	if err := h.checkWorkflowExists(workflow); err != nil {
		return err
	}
	if err := h.setEnabled(workflow, true); err != nil {
		return err
	}
	h.wakeupScanLoop()
	return nil
}

func (h *Handler) setEnabled(workflow string, enabled bool) error {
	return h.store.UpdateState(workflow, func(state *workflows.State) {
		state.Enabled = enabled
	})
}

// Jobs implements [controlrpc.Handler].
//
// This method is concurrency safe.
func (h *Handler) Jobs(ctx context.Context) ([]jobcontrol.Info, error) {
	return h.jobs.List(), nil
}

// Trigger implements [controlrpc.Handler].
//
// It adds a pending job for the workflow (see [jobcontrol.Jobs.Add]). Then, it
// wakes up the scan loop, which runs the workflow even when it is not
// due or when it is disabled. If a run is in progress, the workflow runs
// after it. This method does not wait for the workflow to run.
//
// This method is concurrency safe.
func (h *Handler) Trigger(ctx context.Context, workflow string) (controlrpc.JobInfo, error) {
	if err := h.checkWorkflowExists(workflow); err != nil {
		return controlrpc.JobInfo{}, err
	}
	jobID, state := h.jobs.Add(workflow)
	h.wakeupScanLoop()
	return controlrpc.JobInfo{JobID: jobID, State: state}, nil
}

// Workflows implements [controlrpc.Handler].
//
// It does not check whether the workflow files are valid. Like the scan
// loop, it considers a workflow with a corrupt state file disabled.
//
// This method is concurrency safe.
func (h *Handler) Workflows(ctx context.Context) ([]controlrpc.WorkflowInfo, error) {
	names, err := h.store.List(slog.New(slog.DiscardHandler))
	if err != nil {
		return nil, err
	}
	infos := make([]controlrpc.WorkflowInfo, 0, len(names))
	for _, name := range names {
		state, _ := h.store.ReadState(name) // on error, the state is zero
		infos = append(infos, controlrpc.WorkflowInfo{
			Enabled:  state.Enabled,
			LastRun:  state.LastRun,
			NextRun:  state.NextRun,
			Workflow: name,
		})
	}
	return infos, nil
}

func (h *Handler) wakeupScanLoop() {
	select {
	case h.wakeup <- struct{}{}:
	default:
		// nonblocking: this is a level trigger notification
		// to eventually unblock scand.ScanLoop
	}
}

// checkWorkflowExists returns nil when the workflow exists. Otherwise, it returns an
// error that wraps [controlrpc.ErrNotFound], or an I/O error.
//
// We check that the workflow exists, to avoid creating state files for nonexisting workflows.
func (h *Handler) checkWorkflowExists(workflow string) error {
	// 1. An invalid name cannot belong to an existing workflow.
	if !workflowNameRegexp.MatchString(workflow) {
		return fmt.Errorf("%w: invalid workflow name: %q", controlrpc.ErrNotFound, workflow)
	}

	// 2. Search the store.
	found, err := h.store.Contains(workflow)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: no such workflow: %q", controlrpc.ErrNotFound, workflow)
	}
	return nil
}
