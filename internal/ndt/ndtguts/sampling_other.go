//go:build !linux

// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"net"
)

func kernelSamplingSidecar(
	ctx context.Context,
	conn net.Conn,
	xnotify chan<- *KernelStatsSample,
) {
	_, _ = ctx, conn
	close(xnotify)
}
