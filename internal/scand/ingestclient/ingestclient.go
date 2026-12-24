// SPDX-License-Identifier: GPL-3.0-or-later

// Package ingestclient asks `sonda-etld` to ingest the spans created by a workflow.
package ingestclient

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/bassosimone/sonda/internal/config"
	"github.com/bassosimone/sonda/internal/etld/ingestrpc"
	"github.com/bassosimone/sonda/internal/testable"
	"github.com/bassosimone/sonda/internal/unixrpc"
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
// For each data type, in sorted order, it dials the socket returned by
// [config.EtldIngestSocketPath] for runtimeDir, sends the requests, and
// closes the connection. When it cannot compute the socket path or dial,
// it moves on to the next data type. When a request fails at the transport
// level, it also moves on to the next data type, since [unixrpc] closes the
// connection on such errors. When a pipeline returns an error, it continues
// with the next request.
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

	// 2. Group the spans by data type, keeping the creation order.
	byDataType := make(map[string][]string)
	for _, entry := range created {
		byDataType[entry.DataType] = append(byDataType[entry.DataType], entry.SpanID)
	}

	// 3. Ingest each data type, in sorted order to have stable logs.
	var errv []error
	for _, dataType := range slices.Sorted(maps.Keys(byDataType)) {
		if err := ingestDataType(ctx, env, logger, runtimeDir, dataType, byDataType[dataType], pipelines); err != nil {
			errv = append(errv, err)
		}
	}
	return errors.Join(errv...)
}

// ingestDataType ingests the spanIDs of the given dataType into the pipelines.
func ingestDataType(ctx context.Context, env *testable.Environ, logger *slog.Logger,
	runtimeDir, dataType string, spanIDs, pipelines []string) error {
	// 1. Compute the socket path, which validates the data type.
	socketPath, err := config.EtldIngestSocketPath(runtimeDir, dataType)
	if err != nil {
		return fmt.Errorf("config.EtldIngestSocketPath: %w", err)
	}

	// 2. Connect to the ingest server.
	uconn, err := unixrpc.DialUnix(ctx, env, socketPath)
	if err != nil {
		return fmt.Errorf("unixrpc.DialUnix: %s: %w", socketPath, err)
	}
	defer uconn.Close()
	conn := ingestrpc.NewClientConn(uconn)

	// 3. Send one request per span and pipeline.
	var errv []error
	for _, spanID := range spanIDs {
		for _, pipeline := range pipelines {
			resp, err := conn.RoundTrip(ctx, &ingestrpc.Request{Pipeline: pipeline, SpanID: spanID})
			if err != nil {
				// The connection is closed: give up on this data type.
				errv = append(errv, fmt.Errorf("ingestrpc.RoundTrip: %w", err))
				return errors.Join(errv...)
			}
			if resp.Error != "" {
				logger.Warn(
					"ingest failed",
					slog.String("dataType", dataType),
					slog.String("err", resp.Error),
					slog.String("pipeline", pipeline),
					slog.String("spanId", spanID),
				)
				errv = append(errv, fmt.Errorf("%s: %s: %s", pipeline, spanID, resp.Error))
				continue
			}
			logger.Info(
				"ingested",
				slog.String("dataType", dataType),
				slog.String("pipeline", pipeline),
				slog.String("spanId", spanID),
			)
		}
	}
	return errors.Join(errv...)
}
