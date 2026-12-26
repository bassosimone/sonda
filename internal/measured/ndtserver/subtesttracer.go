// SPDX-License-Identifier: GPL-3.0-or-later

package ndtserver

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/bassosimone/sonda/internal/ndt/ndtarchival"
	"github.com/bassosimone/sonda/internal/ndt/ndtguts"
)

// subtestTracer implements [ndtguts.ReceiverTracer] and [ndtguts.SenderTracer]
// for a single [ndtguts.ReceiverSubtest] or [ndtguts.SenderSubtest].
//
// Use [newSubtestTracer] to construct.
type subtestTracer struct {
	logger *slog.Logger

	// mu protects the following fields.
	mu            sync.Mutex
	endTime       time.Time
	err           error
	ioSamples     []*ndtguts.ConnIOSample
	kernelSamples []*ndtguts.KernelStatsSample
	peerMessages  []*ndtguts.WireMessage
	sample0       *ndtguts.ConnIOSample

	// wg tracks the goroutines draining the channels.
	wg sync.WaitGroup
}

var (
	_ ndtguts.ReceiverTracer = &subtestTracer{}
	_ ndtguts.SenderTracer   = &subtestTracer{}
)

// newSubtestTracer creates a [*subtestTracer] where name is the subtest
// name (e.g., "download"), which we add to each event as "subtest".
func newSubtestTracer(logger *slog.Logger, name string) *subtestTracer {
	return &subtestTracer{logger: logger.With(slog.String("subtest", name))}
}

func (t *subtestTracer) subtestStart() {
	t.logger.Info("subtestStart", slog.Time("t", time.Now()))
}

func (t *subtestTracer) subtestDone() {
	t.wg.Wait() // make sure we have drained all the channels
	t.mu.Lock()
	err := t.err
	t.mu.Unlock()
	t.logger.Info("subtestDone", slog.Any("err", err), slog.Time("t", time.Now()))
}

func (t *subtestTracer) closeStart() {
	t.logger.Debug("closeStart", slog.Time("t", time.Now()))
}

func (t *subtestTracer) closeDone() {
	t.logger.Debug("closeDone", slog.Time("t", time.Now()))
}

func (t *subtestTracer) measurementStart(sample0 *ndtguts.ConnIOSample, deadline time.Time) {
	t.mu.Lock()
	t.sample0 = sample0
	t.mu.Unlock()
	t.logger.Info("measurementStart",
		slog.Time("deadline", deadline),
		slog.Time("t0", sample0.Time),
		slog.Int64("totalBytesRecv0", sample0.TotRecv),
		slog.Int64("totalBytesSent0", sample0.TotSent),
		slog.Time("t", time.Now()))
}

func (t *subtestTracer) sidecarStart(name string) {
	t.logger.Debug("sidecarStart", slog.String("sidecarName", name), slog.Time("t", time.Now()))
}

func (t *subtestTracer) sidecarDone(name string) {
	t.logger.Debug("sidecarDone", slog.String("sidecarName", name), slog.Time("t", time.Now()))
}

// loopErr logs the error returned by the read or write loop and saves
// it for [*subtestTracer.subtestDone]. A nil error means normal termination,
// so we only warn for non-nil errors.
func (t *subtestTracer) loopErr(event string, err error) {
	now := time.Now()
	t.mu.Lock()
	t.endTime = now
	t.err = err
	t.mu.Unlock()
	level := slog.LevelWarn
	if err == nil {
		level = slog.LevelDebug
	}
	t.logger.Log(context.Background(), level, event, slog.Any("err", err), slog.Time("t", now))
}

func (t *subtestTracer) readIOSamples(in <-chan *ndtguts.ConnIOSample) {
	t.mu.Lock()
	sample0 := t.sample0
	t.mu.Unlock()
	for entry := range in {
		t.mu.Lock()
		t.ioSamples = append(t.ioSamples, entry)
		t.mu.Unlock()
		attrs := []any{
			slog.Time("t", entry.Time),
			slog.Int64("totalBytesRecv", entry.TotRecv),
			slog.Int64("totalBytesSent", entry.TotSent),
		}
		if sample0 != nil {
			attrs = append(attrs, slog.Duration("elapsed", entry.Time.Sub(sample0.Time)))
		}
		t.logger.Info("gotIOSample", attrs...)
	}
}

func (t *subtestTracer) readKernelSamples(in <-chan *ndtguts.KernelStatsSample) {
	for entry := range in {
		t.mu.Lock()
		t.kernelSamples = append(t.kernelSamples, entry)
		t.mu.Unlock()
		attrs := []any{slog.Time("t", entry.Time)}
		if info := entry.BBRInfo; info != nil {
			attrs = append(attrs,
				slog.Uint64("bbrBW", info.BW),
				slog.Duration("bbrMinRTT", time.Duration(info.MinRTT)*time.Microsecond))
		}
		if info := entry.TCPInfo; info != nil {
			attrs = append(attrs,
				slog.Duration("tcpMinRTT", time.Duration(info.MinRTT)*time.Microsecond),
				slog.Duration("tcpRTT", time.Duration(info.RTT)*time.Microsecond),
				slog.Duration("tcpRTTVar", time.Duration(info.RTTVar)*time.Microsecond))
		}
		t.logger.Debug("gotKernelSample", attrs...)
	}
}

func (t *subtestTracer) readPeerMessages(in <-chan *ndtguts.WireMessage) {
	var logged bool
	for entry := range in {
		t.mu.Lock()
		t.peerMessages = append(t.peerMessages, entry)
		t.mu.Unlock()
		connInfo := entry.ConnectionInfo
		if connInfo == nil || logged {
			continue
		}
		logged = true
		t.logger.Info("gotConnectionInfo",
			slog.String("client", connInfo.Client),
			slog.String("server", connInfo.Server),
			slog.Time("startTime", connInfo.StartTime),
			slog.String("uuid", connInfo.UUID),
			slog.Time("t", time.Now()))
	}
}

// subtest returns the ndt7 archival data for the subtest, where numBytes
// selects the counter to use for AppInfo.NumBytes, or nil if the measurement
// did not start. Call after the subtest has completed.
func (t *subtestTracer) subtest(numBytes func(sample *ndtguts.ConnIOSample) int64) *ndtarchival.Subtest {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sample0 == nil {
		return nil
	}
	data := &ndtarchival.Subtest{
		StartTime:          t.sample0.Time.UTC(),
		EndTime:            t.endTime.UTC(),
		ServerMeasurements: t.peerMessages,
		ClientMeasurements: ndtarchival.NewLocalMeasurements(t.sample0, t.ioSamples, t.kernelSamples, numBytes),
	}
	for _, message := range t.peerMessages {
		if info := message.ConnectionInfo; info != nil && info.UUID != "" {
			data.UUID = info.UUID
			break
		}
	}
	return data
}

// OnSenderSubtestStart implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderSubtestStart() {
	t.subtestStart()
}

// OnSenderSubtestDone implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderSubtestDone() {
	t.subtestDone()
}

// OnSenderCloseStart implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderCloseStart() {
	t.closeStart()
}

// OnSenderCloseDone implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderCloseDone() {
	t.closeDone()
}

// OnSenderMeasurementStart implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderMeasurementStart(sample0 *ndtguts.ConnIOSample, deadline time.Time) {
	t.measurementStart(sample0, deadline)
}

// OnSenderSidecarStart implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderSidecarStart(name string) {
	t.sidecarStart(name)
}

// OnSenderSidecarDone implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderSidecarDone(name string) {
	t.sidecarDone(name)
}

// OnSenderIOSamples implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderIOSamples(samples <-chan *ndtguts.ConnIOSample) {
	t.wg.Go(func() { t.readIOSamples(samples) })
}

// OnSenderKernelSamples implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderKernelSamples(samples <-chan *ndtguts.KernelStatsSample) {
	t.wg.Go(func() { t.readKernelSamples(samples) })
}

// OnSenderPeerMessages implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderPeerMessages(messages <-chan *ndtguts.WireMessage) {
	t.wg.Go(func() { t.readPeerMessages(messages) })
}

// OnSenderWriteLoopErr implements [ndtguts.SenderTracer].
func (t *subtestTracer) OnSenderWriteLoopErr(err error) {
	t.loopErr("writeLoopErr", err)
}

// OnReceiverSubtestStart implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverSubtestStart() {
	t.subtestStart()
}

// OnReceiverSubtestDone implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverSubtestDone() {
	t.subtestDone()
}

// OnReceiverCloseStart implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverCloseStart() {
	t.closeStart()
}

// OnReceiverCloseDone implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverCloseDone() {
	t.closeDone()
}

// OnReceiverMeasurementStart implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverMeasurementStart(sample0 *ndtguts.ConnIOSample, deadline time.Time) {
	t.measurementStart(sample0, deadline)
}

// OnReceiverSidecarStart implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverSidecarStart(name string) {
	t.sidecarStart(name)
}

// OnReceiverSidecarDone implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverSidecarDone(name string) {
	t.sidecarDone(name)
}

// OnReceiverIOSamples implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverIOSamples(samples <-chan *ndtguts.ConnIOSample) {
	t.wg.Go(func() { t.readIOSamples(samples) })
}

// OnReceiverKernelSamples implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverKernelSamples(samples <-chan *ndtguts.KernelStatsSample) {
	t.wg.Go(func() { t.readKernelSamples(samples) })
}

// OnReceiverPeerMessages implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverPeerMessages(messages <-chan *ndtguts.WireMessage) {
	t.wg.Go(func() { t.readPeerMessages(messages) })
}

// OnReceiverReadLoopErr implements [ndtguts.ReceiverTracer].
func (t *subtestTracer) OnReceiverReadLoopErr(err error) {
	t.loopErr("readLoopErr", err)
}
