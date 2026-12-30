// SPDX-License-Identifier: GPL-3.0-or-later

// Package scan runs the due workflows once.
package scan

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/scand/actions"
	"github.com/bassosimone/sonda/internal/scand/ingestclient"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
	"github.com/bassosimone/sonda/internal/scand/journal"
	"github.com/bassosimone/sonda/internal/scand/scheduler"
	"github.com/bassosimone/sonda/internal/scand/spool"
	"github.com/bassosimone/sonda/internal/scand/workflows"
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
}

// NewConfig returns a [*Config] using the default paths.
func NewConfig() *Config {
	return &Config{
		EtldRuntimeDir:     config.EtldRuntimeDir,
		MeasuredRuntimeDir: config.MeasuredRuntimeDir,
		SpoolDir:           config.SpoolDir,
		StateDir:           config.ScanStateDir,
	}
}

// DisabledDir returns the directory containing the disabled workflow markers. A
// workflow is disabled when this directory contains a file with the same name.
func (c *Config) DisabledDir() string {
	return filepath.Join(c.StateDir, "disabled")
}

// idleDelay is the delay before the next run when all the workflows are disabled.
const idleDelay = time.Minute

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
	JobWriter() *journal.Buffer
	WorkflowWriter(name string) io.Writer
}

// workflow is a workflow loaded by [Run].
type workflow struct {
	Data *actions.WorkflowSpec
	Name string
}

// Run loads the workflows in store, runs, sorted by name, the enabled due
// workflows (see [Config]) and those with a pending job, and asks
// `sonda-etld` to ingest the results of each workflow.
//
// It skips, with a warning, each workflow that it cannot load.
//
// Returns an error, and a nil [*Result], when it cannot read a workflow
// directory or the `disabled` directory that exists, when it cannot load
// any workflow file (including when there is none), when it cannot connect
// to `sonda-measured`, or when it cannot update the state of a workflow.
// Otherwise, returns a [*Result] and no error.
//
// [Result.NextRun] excludes the disabled workflows. When all the workflows
// are disabled, it is one minute from now.
func Run(
	ctx context.Context,
	env *testable.Environ,
	logger *slog.Logger,
	cfg *Config,
	jobs *jobcontrol.Jobs,
	journal Journal,
	store *workflows.Store,
) (*Result, error) {
	result := &Result{}

	// 1. Load the workflows, skipping those we cannot load.
	names, err := store.List(logger)
	if err != nil {
		logger.Error("store.List", slog.Any("err", err))
		return nil, err
	}
	disabled, err := readMarkers(env, logger, cfg.DisabledDir())
	if err != nil {
		return nil, err
	}
	var specs []*workflow
	for _, name := range names {
		data, err := store.ReadSpec(name)
		if err != nil {
			logger.Warn(
				"loading workflow spec",
				slog.Any("err", err),
				slog.String("workflow", name),
			)
			result.Errors = append(result.Errors, err)
			continue
		}
		specs = append(specs, &workflow{Data: data, Name: name})
	}
	if len(specs) <= 0 {
		logger.Error("no workflow spec loaded; nothing to do.")
		return nil, errors.New("scan: no workflow spec loaded")
	}

	// 2. Open the spool, which the runners of all the workflows share.
	spoolRootDir, err := spool.NewRootDir(env, cfg.SpoolDir)
	if err != nil {
		logger.Error("spool.NewRootDir", slog.Any("err", err))
		return nil, err
	}

	// 3. Loop over all workflows syncing the state as we proceed.
	for _, spec := range specs {
		state, err := store.ReadState(spec.Name)
		if err != nil {
			logger.Warn("store.ReadState", slog.Any("err", err))
			// continue with the zero state
		}
		scheduled := !disabled[spec.Name] && state.NextRun.Before(time.Now())
		runCtx, job, ok := jobs.Start(ctx, spec.Name, scheduled)
		if !ok {
			continue
		}

		// Connect to the ptnop server, using one connection for all the
		// steps of this workflow.
		//
		// We connect before updating the state, which moves NextRun forward, so that
		// the workflow remains due when the server is not running.
		ptnopSocket := filepath.Join(cfg.MeasuredRuntimeDir, ptnoprpc.SocketName)
		uconn, err := unixrpc.DialUnix(ctx, env, ptnopSocket)
		if err != nil {
			logger.Error("connecting to the ptnop server", slog.Any("err", err))
			jobs.Done(job)
			return nil, err
		}
		ptnopConn := ptnoprpc.NewClientConn(uconn)

		// Update the state before running, so that a crash does not cause the
		// workflow to run again at once. On failure, do not run the workflow.
		if err := updateTimes(store, spec); err != nil {
			logger.Error("store.UpdateState", slog.Any("err", err))
			ptnopConn.Close()
			jobs.Done(job)
			return nil, err
		}

		// A single runner per loop to collect the spans per workflow
		// such that we ingest them as soon as the workflow is done.
		runner := actions.NewWorkflowRunner(spoolRootDir)

		// Construct a `measured` using `tee` to get a copy of the events.
		buffer := journal.JobWriter()
		jobs.SetBuffer(job, buffer)
		tee := io.MultiWriter(buffer, journal.WorkflowWriter(spec.Name))
		measured := &workflowMeasured{
			env:       env,
			ndtSocket: filepath.Join(cfg.MeasuredRuntimeDir, ndtrpc.SocketName),
			ptnop:     ptnopConn,
			tee:       teeWriterNeverFails{tee}, // for safety
		}

		// Defer acting upon the errors until we have synced the state.
		runSpecErr := runner.RunSpec(runCtx, measured, logger, spec.Data)
		ptnopConn.Close()
		buffer.Close()
		var ingestErr error
		if runCtx.Err() == nil { // do not ingest a cancelled run
			ingestErr = ingestclient.Ingest(ctx, env, logger, cfg.EtldRuntimeDir, runner, spec.Data.Triggers)
		}
		jobs.Done(job)

		// Update the state again, so that the workflow runtime does not
		// reduce the delay before the next run.
		if err := updateTimes(store, spec); err != nil {
			logger.Error("store.UpdateState", slog.Any("err", err))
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

	// 4. Compute the earliest next run time of the enabled workflows.
	result.NextRun = time.Now().Add(idleDelay)
	enabled := 0
	for _, spec := range specs {
		if disabled[spec.Name] {
			continue
		}
		state, err := store.ReadState(spec.Name)
		if err != nil {
			logger.Error("store.ReadState", slog.Any("err", err))
			return nil, err
		}
		if enabled <= 0 || state.NextRun.Before(result.NextRun) {
			result.NextRun = state.NextRun
		}
		enabled++
	}
	return result, nil
}

// updateTimes sets the last run time to now and computes the next one.
func updateTimes(store *workflows.Store, spec *workflow) error {
	return store.UpdateState(spec.Name, func(state *workflows.State) {
		now := time.Now()
		state.LastRun = now
		state.NextRun = scheduler.NextRun(spec.Data.Cadence, now)
	})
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
