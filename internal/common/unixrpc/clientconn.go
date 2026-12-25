// SPDX-License-Identifier: GPL-3.0-or-later

package unixrpc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/testable"
)

// EmptyRequestBody returns an empty body to pass to [NewClientRequest].
func EmptyRequestBody() io.Reader {
	return bytes.NewReader(nil)
}

// ClientRequest is the client's view of a request.
//
// Use [NewClientRequest] to construct.
type ClientRequest struct {
	// Header contains the JSON serialization of the response header.
	Header []byte

	// Body is the reader from which to read the body.
	Body io.Reader
}

// NewClientRequest creates a request with the given rawHeader and bodyReader.
//
// This function panics if bodyReader is nil. Use [EmptyRequestBody] for an empty body.
func NewClientRequest(rawHeader []byte, bodyReader io.Reader) *ClientRequest {
	runtimex.Assert(bodyReader != nil)
	return &ClientRequest{
		Header: rawHeader,
		Body:   bodyReader,
	}
}

// ClientConn modes the Unix connection with the local server.
//
// Use [NewClientConn] or [DialUnix] to construct.
type ClientConn struct {
	bconn *bufConn
}

// DialUnix dials the connection using the given socketPath and the "unix" protocol.
func DialUnix(ctx context.Context, env *testable.Environ, socketPath string) (*ClientConn, error) {
	conn, err := env.Dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, err
	}
	return NewClientConn(conn), nil
}

// NewClientConn takes ownership of [net.Conn] and returns a [*ClientConn].
//
// You must not use the [net.Conn] after invoking this method.
func NewClientConn(conn net.Conn) *ClientConn {
	return &ClientConn{bconn: newBufConn(conn, 0 /* no write timeout */)}
}

// Close closes the underlying [net.Conn].
func (cc *ClientConn) Close() error {
	return cc.bconn.Close()
}

// LocalAddr returns the underlying [net.Conn] local address.
func (cc *ClientConn) LocalAddr() net.Addr {
	return cc.bconn.LocalAddr()
}

// RemoteAddr returns the underlying [net.Conn] remote address.
func (cc *ClientConn) RemoteAddr() net.Addr {
	return cc.bconn.RemoteAddr()
}

// SetDeadline sets the underlying [net.Conn] deadline.
func (cc *ClientConn) SetDeadline(d time.Time) error {
	return cc.bconn.SetDeadline(d)
}

// SetReadDeadline sets the underlying [net.Conn] read deadline.
func (cc *ClientConn) SetReadDeadline(d time.Time) error {
	return cc.bconn.SetReadDeadline(d)
}

// SetWriteDeadline sets the underlying [net.Conn] write deadline.
func (cc *ClientConn) SetWriteDeadline(d time.Time) error {
	return cc.bconn.SetWriteDeadline(d)
}

// WriteRequest writes the request and returns a [*ClientResponse] to read the response. If the
// context is canceled while this function is running, the connection is closed.
func (cc *ClientConn) WriteRequest(ctx context.Context, req *ClientRequest) (*ClientResponse, error) {
	// 1. arrange to close the conn if the context is canceled
	stop := context.AfterFunc(ctx, func() {
		cc.Close()
	})
	defer stop()

	// 2. transfer the request header
	if err := cc.transfer(bytes.NewReader(req.Header), frameRequestHeader); err != nil {
		cc.Close()
		return nil, causeOrError(ctx, err)
	}

	// 3. transfer the request body
	if err := cc.transfer(req.Body, frameRequestBody); err != nil {
		cc.Close()
		return nil, causeOrError(ctx, err)
	}

	// 4. prepare and return the response
	resp := &ClientResponse{
		already: false,
		tr:      newTransferReader(cc.bconn, frameResponseEvents, frameResponseBody, frameResponseTrailer),
	}
	return resp, nil
}

func (cc *ClientConn) transfer(r io.Reader, op uint8) error {
	wc := newFrameWriteCloser(cc.bconn, op)
	if _, err := io.Copy(wc, r); err != nil {
		return err
	}
	return wc.Close()
}

// ClientResponse is the response returned by [*ClientConn.WriteRequest].
type ClientResponse struct {
	already bool
	tr      *transferReader
}

// ErrAlreadyRead indicates that [*ClientResponse.Read] or [*ServerRequestReader.Read]
// has already been called.
var ErrAlreadyRead = errors.New("unixrpc: already read")

// Read reads the response until the whole transfer is done. The response consists of events,
// body, and trailer, written inside the respective [io.Writer] in [*ResponseWriter]. If the context
// is canceled while this function is executing, the connection is closed. Protocol or I/O errors
// cause the connection to be closed. Subsequent invocations fail with [ErrAlreadyRead].
func (cr *ClientResponse) Read(ctx context.Context, rw *ResponseWriter) error {
	// 1. make sure we have valid writers and we did not already read
	runtimex.Assert(rw != nil && rw.Events != nil && rw.Body != nil && rw.Trailer != nil)
	if cr.already {
		return ErrAlreadyRead
	}
	cr.already = true

	// 2. arrange to close the conn if the context is canceled
	stop := context.AfterFunc(ctx, func() {
		cr.tr.Close()
	})
	defer stop()

	for {
		// 3. read the next frame and handle the transfer being done.
		op, view, err := cr.tr.NextFrame()
		if err != nil {
			if errors.Is(err, ErrTransferDone) {
				return nil
			}
			return causeOrError(ctx, err)
		}

		// 5. select the destination writer
		var dest io.Writer
		switch op {
		case frameResponseEvents:
			dest = rw.Events
		case frameResponseBody:
			dest = rw.Body
		default:
			runtimex.Assert(op == frameResponseTrailer)
			dest = rw.Trailer
		}

		// 6. copy into the destination writer
		if _, err := dest.Write(view); err != nil {
			cr.tr.Close()
			return causeOrError(ctx, err)
		}
	}
}

// causeOrError assumes that err is not nil and prefers returning the context cause (which
// is more specific) to the error when there's a context cause.
func causeOrError(ctx context.Context, err error) error {
	runtimex.Assert(err != nil)
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}
