// SPDX-License-Identifier: GPL-3.0-or-later

package unixrpc

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/peercred"
	"github.com/bassosimone/sonda/internal/common/testable"
)

// DefaultMaxConns is the default value assigned to [*Server.MaxConns].
const DefaultMaxConns = 2

// DefaultIdleTimeout is the default value assigned to [*Server.IdleTimeout].
const DefaultIdleTimeout = 60 * time.Second

// DefaultRequestTimeout is the default value assigned to [*Server.RequestTimeout].
const DefaultRequestTimeout = 15 * time.Second

// DefaultWriteTimeout is the default value assigned to [*Server.WriteTimeout].
const DefaultWriteTimeout = 5 * time.Second

// Server serves local client connections typically using "unix" sockets.
//
// Use [NewServer] or [ListenUnix] to construct.
type Server struct {
	// IdleTimeout is the timeout after which an idle connection is closed. A connection is
	// considered idle when it is waiting for the next request.
	//
	// Initialized by default to be [DefaultIdleTimeout].
	//
	// Override before invoking [*Server.Serve].
	IdleTimeout time.Duration

	// Logger is the logger to use.
	//
	// It is initialized by default using [slog.Default].
	//
	// Each connection uses a child logger with the peer credentials, which
	// [*ServerRequestReader.Logger] returns to the [Handler].
	//
	// Override before invoking [*Server.Serve].
	Logger *slog.Logger

	// MaxConns is the max number of connections to serve.
	//
	// Additional connections will be closed after accept like systemd does.
	//
	// Initialized by default to be [DefaultMaxConns].
	//
	// Override before invoking [*Server.Serve].
	MaxConns int

	// RequestTimeout is the maximum time that a [Handler] is allowed to spend
	// when reading the request (both headers and body).
	//
	// Initialized by default to be [DefaultRequestTimeout].
	//
	// Override before invoking [*Server.Serve].
	RequestTimeout time.Duration

	// WriteTimeout is the timeout applied to each write on the unix conn.
	//
	// Initialized by default to be [DefaultWriteTimeout].
	//
	// Override before invoking [*Server.Serve].
	WriteTimeout time.Duration

	// listener is the managed listener.
	listener net.Listener
}

// NewServer takes ownership of listener and constructs a new [*Server].
//
// Do not use the listener again after invoking this function.
func NewServer(listener net.Listener) *Server {
	return &Server{
		IdleTimeout:    DefaultIdleTimeout,
		Logger:         slog.Default(),
		MaxConns:       DefaultMaxConns,
		RequestTimeout: DefaultRequestTimeout,
		WriteTimeout:   DefaultWriteTimeout,
		listener:       listener,
	}
}

// ListenUnix listens for "unix" connections from clients on the given socketPath.
func ListenUnix(ctx context.Context, env *testable.Environ, socketPath string) (*Server, error) {
	listener, err := env.ListenConfig.Listen(ctx, "unix", socketPath)
	if err != nil {
		return nil, err
	}
	srvr := NewServer(listener)
	return srvr, nil
}

// Serve serves connections until the context is done, and then returns nil. If
// accepting a connection fails, it generally returns the error. However, the code
// may retry accept when it detects recoverable accept errors (e.g., EMFILE and
// ENFILE when running on Unix systems).
//
// Before returning, we close the listener and wait for the active connections
// to terminate. The documented pattern to terminate this function is therefore
// canceling the context (typically, in response to SIGTERM or other signals).
func (sx *Server) Serve(ctx context.Context, handler Handler) error {
	// 1. Wait for background goroutines on exit.
	wg := &sync.WaitGroup{}
	defer func() {
		sx.Logger.Info("waiting for background goroutines to stop")
		wg.Wait()
	}()

	// 2. Close the listener when we leave the scope or the context is done.
	defer sx.listener.Close()
	stop := context.AfterFunc(ctx, func() {
		sx.listener.Close()
	})
	defer stop()

	sx.Logger.Info("serving", slog.String("addr", sx.listener.Addr().String()))
	activeConns := &atomic.Int64{}
	for {
		// 3. Accept incoming connections and make sure that being interrupted
		// by the context is not a false-positive warning.
		conn, err := acceptContext(ctx, sx.listener)
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				sx.Logger.Info("listener.Accept", slog.Any("err", cause))
				return nil
			}
			sx.Logger.Warn("listener.Accept", slog.Any("err", err))
			return err
		}

		// 4. Close the connection if we're overloaded (same behavior as systemd).
		cur := activeConns.Load()
		if overload := cur >= int64(sx.MaxConns); overload {
			sx.Logger.Warn(
				"too many client connections",
				slog.Int64("cur", cur),
				slog.Int("max", sx.MaxConns),
			)
			conn.Close()
			continue
		}

		// 5. Spawn goroutine and track the number of serving goroutines.
		activeConns.Add(1)
		wg.Go(func() {
			defer activeConns.Add(-1)
			clog := peercred.NewLogger(sx.Logger, conn)
			clog.Info("accepted connection")
			t0 := time.Now()
			nreq, err := sx.serveConn(ctx, handler, conn, clog)
			switch {
			case err == nil:
				// nothing
			case errors.Is(err, context.Cause(ctx)):
				clog.Info("serve", slog.Any("err", err))
			default:
				clog.Warn("serve", slog.Any("err", err))
			}
			clog.Info(
				"closed connection",
				slog.Duration("duration", time.Since(t0)),
				slog.Int64("requests", nreq),
			)
		})
	}
}

// Handler handles requests.
type Handler interface {
	Handle(ctx context.Context, req *ServerRequestReader)
}

// serveConn serves conn until the client closes it or an error occurs. It returns the
// number of requests passed to the [Handler], including a final request that failed.
func (sx *Server) serveConn(
	ctx context.Context, handler Handler, conn net.Conn, logger *slog.Logger) (int64, error) {
	// 1. Setup a per-conn context
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	// 2. Automatically close the conn when leaving the scope or the context chain is done
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() {
		conn.Close()
	})
	defer stop()

	// 3. Cancel the context when writing a response frame fails, because
	// the client is gone, and the handler should stop working for nobody.
	// The frame writer closes the conn on any write error (see frame.go).
	bconn := newBufConn(conn, sx.WriteTimeout)
	fconn := &cancelOnCloseConn{bufConn: bconn, cancel: cancel}
	var nreq int64
	for {
		// 4. make sure we're still in the game.
		bconn.SetReadDeadline(time.Now().Add(sx.IdleTimeout))
		if _, err := bconn.Peek(1); err != nil {
			if errors.Is(err, io.EOF) {
				return nreq, nil
			}
			return nreq, causeOrError(ctx, err)
		}

		// 5. Set context for interacting with the handler.
		var (
			events   = newFrameWriteCloser(fconn, frameResponseEvents)
			respBody = newFrameWriteCloser(fconn, frameResponseBody)
			trailer  = newFrameWriteCloser(fconn, frameResponseTrailer)
		)
		srr := &ServerRequestReader{
			already:   false,
			cds:       bconn,
			didfinish: false,
			events:    events,
			logger:    logger,
			respBody:  respBody,
			tr:        newTransferReader(bconn, frameRequestHeader, frameRequestBody),
			trailer:   trailer,
		}

		// 6. Defer to the configured handler.
		bconn.SetReadDeadline(time.Now().Add(sx.RequestTimeout))
		handler.Handle(ctx, srr)
		nreq++

		// 7. Make sure that the handler did finish reading.
		if !srr.didfinish {
			return nreq, TransferProtocolError("handler did not finish reading")
		}

		// 8. Make sure that all streams are properly terminated.
		if err := serverCloseAll(events, respBody, trailer); err != nil {
			return nreq, causeOrError(ctx, err)
		}
	}
}

// cancelOnCloseConn is a [*bufConn] that cancels a context, using the
// error as the cause, when the frame writer closes it after an error.
type cancelOnCloseConn struct {
	*bufConn
	cancel context.CancelCauseFunc
}

// CloseWithError implements [frameWriteCloserConn].
func (c *cancelOnCloseConn) CloseWithError(err error) error {
	c.cancel(err)
	return c.bufConn.Close()
}

type connDeadlineSetter interface {
	SetReadDeadline(time.Time) error
}

// ErrAlreadyRead indicates that [*ServerRequestReader.Read] has already been called.
var ErrAlreadyRead = errors.New("unixrpc: already read")

// ServerRequestReader allows reading the client request.
type ServerRequestReader struct {
	already   bool
	cds       connDeadlineSetter
	didfinish bool
	events    *frameWriteCloser
	logger    *slog.Logger
	respBody  *frameWriteCloser
	tr        *transferReader
	trailer   *frameWriteCloser
}

// Logger returns the connection logger, which carries the peer credentials.
func (srr *ServerRequestReader) Logger() *slog.Logger {
	return srr.logger
}

// Read reads the request header and body into the provided [io.Writer] and returns
// the [*ResponseWriter] for sending the response. Subsequent invocations fail with
// [ErrAlreadyRead].
func (srr *ServerRequestReader) Read(
	ctx context.Context, header, body io.Writer) (*ResponseWriter, error) {
	// 1. make sure we have valid writers and we did not already read
	runtimex.Assert(header != nil && body != nil)
	if srr.already {
		return nil, ErrAlreadyRead
	}
	srr.already = true

	// 2. arrange to close the conn if the context is canceled
	stop := context.AfterFunc(ctx, func() {
		srr.tr.Close()
	})
	defer stop()

	for {
		// 3. read the next frame and handle the transfer being done.
		op, view, err := srr.tr.NextFrame()
		if err != nil {
			if errors.Is(err, ErrTransferDone) {
				srr.didfinish = true
				break
			}
			return nil, causeOrError(ctx, err)
		}

		// 4. select the destination writer
		var dest io.Writer
		switch op {
		case frameRequestHeader:
			dest = header
		default:
			runtimex.Assert(op == frameRequestBody)
			dest = body
		}

		// 5. copy into the destination writer
		if _, err := dest.Write(view); err != nil {
			srr.tr.Close()
			return nil, causeOrError(ctx, err)
		}
	}

	// 6. return the [*ServerResponseWriter] to the [Handler].
	srr.cds.SetReadDeadline(time.Time{})
	srw := &ResponseWriter{
		Events:  srr.events,
		Body:    srr.respBody,
		Trailer: srr.trailer,
	}
	return srw, nil
}

// ResponseWriter allows a [Handler] or [*ClientConn.Call] to write the response streams.
type ResponseWriter struct {
	// Events is the writer in which to write Events.
	Events io.Writer

	// Body is the the writer in which to write the body.
	Body io.Writer

	// Trailer contains the trailer to send.
	Trailer io.Writer
}

func serverCloseAll(closers ...*frameWriteCloser) error {
	for _, c := range closers {
		if err := c.Close(); err != nil {
			return err
		}
	}
	return nil
}
