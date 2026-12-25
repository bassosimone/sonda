//go:build unix

// SPDX-License-Identifier: GPL-3.0-or-later

package unixrpc

import (
	"context"
	"errors"
	"net"
	"syscall"
	"time"
)

// acceptContext retries accept on soft errors such as ENFILE, EMFILE, etc.
func acceptContext(ctx context.Context, listener net.Listener) (net.Conn, error) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			errno, ok := errors.AsType[syscall.Errno](err)
			if !ok {
				return nil, err
			}
			switch errno {
			case syscall.ENFILE, syscall.EMFILE, syscall.ENOMEM, syscall.ENOBUFS:
			default:
				return nil, err
			}
			select {
			case <-time.After(time.Second):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return conn, nil
	}
}
