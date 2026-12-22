// SPDX-License-Identifier: GPL-3.0-or-later

package unixrpc

import (
	"errors"
	"fmt"
	"io"
)

const (
	transferStreamStateExpected = 1 << iota
	transferStreamStateDone
)

// ErrTransferDone is a sentinel error indicating that a transfer is complete.
var ErrTransferDone = errors.New("unixrpc: transfer done")

// TransferProtocolError indicates a protocol error during a transfer.
type TransferProtocolError string

// Error implements error.
func (e TransferProtocolError) Error() string {
	return fmt.Sprintf("unixrpc: transfer protocol error: %s", string(e))
}

// TransferIOError indicates an I/O error during a transfer.
type TransferIOError struct {
	Err error
}

// Error implements error.
func (e TransferIOError) Error() string {
	return fmt.Sprintf("unixrpc: transfer i/o error: %s", e.Err.Error())
}

// Unwrap returns the underlying error.
func (e TransferIOError) Unwrap() error {
	return e.Err
}

// transferReader reads a transfer consisting of multiple expected stream types and terminated
// when all streams have terminated. This type has "sticky" errors. After an error has occurred,
// subsequent attempts at reading frames immediately fail returning the sticky error. Also,
// I/O and protocol error causes the underlying connection to be closed to interrupt other users
// of the conn that may be stuck doing I/O. The returned payload buffer is just a view into an
// internal buffer and is invalidated by subsequent calls.
type transferReader struct {
	err   error
	rbuf  [4096]byte
	rc    io.ReadCloser
	state map[uint8]int
}

func newTransferReader(rc io.ReadCloser, expected ...uint8) *transferReader {
	fr := &transferReader{
		err:   nil,
		rbuf:  [4096]byte{},
		rc:    rc,
		state: map[uint8]int{},
	}
	for _, op := range expected {
		fr.state[op] = transferStreamStateExpected
	}
	return fr
}

func (tr *transferReader) Close() error {
	return tr.rc.Close()
}

func (tr *transferReader) NextFrame() (uint8, []byte, error) {
	if tr.err != nil {
		return 0, nil, tr.err
	}

	for {
		var header [3]byte
		if _, err := io.ReadFull(tr.rc, header[:]); err != nil {
			tr.Close()
			return tr.setErr(TransferIOError{fmt.Errorf("when reading header: %w", err)})
		}

		op := header[0]
		state := tr.state[op]
		if state == 0 {
			tr.Close()
			message := fmt.Sprintf("no handler for stream '%d'", op)
			return tr.setErr(TransferProtocolError(message))
		}
		if (state & transferStreamStateDone) != 0 {
			tr.Close()
			message := fmt.Sprintf("stream '%d' is already done", op)
			return tr.setErr(TransferProtocolError(message))
		}

		var length uint16
		length = uint16(header[1]) << 8
		length |= uint16(header[2])

		if length <= 0 {
			tr.state[op] |= transferStreamStateDone
			var active int
			for _, state := range tr.state {
				if (state & transferStreamStateDone) == 0 {
					active++
				}
			}
			if active <= 0 {
				return tr.setErr(ErrTransferDone)
			}
			continue
		}

		if _, err := io.ReadFull(tr.rc, tr.rbuf[:length]); err != nil {
			tr.Close()
			return tr.setErr(TransferIOError{fmt.Errorf("when reading payload: %w", err)})
		}
		return op, tr.rbuf[:length], nil
	}
}

func (tr *transferReader) setErr(err error) (uint8, []byte, error) {
	tr.err = err
	return 0, nil, tr.err
}
