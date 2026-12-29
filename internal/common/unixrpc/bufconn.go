// SPDX-License-Identifier: GPL-3.0-or-later

package unixrpc

import (
	"bufio"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// withWriteTimeoutConn is a [net.Conn] wrapper enforcing a write timeout at a low level
// thus bypassing the buffering layer used by [bufConn].
type withWriteTimeoutConn struct {
	net.Conn
	wt time.Duration
}

func (c withWriteTimeoutConn) Write(b []byte) (int, error) {
	if c.wt > 0 {
		c.SetWriteDeadline(time.Now().Add(c.wt))
	}
	return c.Conn.Write(b)
}

// bufConn is a [net.Conn] where I/O goes through [*bufio.Reader] and [*bufio.Writer]. As soon
// as [*bufConn.Close] is called, subsequent buffered I/O operations fail. There is optional write
// locking, which we use to ensure that concurrent writers do not garble frames.
type bufConn struct {
	br   *bufio.Reader
	bw   *bufio.Writer
	gone atomic.Bool
	uc   net.Conn
	wmu  sync.Mutex
}

func newBufConn(conn net.Conn, writeTimeout time.Duration) *bufConn {
	conn = withWriteTimeoutConn{Conn: conn, wt: writeTimeout}
	return &bufConn{
		br:   bufio.NewReader(conn),
		bw:   bufio.NewWriter(conn),
		gone: atomic.Bool{},
		uc:   conn,
		wmu:  sync.Mutex{},
	}
}

var _ net.Conn = &bufConn{}

// CloseWithError closes the conn. The error says why: we ignore it here,
// but [*cancelOnCloseConn] uses it.
func (c *bufConn) CloseWithError(err error) error {
	return c.Close()
}

// Close implements [net.Conn].
func (c *bufConn) Close() error {
	c.gone.Store(true)
	return c.uc.Close()
}

// Flush flushes the buffer.
func (c *bufConn) Flush() error {
	if c.gone.Load() {
		return net.ErrClosed
	}
	return c.bw.Flush()
}

// LocalAddr implements [net.Conn].
func (c *bufConn) LocalAddr() net.Addr {
	return c.uc.LocalAddr()
}

// LockWrite locks the mutex used to serialize concurrent writers.
//
// Note that [*bufConn.Write] itself is unlocked and consumers need to coordinate
// with proper locking around the mutex.
func (c *bufConn) LockWrite() {
	c.wmu.Lock()
}

// Peek calls [*bufio.Reader.Peek] on the underlying [*bufio.Reader].
func (c *bufConn) Peek(n int) ([]byte, error) {
	if c.gone.Load() {
		return nil, net.ErrClosed
	}
	return c.br.Peek(n)
}

// Read implements [net.Conn].
func (c *bufConn) Read(b []byte) (int, error) {
	if c.gone.Load() {
		return 0, net.ErrClosed
	}
	return c.br.Read(b)
}

// RemoteAddr implements [net.Conn].
func (c *bufConn) RemoteAddr() net.Addr {
	return c.uc.RemoteAddr()
}

// SetDeadline implements [net.Conn].
func (c *bufConn) SetDeadline(t time.Time) error {
	return c.uc.SetDeadline(t)
}

// SetReadDeadline implements [net.Conn].
func (c *bufConn) SetReadDeadline(t time.Time) error {
	return c.uc.SetReadDeadline(t)
}

// SetWriteDeadline implements [net.Conn].
func (c *bufConn) SetWriteDeadline(t time.Time) error {
	return c.uc.SetWriteDeadline(t)
}

// UnlockWrite unlocks the mutex used to serialize concurrent writers.
//
// Note that [*bufConn.Write] itself is unlocked and consumers need to coordinate
// with proper locking around the mutex.
func (c *bufConn) UnlockWrite() {
	c.wmu.Unlock()
}

// Write implements [net.Conn].
func (c *bufConn) Write(b []byte) (int, error) {
	if c.gone.Load() {
		return 0, net.ErrClosed
	}
	return c.bw.Write(b)
}
