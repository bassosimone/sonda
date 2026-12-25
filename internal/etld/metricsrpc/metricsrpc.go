// SPDX-License-Identifier: GPL-3.0-or-later

// Package metricsrpc contains the metrics RPC definitions and adapters.
//
// Each request asks the server for its Prometheus metrics. The server sends
// them as the [unixrpc] "body", using the Prometheus text format. The socket
// path selects the data type (e.g., `/run/sonda/etld/ptnop-metrics.sock`).
package metricsrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/scand/spool"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// SocketPath returns the path of the dataType metrics socket inside
// runtimeDir (e.g., `/run/sonda/etld/ptnop-metrics.sock`).
//
// Returns an error if dataType does not match [spool.NamePattern], which
// prevents dataType from selecting a path outside runtimeDir.
func SocketPath(runtimeDir, dataType string) (string, error) {
	if err := spool.ValidateName(dataType); err != nil {
		return "", err
	}
	return filepath.Join(runtimeDir, dataType+"-metrics.sock"), nil
}

// Request is the RPC request sent as the [unixrpc] "header".
type Request struct{}

// Response is the RPC response sent as the [unixrpc] "trailer".
type Response struct {
	// Error indicates the error that occurred and is empty on success.
	Error string `json:"error"`
}

// ClientConn specializes [*unixrpc.ClientConn] for RPCs.
//
// Construct using [NewClientConn].
type ClientConn struct {
	cc *unixrpc.ClientConn
}

// NewClientConn creates a new [*ClientConn].
func NewClientConn(cc *unixrpc.ClientConn) *ClientConn {
	return &ClientConn{cc: cc}
}

// Gather fetches and parses the metrics, sorted by name.
//
// The server sends no events: if it does, we discard them.
func (cc *ClientConn) Gather(ctx context.Context) ([]*dto.MetricFamily, error) {
	// 1. send the request and read the response.
	resp, err := cc.cc.WriteRequest(ctx, unixrpc.NewClientRequest(
		runtimex.PanicOnError1(json.Marshal(&Request{})),
		unixrpc.EmptyRequestBody(),
	))
	if err != nil {
		return nil, err
	}
	body, trailer := &bytes.Buffer{}, &bytes.Buffer{}
	rw := &unixrpc.ResponseWriter{
		Events:  io.Discard,
		Body:    body,
		Trailer: trailer,
	}
	if err := resp.Read(ctx, rw); err != nil {
		return nil, err
	}

	// 2. a server error means the body may be incomplete.
	var aresp Response
	if err := json.Unmarshal(trailer.Bytes(), &aresp); err != nil {
		return nil, err
	}
	if len(aresp.Error) > 0 {
		return nil, errors.New(aresp.Error)
	}

	// 3. parse the body.
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(body)
	if err != nil {
		return nil, err
	}
	var out []*dto.MetricFamily
	for _, name := range slices.Sorted(maps.Keys(families)) {
		out = append(out, families[name])
	}
	return out, nil
}

// UnixRPCHandler is a [unixrpc.Handler] for RPCs.
//
// It logs using [*unixrpc.ServerRequestReader.Logger].
//
// Construct using [NewUnixRPCHandler].
type UnixRPCHandler struct {
	// Gatherer is the [prometheus.Gatherer] to use.
	Gatherer prometheus.Gatherer
}

// NewUnixRPCHandler constructs a new [*UnixRPCHandler].
func NewUnixRPCHandler(gatherer prometheus.Gatherer) *UnixRPCHandler {
	return &UnixRPCHandler{Gatherer: gatherer}
}

var _ unixrpc.Handler = &UnixRPCHandler{}

// Handle implements [unixrpc.Handler].
func (h *UnixRPCHandler) Handle(ctx context.Context, req *unixrpc.ServerRequestReader) {
	logger := req.Logger()
	header := &bytes.Buffer{}
	rw, err := req.Read(ctx, header, io.Discard)
	if err != nil {
		logger.Warn("req.Read", slog.Any("err", err))
		return
	}

	var areq Request
	if err := json.Unmarshal(header.Bytes(), &areq); err != nil {
		logger.Warn("json.Unmarshal", slog.Any("err", err))
		h.writeTrailer(logger, rw.Trailer, &Response{Error: err.Error()})
		return
	}

	var aresp Response
	if err := h.writeMetrics(rw.Body); err != nil {
		logger.Warn("writeMetrics", slog.Any("err", err))
		aresp.Error = err.Error()
	}

	h.writeTrailer(logger, rw.Trailer, &aresp)
}

// writeMetrics gathers the metrics and writes them to w using the text format.
//
// On error, w may contain part of the metrics.
func (h *UnixRPCHandler) writeMetrics(w io.Writer) error {
	families, err := h.Gatherer.Gather()
	if err != nil {
		return err
	}
	enc := expfmt.NewEncoder(w, expfmt.NewFormat(expfmt.TypeTextPlain))
	for _, family := range families {
		if err := enc.Encode(family); err != nil {
			return err
		}
	}
	if closer, ok := enc.(expfmt.Closer); ok {
		return closer.Close()
	}
	return nil
}

// writeTrailer writes the [*Response] as the [unixrpc] "trailer".
func (h *UnixRPCHandler) writeTrailer(logger *slog.Logger, w io.Writer, resp *Response) {
	data := runtimex.PanicOnError1(json.Marshal(resp))
	if _, err := w.Write(data); err != nil {
		logger.Warn("trailer.Write", slog.Any("err", err))
	}
}
