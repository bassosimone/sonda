// SPDX-License-Identifier: GPL-3.0-or-later

// Package scan runs the due workflows once.
package scan

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/scand/actions"
	"github.com/bassosimone/sonda/internal/scand/ingestclient"
	"github.com/bassosimone/sonda/internal/scand/scheduler"
	"github.com/bassosimone/sonda/internal/scand/spool"
)

// Config contains the [Run] configuration.
//
// Construct using [NewConfig].
type Config struct {
	// EtldRuntimeDir is the runtime directory containing the `sonda-etld` unix sockets.
	EtldRuntimeDir string

	// MeasuredRuntimeDir is the runtime directory containing the `sonda-measured` unix sockets.
	MeasuredRuntimeDir string

	// SpoolDir is the top-level spool directory containing the data type directories.
	SpoolDir string

	// StateDir is the state directory containing scand's state.
	StateDir string

	// WorkflowDirs contains the directories containing the `*.yml` workflow
	// files. When a file name appears in more than one directory, the file
	// in the last directory wins.
	WorkflowDirs []string
}

// NewConfig returns a [*Config] using the default paths and no workflow directories.
func NewConfig() *Config {
	return &Config{
		EtldRuntimeDir:     config.EtldRuntimeDir,
		MeasuredRuntimeDir: config.MeasuredRuntimeDir,
		SpoolDir:           config.SpoolDir,
		StateDir:           config.ScanStateDir,
		WorkflowDirs:       []string{},
	}
}

// DisabledDir returns the directory containing the disabled workflow markers. A
// workflow is disabled when this directory contains a file with the same name.
func (c *Config) DisabledDir() string {
	return filepath.Join(c.StateDir, "disabled")
}

// TriggeredDir returns the directory containing the triggered workflow markers. A
// workflow is triggered when this directory contains a file with the same name.
//
// A triggered workflow runs at the next run even when it is not due or when it
// is disabled. The run removes the marker and recomputes the next run time.
func (c *Config) TriggeredDir() string {
	return filepath.Join(c.StateDir, "triggered")
}

// Result contains the [Run] result.
type Result struct {
	// Errors contains the nonfatal errors, in the order in which they
	// occurred: workflow files that could not be loaded, failed steps,
	// and failed ingestions.
	Errors []error

	// NextRun is the earliest next run time of the loaded workflows.
	NextRun time.Time
}

// Journal records the events of the workflow runs.
type Journal interface {
	OnWorkflowRunStart(name string) io.WriteCloser
}

// Run loads the scheduler state and the `*.yml` workflow files in the
// workflow directories, sorted by name, skips the disabled ones that are
// not triggered (see [Config]), runs the due or triggered workflows in
// order, and asks `sonda-etld` to ingest the results of each workflow.
//
// It skips, with a warning, each workflow directory that does not exist
// and each workflow file that it cannot load.
//
// Returns an error, and a nil [*Result], when it cannot load the scheduler
// state, when it cannot read a workflow directory or the `disabled` or
// `triggered` directory that exists, when it cannot load any workflow file
// (including when there is none), when it cannot connect to `sonda-measured`,
// when it cannot persist the scheduler state, or when it cannot remove a
// trigger marker. Otherwise, returns a [*Result] and no error.
//
// [Result.NextRun] includes the triggered disabled workflows. Thus, the
// caller may run again when nothing is due, which is harmless.
func Run(
	ctx context.Context,
	env *testable.Environ,
	logger *slog.Logger,
	cfg *Config,
	journal Journal,
) (*Result, error) {
	result := &Result{}

	// 1. Load the scheduler state.
	statePath := filepath.Join(cfg.StateDir, "sched.json")
	state, err := scheduler.LoadState(env, statePath)
	runtimex.Assert(!(err == nil && state == nil)) // assert LoadState contract
	switch {
	case err != nil && state == nil:
		logger.Error(
			"opening scheduler state",
			slog.Any("err", err),
			slog.String("path", statePath),
		)
		return nil, err

	case err != nil && !errors.Is(err, fs.ErrNotExist):
		logger.Warn(
			"opening scheduler state",
			slog.Any("err", err),
			slog.String("path", statePath),
		)
		// continue like we succeeded
	}

	// 2. Load the workflow files, skipping those we cannot load.
	//
	// We first map each file name to its path, so that, when a file name
	// appears in more than one directory, the last directory wins. Then,
	// we remove the disabled files that are not triggered. Then, we load
	// the files sorted by name.
	paths := map[string]string{}
	for _, dir := range cfg.WorkflowDirs {
		entries, err := env.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			logger.Warn(
				"reading workflow dir",
				slog.Any("err", err),
				slog.String("path", dir),
			)
			continue
		}
		if err != nil {
			logger.Error(
				"reading workflow dir",
				slog.Any("err", err),
				slog.String("path", dir),
			)
			return nil, err
		}
		for _, dentry := range entries {
			if dentry.IsDir() || !strings.HasSuffix(dentry.Name(), ".yml") {
				continue
			}
			paths[dentry.Name()] = filepath.Join(dir, dentry.Name())
		}
	}
	disabled, err := readMarkers(env, logger, cfg.DisabledDir())
	if err != nil {
		return nil, err
	}
	triggered, err := readMarkers(env, logger, cfg.TriggeredDir())
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(disabled)) {
		if _, found := paths[name]; !found {
			continue
		}
		if triggered[name] {
			logger.Info("running triggered disabled workflow", slog.String("name", name))
			continue
		}
		logger.Info("skipping disabled workflow", slog.String("name", name))
		delete(paths, name)
	}
	var specs []*scheduler.WorkflowSpec
	for _, name := range slices.Sorted(maps.Keys(paths)) {
		entry := paths[name]
		spec, err := state.LoadWorkflowSpec(env, entry)
		if err != nil {
			logger.Warn(
				"loading workflow spec",
				slog.Any("err", err),
				slog.String("path", entry),
			)
			result.Errors = append(result.Errors, err)
			continue
		}
		specs = append(specs, spec)
	}
	if len(specs) <= 0 {
		logger.Error("no workflow spec loaded; nothing to do.")
		return nil, errors.New("scan: no workflow spec loaded")
	}

	// 3. Connect to the ptnop server, using a single connection for all the steps.
	//
	// We connect after loading the workflows, so that we still report the
	// workflow errors when the server is not running.
	ptnopSocket := filepath.Join(cfg.MeasuredRuntimeDir, ptnoprpc.SocketName)
	uconn, err := unixrpc.DialUnix(ctx, env, ptnopSocket)
	if err != nil {
		logger.Error("connecting to the ptnop server", slog.Any("err", err))
		return nil, err
	}
	ptnopConn := ptnoprpc.NewClientConn(uconn)
	defer ptnopConn.Close()

	// 4. Open the spool, which the runners of all the workflows share.
	spoolRootDir, err := spool.NewRootDir(env, cfg.SpoolDir)
	if err != nil {
		logger.Error("spool.NewRootDir", slog.Any("err", err))
		return nil, err
	}

	// 5. Loop over all workflows syncing the scheduler as we proceed.
	for _, spec := range specs {
		if !state.ShouldRun(spec) && !triggered[spec.Name] {
			continue
		}
		if err := state.WillStart(env, spec); err != nil {
			logger.Error("state.WillStart", slog.Any("err", err))
			return nil, err
		}

		// We remove the trigger marker after WillStart, so that a crash
		// in between causes at most one more run, and before running,
		// so that a trigger received during the run causes another run.
		//
		// We remove it even when we did not see it in step 2: a trigger
		// received since then is satisfied by the run that starts now.
		if err := removeTriggerMarker(env, cfg, spec.Name); err != nil {
			logger.Error("removing trigger marker", slog.Any("err", err))
			return nil, err
		}

		// A single runner per loop to collect the spans per workflow
		// such that we ingest them as soon as the workflow is done.
		runner := actions.NewWorkflowRunner(spoolRootDir)

		// Construct a `measured` using `tee` to get a copy of the events.
		tee := journal.OnWorkflowRunStart(spec.Name)
		measured := &workflowMeasured{
			env:       env,
			ndtSocket: filepath.Join(cfg.MeasuredRuntimeDir, ndtrpc.SocketName),
			ptnop:     ptnopConn,
			tee:       teeWriterNeverFails{tee}, // for safety
		}

		// Defer acting upon the errors until we have synced the state.
		runSpecErr := runner.RunSpec(ctx, measured, logger, spec.Data)
		tee.Close()
		ingestErr := ingestclient.Ingest(ctx, env, logger, cfg.EtldRuntimeDir, runner, spec.Data.Triggers)
		if err := state.DidRun(env, spec); err != nil {
			logger.Error("state.DidRun", slog.Any("err", err))
			return nil, err
		}

		// Finally account for nonfatal errors
		if err := runSpecErr; err != nil {
			// warning already printed by runner.RunSpec
			result.Errors = append(result.Errors, err)
		}
		if err := ingestErr; err != nil {
			logger.Warn("ingestclient.Ingest", slog.Any("err", err))
			result.Errors = append(result.Errors, err)
		}
	}

	// 6. Compute the earliest next run time.
	result.NextRun = state.GetOrCreateWorkflowState(specs[0]).NextRun
	for _, spec := range specs[1:] {
		if next := state.GetOrCreateWorkflowState(spec).NextRun; next.Before(result.NextRun) {
			result.NextRun = next
		}
	}
	return result, nil
}

// readMarkers returns the names of the files in the given markers
// directory. It returns an empty map when the directory does not exist.
func readMarkers(env *testable.Environ, logger *slog.Logger, dir string) (map[string]bool, error) {
	entries, err := env.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		logger.Error(
			"reading markers dir",
			slog.Any("err", err),
			slog.String("path", dir),
		)
		return nil, err
	}
	names := map[string]bool{}
	for _, dentry := range entries {
		names[dentry.Name()] = true
	}
	return names, nil
}

// removeTriggerMarker removes the trigger marker for name, if it exists.
//
// This works for markers owned by root too, because the directory
// does not have the sticky bit (see `tmpfiles.d/sonda.conf`).
func removeTriggerMarker(env *testable.Environ, cfg *Config, name string) error {
	err := env.Remove(filepath.Join(cfg.TriggeredDir(), name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
