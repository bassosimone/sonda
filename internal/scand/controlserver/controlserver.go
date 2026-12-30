// SPDX-License-Identifier: GPL-3.0-or-later

// Package controlserver implements [controlrpc.Handler].
package controlserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
	"github.com/bassosimone/sonda/internal/scand/scan"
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
	cfg    *scan.Config
	env    *testable.Environ
	jobs   *jobcontrol.Jobs
	wakeup chan<- struct{}
}

// NewHandler constructs a [*Handler] using the workflow and state directories
// in cfg, and adding the triggered jobs to jobs. The caller must not modify
// cfg afterwards.
func NewHandler(env *testable.Environ, cfg *scan.Config,
	jobs *jobcontrol.Jobs, wakeup chan<- struct{}) *Handler {
	return &Handler{cfg: cfg, env: env, jobs: jobs, wakeup: wakeup}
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
// It creates the marker file in [scan.Config.DisabledDir]. The scan loop
// reads the markers at each run, so a run that is in progress is not
// affected. Then, it wakes up the scan loop, so that the next run sees
// the change and recomputes the next run time without this workflow.
//
// This method is concurrency safe.
func (h *Handler) Disable(ctx context.Context, workflow string) error {
	if err := h.checkWorkflowExists(workflow); err != nil {
		return err
	}
	if err := h.createMarker(h.cfg.DisabledDir(), workflow); err != nil {
		return err
	}
	h.wakeupScanLoop()
	return nil
}

// Enable implements [controlrpc.Handler].
//
// It removes the marker file from [scan.Config.DisabledDir]. Then, it
// wakes up the scan loop, so that the workflow runs at once if it is
// due. See also [*Handler.Disable].
//
// This method is concurrency safe.
func (h *Handler) Enable(ctx context.Context, workflow string) error {
	if err := h.checkWorkflowExists(workflow); err != nil {
		return err
	}
	if err := h.removeMarker(workflow); err != nil {
		return err
	}
	h.wakeupScanLoop()
	return nil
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
// We check that the workflow exists, to avoid creating markers for nonexisting workflows.
func (h *Handler) checkWorkflowExists(workflow string) error {
	// 1. An invalid name cannot belong to an existing workflow.
	if !workflowNameRegexp.MatchString(workflow) {
		return fmt.Errorf("%w: invalid workflow name: %q", controlrpc.ErrNotFound, workflow)
	}

	// 2. Search the workflow dirs.
	found, err := h.findWorkflow(workflow)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: no such workflow: %q", controlrpc.ErrNotFound, workflow)
	}
	return nil
}

// findWorkflow returns whether a workflow directory contains a regular
// file named name, skipping the directories that do not exist.
func (h *Handler) findWorkflow(name string) (bool, error) {
	for _, dir := range h.cfg.WorkflowDirs {
		entries, err := h.env.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, dentry := range entries {
			if !dentry.IsDir() && dentry.Name() == name {
				return true, nil
			}
		}
	}
	return false, nil
}

// createMarker creates the empty marker file for name inside dir, if it
// does not exist.
//
// We do not overwrite an existing marker, because the administrator may
// have created it, and scand cannot write files owned by root.
func (h *Handler) createMarker(dir, name string) error {
	if err := h.env.MkdirAll(dir, 0750); err != nil {
		return err
	}
	fp, err := h.env.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return fp.Close()
}

// removeMarker removes the marker file for name, if it exists.
//
// This works for markers owned by root too, because the directory
// does not have the sticky bit (see `tmpfiles.d/sonda.conf`).
func (h *Handler) removeMarker(name string) error {
	err := h.env.Remove(filepath.Join(h.cfg.DisabledDir(), name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
