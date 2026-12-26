// SPDX-License-Identifier: GPL-3.0-or-later

// Package ingestclient asks `sonda-etld` to ingest the spans created by a workflow.
package ingestclient

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/etld/ingestrpc"
)

// CreatedSpan models a newly created span.
type CreatedSpan struct {
	// DataType describes the data type.
	DataType string `json:"dataType"`

	// SpanID is the span identifier (UUIDv7).
	SpanID string `json:"spanId"`
}

// SpansCollector abstracts a type that collects spans.
type SpansCollector interface {
	CreatedSpans() []CreatedSpan
}

// validName contains the valid pipeline names.
var validName = map[string]bool{
	"etl-ptnop-archive": true,
	"etl-ptnop-prom":    true,
}

// ValidName returns whether a pipeline name is valid.
func ValidName(value string) bool {
	return validName[value]
}

// Ingest asks `sonda-etld` to ingest each span created by runner into each
// of the given pipelines, using one request per span and pipeline.
//
// It dials the [ingestrpc.SocketName] socket inside runtimeDir, sends the
// requests in span creation order, and closes the connection. When a request
// fails at the transport level, it stops, since [unixrpc] closes the connection
// on such errors. When a pipeline returns an error, it continues with the next
// request.
//
// Returns nil when there are no pipelines or no spans. Otherwise, returns
// the joined errors, and nil if everything succeeded.
func Ingest(ctx context.Context, env *testable.Environ, logger *slog.Logger,
	runtimeDir string, runner SpansCollector, pipelines []string) error {
	// 1. Determine whether we actually need to ingest.
	if len(pipelines) <= 0 {
		return nil
	}
	created := runner.CreatedSpans()
	if len(created) <= 0 {
		return nil
	}

	// 2. Connect to the ingest server.
	socketPath := filepath.Join(runtimeDir, ingestrpc.SocketName)
	uconn, err := unixrpc.DialUnix(ctx, env, socketPath)
	if err != nil {
		return fmt.Errorf("unixrpc.DialUnix: %s: %w", socketPath, err)
	}
	defer uconn.Close()
	conn := ingestrpc.NewClientConn(uconn)

	// 3. Send one request per span and pipeline.
	var errv []error
	for _, span := range created {
		for _, pipeline := range pipelines {
			resp, err := conn.RoundTrip(ctx, &ingestrpc.Request{
				DataType: span.DataType,
				Pipeline: pipeline,
				SpanID:   span.SpanID,
			})
			if err != nil {
				// The connection is closed: give up.
				errv = append(errv, fmt.Errorf("ingestrpc.RoundTrip: %w", err))
				return errors.Join(errv...)
			}
			if resp.Error != "" {
				logger.Warn(
					"ingest failed",
					slog.String("dataType", span.DataType),
					slog.String("err", resp.Error),
					slog.String("pipeline", pipeline),
					slog.String("spanId", span.SpanID),
				)
				errv = append(errv, fmt.Errorf("%s: %s: %s", pipeline, span.SpanID, resp.Error))
				continue
			}
			logger.Info(
				"ingested",
				slog.String("dataType", span.DataType),
				slog.String("pipeline", pipeline),
				slog.String("spanId", span.SpanID),
			)
		}
	}
	return errors.Join(errv...)
}
