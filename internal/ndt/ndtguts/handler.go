// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/bassosimone/llws"
)

// HandlerHTTPProtocols returns the [*http.Protocols] for which
// the handling code works as intended. This list currently only
// includes "http/1.1" because websocket over "h2" means that
// we are potentially limited by "h2" flow control.
func HandlerHTTPProtocols() *http.Protocols {
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	return &protocols
}

// HandlerListener wraps a [net.Listener] to correctly setup the
// returned connection such that the following holds:
//
// 1. we wrap the returned [net.Conn] using a [*SamplingConn];
//
// 2. we enable BBR for the connection if possible.
//
// Construct using [NewHandlerListener].
type HandlerListener struct {
	p net.Listener
}

// NewHandlerListener constructs a [*HandlerListener].
func NewHandlerListener(p net.Listener) *HandlerListener {
	return &HandlerListener{p}
}

var _ net.Listener = &HandlerListener{}

// Accept implements [net.Listener].
func (h *HandlerListener) Accept() (net.Conn, error) {
	conn, err := h.p.Accept()
	if err != nil {
		return nil, err
	}
	MaybeSetConnCCA(conn, "bbr") // tolerate failure
	counters := &SamplingConnCounters{}
	samplingConn := NewSamplingConn(conn, counters)
	conn = samplingConn
	return conn, nil
}

// Addr implements [net.Listener].
func (h *HandlerListener) Addr() net.Addr {
	return h.p.Addr()
}

// Close implements [net.Listener].
func (h *HandlerListener) Close() error {
	return h.p.Close()
}

// HandlerTracer traces the events preceding the subtest.
type HandlerTracer interface {
	OnHandlerUpgradeRequestStart(req *http.Request)
	OnHandlerUpgradeRequestErr(err error)
	OnHandlerUpgradeRequestDone()
	OnHandlerHijackConnStart()
	OnHandlerHijackConnErr(err error)
	OnHandlerHijackConnDone()
	OnHandlerGetSamplingConnStart()
	OnHandlerGetSamplingConnErr(err error)
	OnHandlerGetSamplingConnDone()
	OnHandlerAcceptUpgradeRequestStart()
	OnHandlerAcceptUpgradeRequestErr(err error)
	OnHandlerAcceptUpgradeRequestDone()
	OnHandlerNewServerConnStart()
	OnHandlerNewServerConnErr(err error)
	OnHandlerNewServerConnDone()
}

// HandlerSenderTracer combines [HandlerTracer] and [SenderTracer].
type HandlerSenderTracer interface {
	HandlerTracer
	SenderTracer
}

// HandlerSenderTracerFactory constructs a new [HandlerSenderTracer].
type HandlerSenderTracerFactory interface {
	NewHandlerSenderTracer() HandlerSenderTracer
}

// DownloadSubtestHandler is the [http.Handler] for the download subtest.
//
// Assumes the server uses "http/1.1" (see [HandlerHTTPProtocols]).
//
// Use [NewDownloadSubtestHandler] to construct.
type DownloadSubtestHandler struct {
	factory HandlerSenderTracerFactory
	gen     MLabUUIDGenerator
}

// NewDownloadSubtestHandler constructs a [*DownloadSubtestHandler].
func NewDownloadSubtestHandler(
	factory HandlerSenderTracerFactory,
	gen MLabUUIDGenerator,
) *DownloadSubtestHandler {
	return &DownloadSubtestHandler{
		factory: factory,
		gen:     gen,
	}
}

// Pattern returns the pattern to use for registering with [*http.ServeMux].
func (h *DownloadSubtestHandler) Pattern() string {
	return "GET " + DownloadPath
}

var _ http.Handler = &DownloadSubtestHandler{}

// ServeHTTP implements [http.Handler].
func (h *DownloadSubtestHandler) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	tracer := h.factory.NewHandlerSenderTracer()
	handlerUpgradeAndRunSubtest(rw, req, tracer, func(
		ctx context.Context,
		conn *llws.Conn,
		flags WriteFlags,
		sconn *SamplingConn,
		tracer HandlerSenderTracer,
	) {
		SenderSubtest(ctx, conn, flags, h.gen, sconn, tracer)
	})
}

// HandlerReceiverTracer combines [HandlerTracer] and [ReceiverTracer].
type HandlerReceiverTracer interface {
	HandlerTracer
	ReceiverTracer
}

// HandlerReceiverTracerFactory constructs a new [HandlerReceiverTracer].
type HandlerReceiverTracerFactory interface {
	NewHandlerReceiverTracer() HandlerReceiverTracer
}

// UploadSubtestHandler is the [http.Handler] for the upload subtest.
//
// Assumes the server uses "http/1.1" (see [HandlerHTTPProtocols]).
//
// Use [NewUploadSubtestHandler] to construct.
type UploadSubtestHandler struct {
	factory HandlerReceiverTracerFactory
	gen     MLabUUIDGenerator
}

// NewUploadSubtestHandler constructs a [*UploadSubtestHandler].
func NewUploadSubtestHandler(
	factory HandlerReceiverTracerFactory,
	gen MLabUUIDGenerator,
) *UploadSubtestHandler {
	return &UploadSubtestHandler{
		factory: factory,
		gen:     gen,
	}
}

// Pattern returns the pattern to use for registering with [*http.ServeMux].
func (h *UploadSubtestHandler) Pattern() string {
	return "GET " + UploadPath
}

var _ http.Handler = &UploadSubtestHandler{}

// ServeHTTP implements [http.Handler].
func (h *UploadSubtestHandler) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	tracer := h.factory.NewHandlerReceiverTracer()
	handlerUpgradeAndRunSubtest(rw, req, tracer, func(
		ctx context.Context,
		conn *llws.Conn,
		flags WriteFlags,
		sconn *SamplingConn,
		tracer HandlerReceiverTracer,
	) {
		ReceiverSubtest(ctx, conn, flags, h.gen, sconn, tracer)
	})
}

func handlerUpgradeAndRunSubtest[T HandlerTracer](rw http.ResponseWriter, req *http.Request,
	tracer T, subtest func(context.Context, *llws.Conn, WriteFlags, *SamplingConn, T)) {
	// 1. Check whether the request is a valid websocket upgrade request.
	tracer.OnHandlerUpgradeRequestStart(req)
	offered, err := llws.ServerValidateUpgradeRequest(req)
	if err != nil {
		tracer.OnHandlerUpgradeRequestErr(err)
		status := http.StatusBadRequest
		if errors.Is(err, llws.ErrVersion) {
			status = http.StatusUpgradeRequired
		}
		handlerRejectUpgradeRequest(rw, status)
		return
	}
	if !offered.Contains(Subprotocol) {
		tracer.OnHandlerUpgradeRequestErr(errors.New("missing ndt7 subprotocol"))
		handlerRejectUpgradeRequest(rw, http.StatusBadRequest)
		return
	}
	tracer.OnHandlerUpgradeRequestDone()

	// 2. Hijack the HTTP connection to make the upgrade possible.
	tracer.OnHandlerHijackConnStart()
	hijacker, ok := rw.(http.Hijacker)
	if !ok {
		tracer.OnHandlerHijackConnErr(errors.New("not an http.Hijacker"))
		handlerRejectUpgradeRequest(rw, http.StatusInternalServerError)
		return
	}
	conn, rwb, err := hijacker.Hijack()
	if err != nil {
		tracer.OnHandlerHijackConnErr(err)
		handlerRejectUpgradeRequest(rw, http.StatusInternalServerError)
		return
	}
	tracer.OnHandlerHijackConnDone()
	defer conn.Close()

	// 3. Get the underlying sampling conn and fail if we cannot.
	tracer.OnHandlerGetSamplingConnStart()
	samplingConn, ok := handlerGetSamplingConn(conn)
	if !ok {
		tracer.OnHandlerGetSamplingConnErr(errors.New("no *SamplingConn in the conn chain"))
		llws.ServerRejectUpgradeRequest(rwb.Writer, http.StatusInternalServerError)
		return
	}
	tracer.OnHandlerGetSamplingConnDone()

	// 4. Respond to the upgrade request; note that we validated the subprotocol
	//    above: the only remaining failure mode here is an I/O error.
	tracer.OnHandlerAcceptUpgradeRequestStart()
	conn.SetDeadline(time.Now().Add(AcceptTimeout))
	if err := llws.ServerAcceptUpgradeRequest(rwb.Writer, req, Subprotocol); err != nil {
		tracer.OnHandlerAcceptUpgradeRequestErr(err)
		return
	}
	tracer.OnHandlerAcceptUpgradeRequestDone()
	conn.SetDeadline(time.Time{})

	// 5. Create the websocket connection. The only possible failure mode here
	//    is a non-standard client that sent data before our response.
	tracer.OnHandlerNewServerConnStart()
	wsconn, err := llws.NewServerConn(conn, rwb)
	if err != nil {
		tracer.OnHandlerNewServerConnErr(err)
		return
	}
	tracer.OnHandlerNewServerConnDone()

	// 6. Scramble the bodies when not using TLS.
	flags := WriteFlagConnectionInfo
	if req.TLS == nil {
		flags |= WriteFlagRandomPayload
	}

	// 7. Defer to the actual subtest handler.
	subtest(req.Context(), wsconn, flags, samplingConn, tracer)
}

// handlerRejectUpgradeRequest is like [llws.ServerRejectUpgradeRequest] but works
// before hijacking: like it, we always include the supported WebSocket version,
// which RFC 6455 §4.2.2 requires when rejecting an unsupported version.
func handlerRejectUpgradeRequest(rw http.ResponseWriter, statusCode int) {
	rw.Header().Set("Sec-WebSocket-Version", "13")
	rw.WriteHeader(statusCode)
}

func handlerGetSamplingConn(conn net.Conn) (*SamplingConn, bool) {
	for {
		if sconn, ok := conn.(*SamplingConn); ok {
			return sconn, true
		}
		if nc, ok := conn.(interface{ NetConn() net.Conn }); ok {
			conn = nc.NetConn()
			continue
		}
		return nil, false
	}
}
