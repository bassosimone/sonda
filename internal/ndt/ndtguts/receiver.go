// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"sync"
	"time"

	"github.com/bassosimone/llws"
)

// ReceiverTracer traces the events of [ReceiverSubtest].
//
// [ReceiverSubtest] calls the methods from multiple goroutines, therefore
// implementations MUST be safe for concurrent use.
//
// The OnReceiverIOSamples, OnReceiverKernelSamples, and OnReceiverPeerMessages
// methods receive channels created and owned by [ReceiverSubtest]. Each channel
// is buffered with [ExpectedNumSamples] capacity, receives samples or messages
// in nonblocking mode (i.e., on full buffer we drop them), and is closed
// before OnReceiverSubtestDone is called. A tracer may ignore a channel.
//
// The [*ConnIOSample] passed to OnReceiverMeasurementStart is the baseline
// sample taken when the measurement starts. [ReceiverSubtest] shares it with other
// goroutines and the tracer MUST NOT modify it.
type ReceiverTracer interface {
	OnReceiverSubtestStart()
	OnReceiverSubtestDone()
	OnReceiverCloseStart()
	OnReceiverCloseDone()
	OnReceiverMeasurementStart(sample0 *ConnIOSample, deadline time.Time)
	OnReceiverSidecarStart(name string)
	OnReceiverSidecarDone(name string)
	OnReceiverIOSamples(samples <-chan *ConnIOSample)
	OnReceiverKernelSamples(samples <-chan *KernelStatsSample)
	OnReceiverPeerMessages(messages <-chan *WireMessage)
	OnReceiverReadLoopErr(err error)
}

// ReceiverSubtest implements the ndt7 receiver subtest.
//
// The returned error is nil when the subtest terminated normally, i.e., when
// the measurement deadline expired or the peer sent a WebSocket CLOSE frame.
// Otherwise, it is the error returned by [ReadLoop]. The tracer receives
// the same error we return.
//
// If ctx is canceled while the subtest is running, the returned
// error is the cause that canceled the context.
func ReceiverSubtest(
	ctx context.Context,
	conn *llws.Conn,
	flags WriteFlags,
	gen MLabUUIDGenerator,
	samplingConn *SamplingConn,
	tracer ReceiverTracer,
) error {
	// 1. Let the tracer know that the subtest started and terminated.
	tracer.OnReceiverSubtestStart()
	defer tracer.OnReceiverSubtestDone()

	// 2. close the connection when we leave the scope.
	pctx := ctx
	defer func() {
		tracer.OnReceiverCloseStart()
		shutdown(pctx, conn)
		tracer.OnReceiverCloseDone()
	}()

	// 3. Interrupt sidecars and measurements loop at [SubtestDuration] sharp.
	counters := samplingConn.SamplingConnCounters()
	sample0 := counters.Sample()
	deadline := sample0.Time.Add(SubtestDuration)
	conn.SetDeadline(deadline)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	tracer.OnReceiverMeasurementStart(sample0, deadline)

	// 4. Cause deadline expiration at context cancellation (e.g. ^C).
	unregister := context.AfterFunc(pctx, func() {
		conn.SetDeadline(time.Unix(0, 1))
	})
	defer unregister()

	// 5. Start the conn I/O sampling sidecar.
	wg := &sync.WaitGroup{}
	wg.Go(func() {
		tracer.OnReceiverSidecarStart("connIoSamplingSidecar")
		samples := make(chan *ConnIOSample, ExpectedNumSamples)
		tracer.OnReceiverIOSamples(samples)
		ConnIOSamplingSidecar(ctx, counters, samples)
		tracer.OnReceiverSidecarDone("connIoSamplingSidecar")
	})

	// 6. Start the kernel variables sampling sidecar.
	wg.Go(func() {
		tracer.OnReceiverSidecarStart("kernelSamplingSidecar")
		samples := make(chan *KernelStatsSample, ExpectedNumSamples)
		tracer.OnReceiverKernelSamples(samples)
		KernelSamplingSidecar(ctx, conn.NetConn(), samples)
		tracer.OnReceiverSidecarDone("kernelSamplingSidecar")
	})

	// 7. Start the counter-flow write sidecar.
	wg.Go(func() {
		tracer.OnReceiverSidecarStart("counterFlowWriteSidecar")
		CounterFlowWriteSidecar(ctx, conn, counters, flags, gen, sample0)
		tracer.OnReceiverSidecarDone("counterFlowWriteSidecar")
	})

	// 8. Download BINARY messages as fast as possible.
	messages := make(chan *WireMessage, ExpectedNumSamples)
	tracer.OnReceiverPeerMessages(messages)
	err := ReadLoop(conn, messages)
	conn.SetDeadline(time.Unix(0, 1)) // terminate the sender
	cancel()                          // interrupt sidecars
	if isNormalTermination(err) {
		err = nil
	}
	if causeErr := context.Cause(pctx); causeErr != nil {
		err = causeErr
	}
	tracer.OnReceiverReadLoopErr(err)

	// 9. Wait for all the sidecars to terminate.
	wg.Wait()
	return err
}
