// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import "net"

// MLabUUIDGenerator generates M-Lab UUIDs.
type MLabUUIDGenerator interface {
	ForConn(conn net.Conn) (string, error)
}

// NullMLabUUIDGenerator is a [MLabUUIDGenerator] that
// always returns the empty string as the UUID.
type NullMLabUUIDGenerator struct{}

var _ MLabUUIDGenerator = NullMLabUUIDGenerator{}

// ForConn implements [MLabUUIDGenerator].
func (NullMLabUUIDGenerator) ForConn(conn net.Conn) (string, error) {
	return "", nil
}
