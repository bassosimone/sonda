// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/scand/ingestclient"
	"github.com/bassosimone/sonda/internal/scand/spool"
	"github.com/goccy/go-yaml"
)

// ndtAction is the action that runs an NDT test.
//
// Construct using [newNDTAction].
type ndtAction struct {
	Measured WorkflowMeasured
	Runner   *WorkflowRunner
}

// newNDTAction constructs a new [*ndtAction] instance.
func newNDTAction(measured WorkflowMeasured, runner *WorkflowRunner) workflowAction {
	return &ndtAction{
		Measured: measured,
		Runner:   runner,
	}
}

// NDTWith contains the "with" block parsed by ndt.
type NDTWith struct {
	CCA            string `yaml:"cca"`
	LocateHostname string `yaml:"locate_hostname"`
	Scheme         string `yaml:"scheme"`
}

var _ workflowAction = &ndtAction{}

// Run implements [workflowAction].
func (a *ndtAction) Run(
	ctx context.Context, logger *slog.Logger, step *WorkflowStep) error {
	// 1. Parse arguments passed to the step.
	with := step.With
	runtimex.Assert(with != nil)
	var withData NDTWith
	if err := yaml.NodeToValue(with, &withData); err != nil {
		return err
	}

	// 2. Dial a new connection, which we own for the duration of the step.
	//
	// We do not share the connection across steps because the server
	// serves a single connection at a time.
	conn, err := a.Measured.DialNDT(ctx)
	if err != nil {
		logger.Warn("a.Measured.DialNDT", slog.Any("err", err))
		return fmt.Errorf("ndt: %w", err)
	}
	defer conn.Close()

	// 3. Run the test and save its results.
	req := &ndtrpc.Request{
		CCA:            withData.CCA,
		LocateHostname: withData.LocateHostname,
		Scheme:         withData.Scheme,
	}
	if err := a.Runner.runNDT(ctx, conn, logger, req); err != nil {
		return fmt.Errorf("ndt: %w", err)
	}
	return nil
}

// runNDT runs an NDT test using the given conn and writes its results
// into a new span containing these entities:
//
// - stdout.txt: the events emitted during the test;
//
// - result.json: the [ndtrpc.Response] as a single JSON line.
//
// We publish the span when the server ran the test (exit code 0 or 1),
// because a failed test is still data. We do not publish it on usage
// errors (exit code 2), since nothing was measured, or on transport errors,
// since the events may be truncated. Unpublished spans remain as temporary
// spans until the spool garbage collector removes them.
//
// The req.SpanID field is overwritten with the ID of the new span.
func (r *WorkflowRunner) runNDT(ctx context.Context, conn WorkflowNDTConn,
	logger *slog.Logger, req *ndtrpc.Request) error {
	// 1. Create a temporary span for writing the test results.
	tempSpanDir, err := spool.CreateTempSpanDir(r.spoolRootDir, "ndt")
	if err != nil {
		logger.Warn("spool.CreateTempSpanDir", slog.Any("err", err))
		return err
	}
	defer tempSpanDir.Close() // close the files on the failure paths
	spanID := tempSpanDir.ID()
	logger = logger.With(slog.String("spanId", spanID))

	// 2. Create the entities for the events and the result.
	events, err := tempSpanDir.CreateEntity("stdout.txt")
	if err != nil {
		logger.Warn("tempSpanDir.CreateEntity", slog.Any("err", err))
		return err
	}
	result, err := tempSpanDir.CreateEntity("result.json")
	if err != nil {
		logger.Warn("tempSpanDir.CreateEntity", slog.Any("err", err))
		return err
	}

	// 3. Send the request and stream the events into their entity.
	req.SpanID = spanID
	rr, err := conn.RoundTrip(ctx, req)
	if err != nil {
		logger.Warn("conn.RoundTrip", slog.Any("err", err))
		return err
	}
	rr.Events = events
	resp, err := rr.Read(ctx)
	if err != nil {
		logger.Warn("rr.Read", slog.Any("err", err))
		return err
	}

	// 4. Handle the errors reported by the server.
	switch resp.ExitCode {
	case 0, 1:
		logger.Debug("rr.Read", slog.Int("exitCode", resp.ExitCode), slog.String("error", resp.Error))
	case 2:
		err := fmt.Errorf("ndtrpc: usage error: %s", resp.Error)
		logger.Warn("rr.Read", slog.Any("err", err))
		return err
	default:
		err := fmt.Errorf("ndtrpc: unexpected exit code %d", resp.ExitCode)
		logger.Warn("rr.Read", slog.Any("err", err))
		return err
	}

	// 5. Write the result.
	data, err := json.Marshal(resp)
	if err != nil {
		logger.Warn("json.Marshal", slog.Any("err", err))
		return err
	}
	if _, err := result.Write(append(data, '\n')); err != nil {
		logger.Warn("result.Write", slog.Any("err", err))
		return err
	}

	// 6. Publish the span and register it for ingestion.
	if err := tempSpanDir.Publish(); err != nil {
		logger.Warn("tempSpanDir.Publish", slog.Any("err", err))
		return err
	}
	cs := ingestclient.CreatedSpan{
		DataType: "ndt",
		SpanID:   spanID,
	}
	r.mu.Lock()
	r.spans = append(r.spans, cs)
	r.mu.Unlock()
	logger.Debug("registeredSpanForIngestion")
	return nil
}
