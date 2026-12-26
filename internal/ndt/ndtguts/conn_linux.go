//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"net"

	"github.com/bassosimone/sockopt"
)

func setConnCCA(conn net.Conn, cca string) error {
	return sockopt.SetCCA(conn, cca)
}
