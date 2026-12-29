// SPDX-License-Identifier: GPL-3.0-or-later

package unixrpc

import (
	"errors"
	"fmt"
	"io"

	"github.com/bassosimone/runtimex"
)

const (
	frameRequestHeader = uint8(iota + 1)
	frameRequestBody
	frameResponseEvents
	frameResponseBody
	frameResponseTrailer
)

// ErrFrameStreamClosed indicates that you attempted to write a stream after a close.
var ErrFrameStreamClosed = errors.New("unixrpc: write on a closed frame stream")

// WriteFrameIOError is an I/O error occurred while writing frames.
type WriteFrameIOError struct {
	Err error
}

// Error implements error.
func (e WriteFrameIOError) Error() string {
	return fmt.Sprintf("unixrpc: write frame i/o error: %s", e.Err.Error())
}

// Unwrap returns the underlying error.
func (e WriteFrameIOError) Unwrap() error {
	return e.Err
}

// frameWriteCloser emits the data passed to [*frameWriteCloser.Write] as a sequence of frames
// of the type provided to [newFrameWriteCloser]. Calling [*frameWriteCloser.Close] does not
// close the underlying connection, but terminates the frames stream. After calling Close, any
// subsequent write attempt fails with [ErrFrameStreamClosed]. Close instead has sticky behavior:
// after the first invocation, it keeps returning the same error. Any I/O error also causes
// closing the underlying connection to interrupt other pending I/O attempts.
type frameWriteCloser struct {
	cerr error
	bc   frameWriteCloserConn
	gone bool
	t    uint8
}

type frameWriteCloserConn interface {
	io.Writer
	CloseWithError(err error) error
	Flush() error
	LockWrite()
	UnlockWrite()
}

func newFrameWriteCloser(bc frameWriteCloserConn, op uint8) *frameWriteCloser {
	return &frameWriteCloser{
		cerr: nil,
		bc:   bc,
		gone: false,
		t:    op,
	}
}

var _ io.WriteCloser = &frameWriteCloser{}

func (w *frameWriteCloser) Write(b []byte) (int, error) {
	w.bc.LockWrite()
	defer w.bc.UnlockWrite()
	if w.gone { // inside the barrier
		return 0, ErrFrameStreamClosed
	}
	var total int
	for len(b) > 0 {
		left := min(len(b), 4096)
		if _, err := w.writeFrameLocked(b[:left]); err != nil {
			return total, err
		}
		total += left
		b = b[left:]
	}
	return total, nil
}

func (w *frameWriteCloser) writeFrameLocked(b []byte) (int, error) {
	runtimex.Assert(len(b) <= 4096)
	var header [3]byte
	header[0] = w.t
	header[1] = uint8((len(b) >> 8) & 0xff)
	header[2] = uint8(len(b) & 0xff)
	if _, err := w.bc.Write(header[:]); err != nil {
		err = WriteFrameIOError{err}
		w.bc.CloseWithError(err)
		return 0, err
	}
	if _, err := w.bc.Write(b); err != nil {
		err = WriteFrameIOError{err}
		w.bc.CloseWithError(err)
		return 0, err
	}
	if err := w.bc.Flush(); err != nil {
		err = WriteFrameIOError{err}
		w.bc.CloseWithError(err)
		return 0, err
	}
	return len(b), nil
}

func (w *frameWriteCloser) Close() error {
	w.bc.LockWrite()
	defer w.bc.UnlockWrite()
	if w.gone { // inside the barrier
		return w.cerr
	}
	w.gone = true
	_, w.cerr = w.writeFrameLocked(nil)
	return w.cerr
}
