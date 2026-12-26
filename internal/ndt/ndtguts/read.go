// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/bassosimone/llws"
	"github.com/bassosimone/runtimex"
)

// ReadConn is the subset of [*llws.Conn] used by [ReadLoop].
type ReadConn interface {
	ReadHeader() (opcode uint8, err error)
	DiscardMessage() error
	ReadMessage(w io.Writer, maxSize uint64) error
}

// ReadLoop reads and posts [*WireMessage] from the peer while also discarding
// the [llws.OpcodeBinary] messages used to load the network.
//
// Received messages are pushed in nonblocking mode to `xnotify`. This channel
// allows a party to know measurements from the other party. The channel is closed
// when leaving the scope to notify the reader that we are done.
//
// The error is [net.ErrClosed] or [os.ErrDeadlineExceeded] when the connection
// is closed via the context or the conn deadline expires; it is nil only when the
// peer has sent us a WebSocket CLOSE frame at a message boundary.
//
// This implementation is suitable to be the receiver loop for both in-flow
// and counter-flow messages. The common case assumed by this implementation
// is the discarding of [llws.OpcodeBinary] messages.
func ReadLoop(conn ReadConn, xnotify chan<- *WireMessage) error {
	// Tell the reader when we're done producing.
	defer close(xnotify)

	for {
		opcode, err := conn.ReadHeader()
		if err != nil {
			// The documentation says we do this only at a message boundary
			// so this must only happen here and not below.
			if errors.Is(err, llws.ErrConnCloseReceived) {
				return nil
			}
			return fmt.Errorf("ReadLoop: %w", err)
		}
		runtimex.Assert(opcode == llws.OpcodeText || opcode == llws.OpcodeBinary)

		if opcode == llws.OpcodeText {
			var buf bytes.Buffer
			if err := conn.ReadMessage(&buf, MaxTextMessageSize); err != nil {
				// See above comment about message boundaries
				return fmt.Errorf("ReadLoop: %w", err)
			}
			var msg WireMessage
			if err := json.Unmarshal(buf.Bytes(), &msg); err != nil {
				return fmt.Errorf("ReadLoop: %w", err)
			}
			select {
			case xnotify <- &msg:
			default: // best effort cross notification
			}
			continue
		}

		if err := conn.DiscardMessage(); err != nil {
			// See above comment about message boundaries
			return fmt.Errorf("ReadLoop: %w", err)
		}
	}
}
