// SPDX-License-Identifier: GPL-3.0-or-later

// Package localhttp serves HTTP to local clients.
package localhttp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/bassosimone/sonda/internal/common/peercred"
)

// Server serves HTTP on a listener.
//
// Construct using [NewServer].
type Server struct {
	// Logger is the logger to use.
	//
	// It is initialized by [NewServer] using [slog.Default].
	//
	// Override before invoking [*Server.Serve].
	Logger *slog.Logger

	// listener is the managed listener.
	listener net.Listener
}

// NewServer takes ownership of listener and constructs a new [*Server].
//
// Do not use the listener again after invoking this function.
func NewServer(listener net.Listener) *Server {
	return &Server{
		Logger:   slog.Default(),
		listener: listener,
	}
}

// Serve serves HTTP using handler until the context is done, and then returns
// nil. Otherwise, it logs and returns the error that stopped the server.
//
// When the context is done, we close the listener and all the connections
// without waiting for the active requests to complete.
func (sx *Server) Serve(ctx context.Context, handler http.Handler) error {
	// 1. Create the server.
	srvr := &http.Server{
		Handler:             handler,
		ReadTimeout:         30 * time.Second,
		ReadHeaderTimeout:   30 * time.Second,
		WriteTimeout:        30 * time.Second,
		IdleTimeout:         30 * time.Second,
		MaxHeaderBytes:      1 << 20,
		MaxHeaderValueCount: 1 << 10,
		ConnContext:         sx.connContext,
	}

	// 2. Close the server when the context is done.
	stop := context.AfterFunc(ctx, func() {
		srvr.Close()
	})
	defer stop()

	// 3. Serve until the context is done or there is an error.
	sx.Logger.Info("serving", slog.String("addr", sx.listener.Addr().String()))
	err := srvr.Serve(sx.listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	sx.Logger.Warn("srvr.Serve", slog.Any("err", err))
	return err
}

type connLoggerKey struct{}

func (sx *Server) connContext(ctx context.Context, conn net.Conn) context.Context {
	var logger *slog.Logger
	switch conn.(type) {
	case *net.UnixConn:
		logger = peercred.NewLogger(sx.Logger, conn)
	default:
		logger = sx.Logger.With(slog.String("remoteAddr", conn.RemoteAddr().String()))
	}
	return context.WithValue(ctx, connLoggerKey{}, logger)
}

// ConnLogger returns the logger of the connection that the [*Server] added
// to ctx. If there is no such logger, it returns [slog.Default].
//
// Use the request context (i.e., [*http.Request.Context]) as ctx.
func ConnLogger(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(connLoggerKey{}).(*slog.Logger); ok {
		return logger
	}
	return slog.Default()
}
