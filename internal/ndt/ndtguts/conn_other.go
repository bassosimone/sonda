//go:build !linux

// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import "net"

func setConnCCA(conn net.Conn, cca string) error {
	_, _ = conn, cca
	return nil
}
