// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"net"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/safeconn"
)

// WriteFlags contains flags modifying the behavior of write functions.
type WriteFlags int

// Known [WriteFlags] flags.
const (
	// WriteFlagConnectionInfo indicates that we should send WireConnectionInfo
	// as the first message sent over the WebSocket connection.
	WriteFlagConnectionInfo = WriteFlags(1 << iota)

	// WriteFlagRandomPayload fills the payload with random data, which is
	// advisable when you are running NDT over cleartext WebSocket.
	WriteFlagRandomPayload
)

type binaryFrameGenerator struct {
	flags WriteFlags
	r     *mathrand.ChaCha8
}

func newBinaryFrameGenerator(flags WriteFlags) *binaryFrameGenerator {
	r := new(mathrand.ChaCha8)
	if flags&WriteFlagRandomPayload != 0 {
		var seed [32]byte
		rand.Read(seed[:])
		r.Seed(seed)
	}
	return &binaryFrameGenerator{flags, r}
}

func (g *binaryFrameGenerator) Generate(conn WriteConn, size uint64) []byte {
	payload := make([]byte, size)
	if g.flags&WriteFlagRandomPayload != 0 {
		io.ReadFull(g.r, payload)
	}
	return conn.PrepareBinaryFrame(payload)
}

func newConnectionInfo(conn WriteConn, mlabUUID string, startTime time.Time) *WireConnectionInfo {
	return &WireConnectionInfo{
		Client:    safeconn.RemoteAddr(conn),
		Server:    safeconn.LocalAddr(conn),
		UUID:      mlabUUID,
		StartTime: startTime,
	}
}

// WriteLoopConn is the subset of [*llws.Conn] used for writing.
type WriteConn interface {
	IncomingPingChan() <-chan struct{}
	MaybePong() error
	LocalAddr() net.Addr
	NetConn() net.Conn
	RemoteAddr() net.Addr
	PrepareBinaryFrame(payload []byte) []byte
	PrepareTextFrame(payload []byte) []byte
	WritePreparedFrame(frame []byte) error
}

// WriteLoop writes BINARY frames until an I/O error occurs. Operationally, this is how
// the client measures upload and how the server implements download.
//
// We automatically scale the message size similarly to what the ndt7 spec requires
// except that we start from a smaller initial message size.
//
// The timeStarted [time.Time] is the moment when the WebSocket was ready and is used
// to generate [WireConnectionInfo] messages if the flags require it.
//
// Being the write-path owner for tests that send data, this sidecar is also
// responsible for responding to PINGs received by the peer.
//
// The error is frequently [net.ErrClosed] or [net.ErrDeadlineExceeded] when the
// connection is closed via the context or the conn deadline expires.
func WriteLoop(conn WriteConn,
	flags WriteFlags, gen MLabUUIDGenerator, timeStarted time.Time) error {
	// Send ConnectionInfo once if configured to do so.
	if flags&WriteFlagConnectionInfo != 0 {
		mlabUUID, _ := gen.ForConn(conn.NetConn())
		frame := conn.PrepareTextFrame(runtimex.PanicOnError1(json.Marshal(WireMessage{
			ConnectionInfo: newConnectionInfo(conn, mlabUUID, timeStarted),
		})))
		if err := conn.WritePreparedFrame(frame); err != nil {
			return fmt.Errorf("FlowWriteLoop: %w", err)
		}
	}

	// Loop scaling messages until an I/O error occurs.
	var (
		g     = newBinaryFrameGenerator(flags)
		size  = uint64(MinScaledMessageSize)
		tot   uint64
		frame = g.Generate(conn, size)
	)
	for {
		if err := conn.WritePreparedFrame(frame); err != nil {
			return fmt.Errorf("FlowWriteLoop: %w", err)
		}
		tot += size
		if size <= (MaxScaledMessageSize>>1) && (tot>>4) >= size {
			size <<= 1
			frame = g.Generate(conn, size)
		}
	}
}

// CounterFlowWriteSidecar is a sidecar that runs in the background while the main
// measurement goroutine is receiving BINARY messages. For a NDT client, this is
// the download subtest. For a server, this is the upload subtest.
//
// Operationally, this sidecar function samples [*SamplingConnCounters] every
// [CounterFlowInterval], builds a [WireMessage] containing a [WireAppInfo] derived
// from the samples, and sends it to the peer using the conn.
//
// The "counter-flow" in the name hints that these are messages traveling in the
// opposite direction compared to the measurement flow.
//
// The purpose of this sidecar is to keep the peer posted about the actual speed
// at which we are receiving, which is more accurate than the upload speed seen by
// the peer, but travels across the network, which means that it always is at
// least one RTT older than the local upload speed.
//
// Being the write-path owner for tests that receive data, this sidecar is also
// responsible for responding to PINGs received by the peer.
//
// The sample0 parameter is the initial sample from [*SamplingConnCounters], which
// we use to compute the relative values inside the emitted [WireAppInfo].
//
// The flags control whether we include [WireConnectionInfo] into every message
// through the presence of the [WriteFlagConnectionInfo] flag.
func CounterFlowWriteSidecar(
	ctx context.Context,
	conn WriteConn,
	counters *SamplingConnCounters,
	flags WriteFlags,
	gen MLabUUIDGenerator,
	sample0 *ConnIOSample,
) {
	var mlabUUID string
	if flags&WriteFlagConnectionInfo != 0 {
		mlabUUID, _ = gen.ForConn(conn.NetConn())
	}

	ticker := time.NewTicker(CounterFlowInterval)
	defer ticker.Stop()

	for active := true; active; {
		select {
		case <-conn.IncomingPingChan():
			conn.MaybePong()
			continue
		case <-ctx.Done():
			active = false // Send the last sample.
		case <-ticker.C:
		}

		sample := counters.Sample()
		message := WireMessage{
			AppInfo: &WireAppInfo{
				ElapsedTime: int64(sample.Time.Sub(sample0.Time) / time.Microsecond),
				NumBytes:    sample.TotRecv - sample0.TotRecv,
			},
		}
		if flags&WriteFlagConnectionInfo != 0 {
			message.ConnectionInfo = newConnectionInfo(conn, mlabUUID, sample0.Time)
		}
		frame := conn.PrepareTextFrame(runtimex.PanicOnError1(json.Marshal(message)))
		conn.WritePreparedFrame(frame)
	}
}
