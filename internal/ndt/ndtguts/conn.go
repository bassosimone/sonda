// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"errors"
	"net"

	"github.com/bassosimone/sockopt"
)

// CloseReset closes the given [net.Conn] with RST. This is only possible
// when the [net.Conn] has a NetConn method that allows to access the
// underlying [net.Conn] and subsequent underlying [net.Conn] also implement
// this method, so that we can access the [*net.TCPConn] and configure
// `SO_LINGER` with a zero seconds timeout. The purpose of this function
// is to allow a party to immediately discard any standing queue, thus
// cutting the final draining time, unless there is a PEP in the middle.
func CloseReset(conn net.Conn) error {
	const noTimeout = 0
	sockopt.SetLinger(conn, noTimeout) // recursively unwraps
	return conn.Close()
}

// ErrCCANotRegistered indicates that the required CCA algorithm is not registered.
var ErrCCANotRegistered = errors.New("cca: algorithm not registered")

// ErrCCANotAllowed indicates that /proc/sys/net/ipv4/tcp_allowed_congestion_control
// does not include the algorithm name and we lack CAP_NET_ADMIN.
var ErrCCANotAllowed = errors.New("cca: algorithm not in /proc/sys/net/ipv4/tcp_allowed_congestion_control")

// MaybeSetConnCCA attempts to set the connection congestion-control
// algorithm to the given value. See [CloseReset] for the caveats regarding
// accessing the underlying [*net.TCPConn]. This function is only useful
// on Linux and is a no-op returning nil on other systems. We return
// [ErrCCANotRegistered] and [ErrCCANotAllowed] in two
// common cases in which the CCA cannot be used.
func MaybeSetConnCCA(conn net.Conn, cca string) error {
	err := setConnCCA(conn, cca)
	if errors.Is(err, errors.ErrUnsupported) {
		err = nil
	}
	return err
}
