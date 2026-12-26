// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"sync"
	"time"

	"github.com/bassosimone/llws"
)

// SenderTracer traces the events of [SenderSubtest].
//
// [SenderSubtest] calls the methods from multiple goroutines, therefore
// implementations MUST be safe for concurrent use.
//
// The OnSenderIOSamples, OnSenderKernelSamples, and OnSenderPeerMessages
// methods receive channels created and owned by [SenderSubtest]. Each channel
// is buffered with [ExpectedNumSamples] capacity, receives samples or messages
// in nonblocking mode (i.e., on full buffer we drop them), and is closed
// before OnSenderSubtestDone is called. A tracer may ignore a channel.
//
// The [*ConnIOSample] passed to OnSenderMeasurementStart is the baseline
// sample taken when the measurement starts. [SenderSubtest] shares it with other
// goroutines and the tracer MUST NOT modify it.
type SenderTracer interface {
	OnSenderSubtestStart()
	OnSenderSubtestDone()
	OnSenderCloseStart()
	OnSenderCloseDone()
	OnSenderMeasurementStart(sample0 *ConnIOSample, deadline time.Time)
	OnSenderSidecarStart(name string)
	OnSenderSidecarDone(name string)
	OnSenderIOSamples(samples <-chan *ConnIOSample)
	OnSenderKernelSamples(samples <-chan *KernelStatsSample)
	OnSenderPeerMessages(messages <-chan *WireMessage)
	OnSenderWriteLoopErr(err error)
}

// SenderSubtest implements the ndt7 sender subtest.
//
// The returned error is nil when the subtest terminated normally, i.e., when
// the measurement deadline expired. Otherwise, it is the error returned by
// [WriteLoop]. The tracer receives the same error we return.
//
// If ctx is canceled while the subtest is running, the returned
// error is the cause that canceled the context.
func SenderSubtest(
	ctx context.Context,
	conn *llws.Conn,
	flags WriteFlags,
	gen MLabUUIDGenerator,
	samplingConn *SamplingConn,
	tracer SenderTracer,
) error {
	// 1. Let the tracer know that the subtest started and terminated.
	tracer.OnSenderSubtestStart()
	defer tracer.OnSenderSubtestDone()

	// 2. close the connection when we leave the scope.
	pctx := ctx
	defer func() {
		tracer.OnSenderCloseStart()
		shutdown(pctx, conn)
		tracer.OnSenderCloseDone()
	}()

	// 3. Interrupt sidecars and measurements loop at [SubtestDuration] sharp.
	counters := samplingConn.SamplingConnCounters()
	sample0 := counters.Sample()
	deadline := sample0.Time.Add(SubtestDuration)
	conn.SetDeadline(deadline)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	tracer.OnSenderMeasurementStart(sample0, deadline)

	// 4. Cause deadline expiration at context cancellation (e.g. ^C).
	unregister := context.AfterFunc(pctx, func() {
		conn.SetDeadline(time.Unix(0, 1))
	})
	defer unregister()

	// 5. Start the conn I/O sampling sidecar.
	wg := &sync.WaitGroup{}
	wg.Go(func() {
		tracer.OnSenderSidecarStart("connIoSamplingSidecar")
		samples := make(chan *ConnIOSample, ExpectedNumSamples)
		tracer.OnSenderIOSamples(samples)
		ConnIOSamplingSidecar(ctx, counters, samples)
		tracer.OnSenderSidecarDone("connIoSamplingSidecar")
	})

	// 6. Start the kernel variables sampling sidecar.
	wg.Go(func() {
		tracer.OnSenderSidecarStart("kernelSamplingSidecar")
		samples := make(chan *KernelStatsSample, ExpectedNumSamples)
		tracer.OnSenderKernelSamples(samples)
		KernelSamplingSidecar(ctx, conn.NetConn(), samples)
		tracer.OnSenderSidecarDone("kernelSamplingSidecar")
	})

	// 7. Start the counter-flow reader sidecar.
	wg.Go(func() {
		tracer.OnSenderSidecarStart("counterFlowReadSidecar")
		messages := make(chan *WireMessage, ExpectedNumSamples)
		tracer.OnSenderPeerMessages(messages)
		ReadLoop(conn, messages)
		conn.SetDeadline(time.Unix(0, 1)) // terminate the sender
		cancel()                          // interrupt sidecars
		tracer.OnSenderSidecarDone("counterFlowReadSidecar")
	})

	// 8. Upload BINARY messages as fast as possible.
	err := WriteLoop(conn, flags, gen, sample0.Time)
	if isNormalTermination(err) {
		err = nil
	}
	if causeErr := context.Cause(pctx); causeErr != nil {
		err = causeErr
	}
	tracer.OnSenderWriteLoopErr(err)

	// 9. Wait for all the sidecars to terminate.
	wg.Wait()
	return err
}
