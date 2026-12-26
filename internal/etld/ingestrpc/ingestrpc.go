// SPDX-License-Identifier: GPL-3.0-or-later

// Package ingestrpc contains the ingest RPC definitions and adapters.
//
// Each request asks a pipeline to ingest a span of a data type, and the client
// waits for the pipeline to finish.
package ingestrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
)

// SocketName is the ingest socket name inside the `sonda-etld`
// runtime directory (e.g., `/run/sonda/etld/ingest.sock`).
const SocketName = "ingest.sock"

// Request is the RPC request sent as the [unixrpc] "header".
type Request struct {
	// DataType is the data type of the span (e.g., "ptnop").
	DataType string `json:"dataType"`

	// Pipeline is the name of the pipeline to use (e.g., "archive").
	Pipeline string `json:"pipeline"`

	// SpanID is the ID of the span to ingest.
	SpanID string `json:"spanId"`
}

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

// NewClientConn takes ownership of the [*unixrpc.ClientConn] and returns a [*ClientConn].
//
// You must not use the [*unixrpc.ClientConn] after invoking this function.
// Use [*ClientConn.Close] to close it.
func NewClientConn(cc *unixrpc.ClientConn) *ClientConn {
	return &ClientConn{cc: cc}
}

// Close closes the underlying [*unixrpc.ClientConn].
func (cc *ClientConn) Close() error {
	return cc.cc.Close()
}

// RoundTrip sends the [*Request] and reads the [*Response].
//
// The server sends no events and no body: if it does, we discard them.
func (cc *ClientConn) RoundTrip(ctx context.Context, req *Request) (*Response, error) {
	resp, err := cc.cc.WriteRequest(ctx, unixrpc.NewClientRequest(
		runtimex.PanicOnError1(json.Marshal(req)),
		unixrpc.EmptyRequestBody(),
	))
	if err != nil {
		return nil, err
	}
	trailer := &bytes.Buffer{}
	rw := &unixrpc.ResponseWriter{
		Events:  io.Discard,
		Body:    io.Discard,
		Trailer: trailer,
	}
	if err := resp.Read(ctx, rw); err != nil {
		return nil, err
	}
	var aresp Response
	if err := json.Unmarshal(trailer.Bytes(), &aresp); err != nil {
		return nil, err
	}
	return &aresp, nil
}

// Handler is a handler for RPCs.
type Handler interface {
	Handle(ctx context.Context, req *Request) error
}

// UnixRPCHandler is a [unixrpc.Handler] for RPCs.
//
// It logs using [*unixrpc.ServerRequestReader.Logger].
//
// Construct using [NewUnixRPCHandler].
type UnixRPCHandler struct {
	// Handler is the child [Handler] to use.
	Handler Handler
}

// NewUnixRPCHandler constructs a new [*UnixRPCHandler].
func NewUnixRPCHandler(handler Handler) *UnixRPCHandler {
	return &UnixRPCHandler{Handler: handler}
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
	if err := h.Handler.Handle(ctx, &areq); err != nil {
		aresp.Error = err.Error()
	}

	h.writeTrailer(logger, rw.Trailer, &aresp)
}

// writeTrailer writes the [*Response] as the [unixrpc] "trailer".
func (h *UnixRPCHandler) writeTrailer(logger *slog.Logger, w io.Writer, resp *Response) {
	data := runtimex.PanicOnError1(json.Marshal(resp))
	if _, err := w.Write(data); err != nil {
		logger.Warn("trailer.Write", slog.Any("err", err))
	}
}
