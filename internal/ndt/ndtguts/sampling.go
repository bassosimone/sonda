// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"math/rand/v2"
	"net"
	"sync/atomic"
	"time"

	"github.com/bassosimone/sockopt"
)

// Sampling constants.
const (
	// AverageSamplingInterval is the average interval between two samples.
	AverageSamplingInterval = 250 * time.Millisecond

	// CounterFlowInterval is the interval between consecutive counter-flow messages.
	CounterFlowInterval = time.Second

	// ExpectedSamplingDuration is the expected duration of the sampling period.
	ExpectedSamplingDuration = SubtestDuration + CloseTimeout

	// ExpectedNumSamples is the expected number of samples in the sampling period.
	ExpectedNumSamples = int64(ExpectedSamplingDuration / AverageSamplingInterval)
)

// NextSamplingDelay returns the delay after which to sample again.
//
// We extract the delay from a clamped exponential distribution with:
//
//   - [AverageSamplingInterval] as the average
//
//   - 10% of the average as the lower bound (roughly p10 of the distribution)
//
//   - 250% of the average as the upper bound (roughly p90)
//
// The unclamped exponential distribution guarantees PASTA. We clamp
// it to avoid unreasonably small or large delays.
func NextSamplingDelay() time.Duration {
	const (
		expected = float64(AverageSamplingInterval)
		clampLow = expected / 10
		clampHi  = expected * 2.5
	)
	sample := rand.ExpFloat64() * expected
	return time.Duration(max(clampLow, min(clampHi, sample)))
}

// SamplingConnCounters contains counters updated by [*SamplingConn].
//
// The zero value is ready to use.
type SamplingConnCounters struct {
	TotRecv atomic.Int64
	TotSent atomic.Int64
}

// Sample returns a [*ConnIOSample] by reading the counters and the current time.
func (c *SamplingConnCounters) Sample() *ConnIOSample {
	return &ConnIOSample{
		Time:    time.Now(),
		TotRecv: c.TotRecv.Load(),
		TotSent: c.TotSent.Load(),
	}
}

// SamplingConn is a [net.Conn] updating [*SamplingConnCounters].
//
// Construct using [NewSamplingConn].
type SamplingConn struct {
	conn     net.Conn
	counters *SamplingConnCounters
}

// NewSamplingConn returns a new [*SamplingConn].
func NewSamplingConn(conn net.Conn, counters *SamplingConnCounters) *SamplingConn {
	return &SamplingConn{
		conn:     conn,
		counters: counters,
	}
}

// SamplingConnCounters returns the underlying [*SamplingConnCounters].
func (c *SamplingConn) SamplingConnCounters() *SamplingConnCounters {
	return c.counters
}

// NetConn returns the underlying [net.Conn].
func (c *SamplingConn) NetConn() net.Conn {
	return c.conn
}

var _ net.Conn = &SamplingConn{}

// Close implements [net.Conn].
func (c *SamplingConn) Close() error {
	return c.conn.Close()
}

// LocalAddr implements [net.Conn].
func (c *SamplingConn) LocalAddr() net.Addr {
	return c.conn.LocalAddr()
}

// Read implements [net.Conn].
func (c *SamplingConn) Read(buff []byte) (int, error) {
	count, err := c.conn.Read(buff)
	c.counters.TotRecv.Add(int64(max(0, count)))
	return count, err
}

// RemoteAddr implements [net.Conn].
func (c *SamplingConn) RemoteAddr() net.Addr {
	return c.conn.RemoteAddr()
}

// SetDeadline implements [net.Conn].
func (c *SamplingConn) SetDeadline(t time.Time) error {
	return c.conn.SetDeadline(t)
}

// SetReadDeadline implements [net.Conn].
func (c *SamplingConn) SetReadDeadline(t time.Time) error {
	return c.conn.SetReadDeadline(t)
}

// SetWriteDeadline implements [net.Conn].
func (c *SamplingConn) SetWriteDeadline(t time.Time) error {
	return c.conn.SetWriteDeadline(t)
}

// Write implements [net.Conn].
func (c *SamplingConn) Write(data []byte) (int, error) {
	count, err := c.conn.Write(data)
	c.counters.TotSent.Add(int64(max(0, count)))
	return count, err
}

// ConnIOSample is a sample from [*SamplingConnCounters].
type ConnIOSample struct {
	Time    time.Time
	TotRecv int64
	TotSent int64
}

// ConnIOSamplingSidecar collects [ConnIOSample] using [NextSamplingDelay] to
// schedule subsequent samplings, until the context is done.
//
// Sample stats are pushed in nonblocking mode to `xnotify`, which is closed
// when leaving the scope to terminate the reading loop.
func ConnIOSamplingSidecar(
	ctx context.Context,
	counters *SamplingConnCounters,
	xnotify chan<- *ConnIOSample,
) {
	// Collect the first sample.
	ticker := time.NewTicker(time.Nanosecond)
	defer ticker.Stop()

	// Tell the reader when we're done producing.
	defer close(xnotify)

	for active := true; active; {
		select {
		case <-ctx.Done():
			active = false // Collect the final sample.
		case <-ticker.C:
			ticker.Reset(NextSamplingDelay())
		}

		select {
		case xnotify <- counters.Sample():
		default: // Best effort cross notification.
		}
	}
}

// KernelStatsSample contains timestamped kernel stats.
//
// BBRInfo and TCPInfo are nil when collecting samples for them fails.
type KernelStatsSample struct {
	BBRInfo *sockopt.BBRInfo
	TCPInfo *sockopt.TCPInfo
	Time    time.Time
}

// KernelSamplingSidecar is like [ConnIOSamplingSidecar] but samples kernel variables
// on systems that support such sampling (currently only Linux).
func KernelSamplingSidecar(
	ctx context.Context,
	conn net.Conn,
	xnotify chan<- *KernelStatsSample,
) {
	kernelSamplingSidecar(ctx, conn, xnotify)
}
