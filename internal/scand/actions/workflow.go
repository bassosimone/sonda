// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/scand/ingestclient"
	"github.com/bassosimone/sonda/internal/scand/spool"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// WorkflowSpec is the complete specification of a measurement workflow.
type WorkflowSpec struct {
	// Cadence indicates the step cadence.
	//
	// Valid values:
	//
	// - "@frequent" runs on the average every five minutes.
	// - "@hourly/4" runs on the average every 15 minutes.
	// - "@hourly" runs on the average every hour.
	// - "@daily/4" runs on the average every six hours.
	// - "@daily" runs on the average every 24 hours.
	//
	// If empty or invalid the cadence is "@daily".
	//
	// Next run times are computed using a clamped exponential distribution
	// where the cadence average documented above is used as the distribution
	// average and the clamping is between 10% and 250% of the average.
	Cadence string `yaml:"cadence"`

	// Name is the name of the workflow spec.
	Name string `yaml:"name"`

	// Steps contains the workflow steps.
	Steps []WorkflowStep `yaml:"steps"`

	// Triggers contains the names of the ETL pipelines that
	// ingest the workflow results once they are ready.
	//
	// See [ingestclient.ValidName].
	Triggers []string `yaml:"triggers"`
}

// LoadWorkflowSpec loads the [*WorkflowSpec] at the given path.
func LoadWorkflowSpec(env *testable.Environ, path string) (*WorkflowSpec, error) {
	data, err := env.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading workflow: %w", err)
	}

	var wf WorkflowSpec
	if err := yaml.Unmarshal(data, &wf); err != nil {
		return nil, fmt.Errorf("parsing workflow: %w", err)
	}
	if len(wf.Steps) <= 0 {
		return nil, fmt.Errorf("no steps")
	}

	for _, t := range wf.Triggers {
		if ok := ingestclient.ValidName(t); !ok {
			return nil, fmt.Errorf("invalid trigger name: %s", t)
		}
	}

	return &wf, nil
}

// WorkflowStep is a measurement spec within a [*WorkflowSpec].
type WorkflowStep struct {
	// Name is the human-readable step label.
	Name string `yaml:"name"`

	// Run selects the measurement action to execute (e.g., "dns-over-https").
	Run string `yaml:"run"`

	// With contains action-specific parameters.
	With ast.Node `yaml:"with"`
}

// workflowAction abstracts over measurement actions.
type workflowAction interface {
	Run(ctx context.Context, logger *slog.Logger, step *WorkflowStep) error
}

// actionConstructor is the type of the func that constructs a new [workflowAction].
type actionConstructor func(WorkflowMeasured, *WorkflowRunner) workflowAction

// WorkflowRunner runs a workflow and keeps shared state.
//
// Use [NewWorkflowRunner] to construct.
type WorkflowRunner struct {
	actions      map[string]actionConstructor
	mu           sync.Mutex
	resolvers    []netip.AddrPort
	spans        []ingestclient.CreatedSpan
	spoolRootDir *spool.RootDir
	tagm         map[string]string
	v6sup        *bool
}

// NewWorkflowRunner constructs a [*WorkflowRunner] instance.
//
// The runner resolves names by trying the resolvers in order.
func NewWorkflowRunner(rootDir *spool.RootDir, resolvers []netip.AddrPort) *WorkflowRunner {
	return &WorkflowRunner{
		actions: map[string]actionConstructor{
			"https":          newHTTPSAction,
			"dns-over-https": newDNSOverHTTPSAction,
			"dns-over-udp":   newDNSOverUDPAction,
			"ndt":            newNDTAction,
			"stun":           newSTUNAction,
		},
		mu:           sync.Mutex{},
		resolvers:    resolvers,
		spans:        []ingestclient.CreatedSpan{},
		spoolRootDir: rootDir,
		tagm:         map[string]string{},
		v6sup:        nil, // this is a tri-state and nil means: we don't know yet
	}
}

// RunSpec runs the given [WorkflowSpec].
func (r *WorkflowRunner) RunSpec(
	ctx context.Context, measured WorkflowMeasured, logger *slog.Logger, spec *WorkflowSpec) error {
	logger = logger.With("workflowName", spec.Name)
	var errv []error
	for _, step := range spec.Steps {
		if ctx.Err() != nil {
			errv = append(errv, ctx.Err())
			break
		}
		action, err := r.newAction(measured, &step)
		if err != nil {
			logger.Warn(
				"r.newAction",
				slog.String("actionName", step.Name),
				slog.Any("err", err),
			)
			continue
		}
		if err := action.Run(ctx, logger, &step); err != nil {
			errv = append(errv, err) // log message already printed
			continue
		}
	}
	return errors.Join(errv...)
}

// newAction constructs a new [workflowAction] by name.
func (r *WorkflowRunner) newAction(
	measured WorkflowMeasured, step *WorkflowStep) (workflowAction, error) {
	ctor, ok := r.actions[step.Run]
	if !ok || ctor == nil {
		return nil, fmt.Errorf("unknown action: %q", step.Run)
	}
	return newActionWrapper(ctor(measured, r)), nil
}

// actionWrapper wraps an action execution.
type actionWrapper struct {
	child workflowAction
}

// newActionWrapper creates a new [*actionWrapper].
func newActionWrapper(child workflowAction) actionWrapper {
	return actionWrapper{child: child}
}

var _ workflowAction = &actionWrapper{}

// Run implements [workflowAction].
func (a actionWrapper) Run(ctx context.Context, logger *slog.Logger, step *WorkflowStep) error {
	logger = logger.
		With("actionName", step.Name).
		With("actionRun", step.Run)
	if step.With == nil {
		logger.Warn("missingActionWith")
		return nil
	}
	logger.Info("actionStarted")
	t0 := time.Now()
	err := a.child.Run(ctx, logger, step)
	elapsed := time.Since(t0)
	emit := logger.Info
	if err != nil {
		emit = logger.Warn
	}
	emit(
		"actionDone",
		slog.Duration("elapsed", elapsed),
		slog.Any("err", err),
	)
	return err
}

// setSupportsV6 sets the value of the "supportsV6" internal variable.
func (r *WorkflowRunner) setSupportsV6(value bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.v6sup = &value
}

// supportsV6 returns whether we support IPv6 or nil if unknown.
func (r *WorkflowRunner) supportsV6() *bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.v6sup == nil {
		return nil
	}
	value := *r.v6sup
	return &value
}

// setTag sets a tag by key, overwriting any previous value.
//
// We use a map rather than a list, so that running `stun` twice in a
// workflow replaces the reflexive addresses instead of appending them.
func (r *WorkflowRunner) setTag(key, value string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tagm[key] = value
}

// tags returns the current tags as a slice of "key=value" strings.
func (r *WorkflowRunner) tags() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]string, 0, len(r.tagm))
	for k, v := range r.tagm {
		result = append(result, k+"="+v)
	}
	return result
}

// WorkflowMeasured abstracts over the sonda-measured RPCs.
type WorkflowMeasured interface {
	// DialNDT dials a new NDT connection, which the caller owns and must close.
	DialNDT(ctx context.Context) (WorkflowNDTConn, error)

	// Ptnop returns the ptnop connection, which all the steps share.
	Ptnop() WorkflowPtnopConn
}

// WorkflowNDTConn abstracts over a [*ndtrpc.ClientConn].
type WorkflowNDTConn interface {
	Close() error
	Call(ctx context.Context, req *ndtrpc.Request, events io.Writer) (*ndtrpc.Response, error)
}

// WorkflowPtnopConn abstracts over a [*ptnoprpc.ClientConn].
type WorkflowPtnopConn interface {
	Call(ctx context.Context, req *ptnoprpc.Request, body, events io.Writer) (*ptnoprpc.Response, error)
}

// runPtnopResult is the result returned by [*WorkflowRunner.runPtnop].
type runPtnopResult struct {
	ExitCode int
	SpanDir  *spool.SpanDir
}

// runPtnop runs a submeasurement using ptnop, writes its results into a new
// span, and returns the related [*runPtnopResult].
//
// We publish the span when the server ran the measurement (exit code 0 or 1),
// because a failed measurement is still data. We do not publish it on usage
// errors (exit code 2), since nothing was measured, or on transport errors,
// since the events may be truncated. Unpublished spans remain as temporary
// spans until the spool garbage collector removes them.
//
// The req.SpanID field is overwritten with the ID of the new span.
func (r *WorkflowRunner) runPtnop(ctx context.Context, conn WorkflowPtnopConn,
	logger *slog.Logger, req *ptnoprpc.Request) (*runPtnopResult, error) {
	// 1. Create a temporary span for writing the measurement results.
	tempSpanDir, err := spool.CreateTempSpanDir(r.spoolRootDir, "ptnop")
	if err != nil {
		logger.Warn("spool.CreateTempSpanDir", slog.Any("err", err))
		return nil, err
	}
	defer tempSpanDir.Close() // close the files on the failure paths
	spanID := tempSpanDir.ID()
	logger = logger.With(slog.String("spanId", spanID))

	// 2. Create the entities for the events and, if needed, the body.
	events, err := tempSpanDir.CreateEntity("stdout.txt")
	if err != nil {
		logger.Warn("tempSpanDir.CreateEntity", slog.Any("err", err))
		return nil, err
	}
	body := io.Discard
	if req.HTTPBodyFile {
		body, err = tempSpanDir.CreateEntity("body.bin")
		if err != nil {
			logger.Warn("tempSpanDir.CreateEntity", slog.Any("err", err))
			return nil, err
		}
	}

	// 3. Send the request and stream the response into the entities.
	req.SpanID = spanID
	resp, err := conn.Call(ctx, req, body, events)
	if err != nil {
		logger.Warn("conn.Call", slog.Any("err", err))
		return nil, err
	}

	// 4. Handle the errors reported by the server.
	switch resp.ExitCode {
	case 0, 1:
		logger.Debug("conn.Call", slog.Int("exitCode", resp.ExitCode), slog.String("error", resp.Error))
	case 2:
		err := fmt.Errorf("ptnoprpc: usage error: %s", resp.Error)
		logger.Warn("conn.Call", slog.Any("err", err))
		return nil, err
	default:
		err := fmt.Errorf("ptnoprpc: unexpected exit code %d", resp.ExitCode)
		logger.Warn("conn.Call", slog.Any("err", err))
		return nil, err
	}

	// 5. Publish the span and register it for ingestion.
	if err := tempSpanDir.Publish(); err != nil {
		logger.Warn("tempSpanDir.Publish", slog.Any("err", err))
		return nil, err
	}
	spanDir, err := spool.OpenSpanDir(r.spoolRootDir, "ptnop", spanID)
	if err != nil {
		logger.Warn("spool.OpenSpanDir", slog.Any("err", err))
		return nil, err
	}

	cs := ingestclient.CreatedSpan{
		DataType: spanDir.DataType(),
		SpanID:   spanDir.ID(),
	}
	r.mu.Lock()
	r.spans = append(r.spans, cs)
	r.mu.Unlock()
	logger.Debug("registeredSpanForIngestion")

	output := &runPtnopResult{
		ExitCode: resp.ExitCode,
		SpanDir:  spanDir,
	}
	return output, nil
}

// CreatedSpans returns the [ingestclient.CreatedSpan] added as part of the run.
func (r *WorkflowRunner) CreatedSpans() []ingestclient.CreatedSpan {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ingestclient.CreatedSpan{}, r.spans...)
}
