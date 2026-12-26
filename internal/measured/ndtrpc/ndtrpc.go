// SPDX-License-Identifier: GPL-3.0-or-later

// Package ndtrpc contains the ndt RPC definitions and adapters.
package ndtrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/ndt/ndtarchival"
)

// SocketName is the ndt socket name inside the `sonda-measured`
// runtime directory (e.g., `/run/sonda/measured/ndt.sock`).
const SocketName = "ndt.sock"

// UsageErrorPrefix is the prefix the server adds to errors
// that indicate that a usage error occurred.
const UsageErrorPrefix = "usage error: "

// ValidateSpanID is like [ptnoprpc.ValidateSpanID].
func ValidateSpanID(spanID string) error {
	return ptnoprpc.ValidateSpanID(spanID)
}

// Request is the RPC request sent as the [unixrpc] "header".
type Request struct {
	// Address is the server address or domain name. When set, we do not
	// use locate and the Locate* fields have no effect.
	Address string `json:"address"`

	// CCA is the TCP congestion control algorithm (e.g., "bbr"). The
	// default (empty) is the system default. Only works on Linux.
	CCA string `json:"cca"`

	// HostHeaderOverride is the HTTP host header to use. The
	// default is to use the Address. Only used with Address.
	HostHeaderOverride string `json:"hostHeaderOverride"`

	// LocateCountry restricts the locate query to the given country.
	LocateCountry string `json:"locateCountry"`

	// LocateHostname is the locate service hostname. The default
	// is to use the production locate service.
	LocateHostname string `json:"locateHostname"`

	// LocateMachineType restricts the locate query to the given
	// machine type ("physical" or "virtual").
	LocateMachineType string `json:"locateMachineType"`

	// LocateOrg restricts the locate query to servers managed by
	// the given organization (e.g., "mlab").
	LocateOrg string `json:"locateOrg"`

	// LocateSites restricts the locate query to the given sites.
	LocateSites []string `json:"locateSites"`

	// LocateStrict causes locate to fail when there are no servers
	// in the LocateCountry.
	LocateStrict bool `json:"locateStrict"`

	// Port is the server port. Zero means deducing it from the Scheme.
	// Only used with Address: locate results carry their own port.
	Port uint16 `json:"port"`

	// SNIOverride is the TLS SNI to use. The default is to use the Address.
	// Only used with Address.
	SNIOverride string `json:"sniOverride"`

	// Scheme is the WebSocket URL scheme: "ws" (cleartext) or
	// "wss" (TLS). The default (empty) is "wss".
	Scheme string `json:"scheme"`

	// SkipVerify skips the TLS certificate verification. Only used with Address.
	SkipVerify bool `json:"skipVerify"`

	// SpanID is the span ID to add to each event as "spanId". An empty value
	// means no span ID. Otherwise, it must pass [ValidateSpanID].
	SpanID string `json:"spanId"`

	// UserAgent is the User-Agent for locate and ndt7 servers. The
	// default (empty) is a RPC-server-chosen value.
	UserAgent string `json:"userAgent"`
}

// Response is the RPC response sent as the [unixrpc] "trailer".
type Response struct {
	// Download is the download result or nil if the subtest did not start.
	Download *ndtarchival.Result `json:"download"`

	// Error indicates the error that occurred and is empty on success.
	Error string `json:"error"`

	// ExitCode is 0 on success, 1 on measurement error and 2 on usage error.
	ExitCode int `json:"exitCode"`

	// Upload is the upload result or nil if the subtest did not start.
	Upload *ndtarchival.Result `json:"upload"`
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

// RoundTrip sends the [*Request] and returns a [*ResponseReader].
func (cc *ClientConn) RoundTrip(ctx context.Context, req *Request) (*ResponseReader, error) {
	resp, err := cc.cc.WriteRequest(ctx, unixrpc.NewClientRequest(
		runtimex.PanicOnError1(json.Marshal(req)),
		unixrpc.EmptyRequestBody(),
	))
	if err != nil {
		return nil, err
	}
	rr := &ResponseReader{
		Events: io.Discard,
		resp:   resp,
	}
	return rr, nil
}

// ResponseReader allows reading the RPC response.
//
// Typically returned by [*ClientConn.RoundTrip].
type ResponseReader struct {
	// Events is [io.Discard] by default.
	//
	// Override before calling [*ResponseReader.Read] to record the events.
	Events io.Writer

	// resp is the underlying [unixrpc] response.
	resp *unixrpc.ClientResponse
}

// Read reads the RPC [*Response].
//
// We discard the [unixrpc] "body", which the server does not use.
func (rr *ResponseReader) Read(ctx context.Context) (*Response, error) {
	trailer := &bytes.Buffer{}
	rw := &unixrpc.ResponseWriter{
		Events:  rr.Events,
		Body:    io.Discard,
		Trailer: trailer,
	}
	if err := rr.resp.Read(ctx, rw); err != nil {
		return nil, err
	}
	var resp Response
	if err := json.Unmarshal(trailer.Bytes(), &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Handler is a handler for RPCs.
//
// Handle returns the subtests results, which may be nil when the
// subtests did not start, and the error that occurred, if any.
type Handler interface {
	Handle(ctx context.Context, req *Request, events io.Writer) (download, upload *ndtarchival.Result, err error)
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
		h.writeTrailer(logger, rw.Trailer, &Response{Error: UsageErrorPrefix + err.Error(), ExitCode: 2})
		return
	}

	var aresp Response
	aresp.Download, aresp.Upload, err = h.Handler.Handle(ctx, &areq, rw.Events)
	if err != nil {
		aresp.Error = err.Error()
		aresp.ExitCode = 1
		if strings.HasPrefix(err.Error(), UsageErrorPrefix) {
			aresp.ExitCode = 2
		}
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
