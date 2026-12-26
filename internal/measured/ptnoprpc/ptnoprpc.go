// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnoprpc contains the ptnop RPC definitions and adapters.
package ptnoprpc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
)

// SocketName is the ptnop socket name inside the `sonda-measured`
// runtime directory (e.g., `/run/sonda/measured/ptnop.sock`).
const SocketName = "ptnop.sock"

// UsageErrorPrefix is the prefix the server adds to errors
// that indicate that a usage error occurred.
const UsageErrorPrefix = "usage error: "

// Request is the RPC request sent as the [unixrpc] "header".
type Request struct {
	// ALPN configures the TLS application-level protocol negotiation extension.
	ALPN []string `json:"alpn"`

	// AddrPort is the IPv4/IPv6 endpoint to use.
	AddrPort string `json:"addrPort"`

	// DNSQueryName is the name to query for.
	DNSQueryName string `json:"dnsQueryName"`

	// DNSQueryType is the query type.
	DNSQueryType string `json:"dnsQueryType"`

	// HTTPBodyFile sends the HTTP response body as the [unixrpc] "body". The
	// default is to discard the body. Only the http and https pipelines use it.
	HTTPBodyFile bool `json:"httpBodyFile"`

	// HTTPHeaders contains the HTTP headers to use.
	HTTPHeaders []string `json:"httpHeaders"`

	// HTTPHost is the HTTP host to use.
	HTTPHost string `json:"httpHost"`

	// HTTPMaxResponseBodySize caps the maximum response body size. The zero value
	// disables capping the body. We recommend using this feature when scanning
	// several URLs, to reduce the bandwith consumption.
	HTTPMaxResponseBodySize int64 `json:"httpMaxResponseBodySize"`

	// HTTPMethod is the HTTP method to use.
	HTTPMethod string `json:"httpMethod"`

	// HTTPResponseBodyTimeoutIsOK tolerates a timeout reading a body. This feature
	// is useful when measuring the download speed until a timeout.
	HTTPResponseBodyTimeoutIsOK bool `json:"httpResponseBodyTimeoutIsOk"`

	// HTTPScheme is the HTTP scheme to use.
	HTTPScheme string `json:"httpScheme"`

	// Optimize allows optimizing the generated events.
	//
	// The default (empty) implies no optimization: all events are emitted.
	//
	// The "size" value optimizes the events to reduce the logs size by omitting
	// less important events. The specifics will vary, but using "size" guarantees
	// that at least the following events are present with all their keys:
	//
	//   - closeDone
	//   - connectDone
	//   - dnsExchangeDone
	//   - dnsResponse
	//   - httpBodyStreamDone
	//   - httpRoundTripDone
	//   - sondaDnsRecordsA
	//   - sondaDnsRecordsAAAA
	//   - sondaPtnopRunContext
	//   - stunBindingResult
	//   - tlsHandshakeDone
	//
	// The "speed" value is like "size" but also includes:
	//
	//   - readDone
	//   - writeDone
	//
	// To reduce the volume, we decimate successful events and we
	// ensure to always include events carrying errors.
	Optimize string `json:"optimize"`

	// Pipeline selects the measurement pipeline to run (e.g. "dns-over-udp").
	Pipeline string `json:"pipeline"`

	// SNI configures the TLS server-name-indication extension.
	SNI string `json:"sni"`

	// SpanID is the span ID to add to each event as "spanId". An empty value
	// means no span ID. Otherwise, it must pass [ValidateSpanID].
	SpanID string `json:"spanId"`

	// Tags includes additional KEY=VALUE tags inside the events. Each tag must
	// pass [ValidateTag]. When a key repeats, the last value wins.
	Tags []string `json:"tags"`

	// Timeout caps the measurement runtime. A zero value implies
	// using the server default measurement timeout.
	Timeout int64 `json:"timeout"`

	// URLPath configures the URL path to use.
	URLPath string `json:"urlPath"`

	// URLQuery configures the URL query to use.
	URLQuery string `json:"urlQuery"`
}

// Response is the RPC response sent as the [unixrpc] "trailer".
type Response struct {
	// Error indicates the error that occurred and is empty on success.
	Error string `json:"error"`

	// ExitCode is 0 on success, 1 on measurement error and 2 on usage error.
	ExitCode int `json:"exitCode"`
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
	prr := &ResponseReader{
		Events: io.Discard,
		Body:   io.Discard,
		resp:   resp,
	}
	return prr, nil
}

// ResponseReader allows reading the RPC response.
//
// Typically returned by [*ClientConn.RoundTrip].
type ResponseReader struct {
	// Events is [io.Discard] by default.
	//
	// Override before calling [*ResponseReader.Read] to record the events.
	Events io.Writer

	// Body is [io.Discard] by default.
	//
	// Override before calling [*ResponseReader.Read] to record the body.
	Body io.Writer

	// resp is the underlying [unixrpc] response.
	resp *unixrpc.ClientResponse
}

// Read reads the RPC [*Response].
func (prr *ResponseReader) Read(ctx context.Context) (*Response, error) {
	trailer := &bytes.Buffer{}
	rw := &unixrpc.ResponseWriter{
		Events:  prr.Events,
		Body:    prr.Body,
		Trailer: trailer,
	}
	if err := prr.resp.Read(ctx, rw); err != nil {
		return nil, err
	}
	var resp Response
	if err := json.Unmarshal(trailer.Bytes(), &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Handler is a handler for RPCs.
type Handler interface {
	Handle(ctx context.Context, req *Request, body, events io.Writer) error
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
	if err := h.Handler.Handle(ctx, &areq, rw.Body, rw.Events); err != nil {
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
