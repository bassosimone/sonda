//go:build !unix

// SPDX-License-Identifier: GPL-3.0-or-later

package unixrpc

import (
	"context"
	"net"
)

// acceptContext is the non-specialized implementation without any retry on soft errors.
func acceptContext(ctx context.Context, listener net.Listener) (net.Conn, error) {
	_ = ctx
	return listener.Accept()
}
