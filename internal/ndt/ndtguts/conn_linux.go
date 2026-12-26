//go:build linux

// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"errors"
	"fmt"
	"net"

	"github.com/bassosimone/sockopt"
	"golang.org/x/sys/unix"
)

func setConnCCA(conn net.Conn, cca string) error {
	if err := sockopt.SetCCA(conn, cca); err != nil {
		switch {
		case errors.Is(err, unix.EPERM):
			return fmt.Errorf("%w: %s: %w", ErrCCANotAllowed, cca, err)
		case errors.Is(err, unix.ENOENT):
			return fmt.Errorf("%w: %s: %w", ErrCCANotRegistered, cca, err)
		}
		return err
	}
	return nil
}
