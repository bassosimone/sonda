// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnopserver implements the ptnop RPC server.
package ptnopserver

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
)

const (
	// defaultTimeout is the pipeline timeout used when the request does not specify one.
	defaultTimeout = 30 * time.Second

	// maxTimeout is the maximum pipeline timeout a request may ask for, so that a single request
	// cannot hold the connection for too long.
	//
	// TODO(bassosimone): this timeout conflicts with [unixrpc] I/O timeout.
	maxTimeout = 5 * time.Minute
)

// Handler handles RPC requests.
//
// Construct using the [NewHandler] constructor.
type Handler struct {
	env *testable.Environ
}

// NewHandler constructs a new [*Handler].
func NewHandler(env *testable.Environ) *Handler {
	return &Handler{env}
}

var _ ptnoprpc.Handler = &Handler{}

// Handle implements [ptnoprpc.Handler].
func (h *Handler) Handle(ctx context.Context, req *ptnoprpc.Request, body io.Writer, events io.Writer) error {
	// 1. Configure the pipeline timeout.
	//
	// Note: must precede creating the HTTP request so we bound it to the deadline.
	timeout := time.Duration(req.Timeout)
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if timeout > maxTimeout {
		return fmt.Errorf(
			"%stimeout %s exceeds the maximum %s",
			ptnoprpc.UsageErrorPrefix,
			timeout,
			maxTimeout,
		)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 2. Validate the inputs first.
	input, err := newPipelineInput(ctx, h.env, req, body)
	if err != nil {
		return fmt.Errorf("%s%s", ptnoprpc.UsageErrorPrefix, err.Error())
	}

	// 3. Create the structured logger writing the measurement events.
	input.logger = newServeLogger(events, req.SpanID, req.Tags, req.Optimize)

	// 4. Write incoming request, with the effective deadline.
	deadline, _ := ctx.Deadline()
	input.logger.Info("sondaPtnopRunContext",
		slog.Time("deadline", deadline),
		slog.Any("request", req),
		slog.Time("t", time.Now()))

	// 5. Run the pipeline.
	return runPipeline(ctx, input)
}

// newServeLogger creates the JSON logger writing to w and bound to tags. When optimize
// is "size", we trim the emitted events as documented by [*ptnoprpc.Request].
//
// When optimize is "speed" we keep INFO events and decimated readDone and writeDone
// events, so that it is still possible to compute speed stats.
//
// We omit the top-level time field: library events carry their own times.
func newServeLogger(w io.Writer, spanID string, tags []string, optimize string) pipelineSLogger {
	// Configure the JSON handler.
	level := slog.LevelDebug
	if optimize == "size" {
		level = slog.LevelInfo
	}
	logger := slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if attr.Key == slog.TimeKey && len(groups) <= 0 {
				return slog.Attr{}
			}
			return attr
		},
	}))

	// Collect validated unique key/values in the tags.
	uniq := make(map[string]string)
	for _, tag := range tags {
		if key, value, ok := strings.Cut(tag, "="); ok {
			uniq[key] = value
		}
	}

	// Add the span ID, if any.
	if len(spanID) > 0 {
		logger = logger.With("spanId", spanID)
	}

	// Build logger with the unique (sorted) keys.
	for _, key := range slices.Sorted(maps.Keys(uniq)) {
		logger = logger.With(key, uniq[key])
	}

	// When optimizing for speed, use the decimating logger.
	switch optimize {
	case "speed":
		return newDecimateLogger(logger)
	default:
		return logger
	}
}
