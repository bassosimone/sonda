//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"net"
	"time"

	"github.com/bassosimone/sockopt"
)

func kernelSamplingSidecar(
	ctx context.Context,
	conn net.Conn,
	xnotify chan<- *KernelStatsSample,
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

		sample := KernelStatsSample{Time: time.Now()}
		if tcpInfo, err := sockopt.GetTCPInfo(conn); err == nil {
			sample.TCPInfo = tcpInfo
		}
		if bbrInfo, err := sockopt.GetBBRInfo(conn); err == nil {
			sample.BBRInfo = bbrInfo
		}

		select {
		case xnotify <- &sample:
		default: // Best effort cross notification.
		}
	}
}
