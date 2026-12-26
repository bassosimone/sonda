// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"errors"
	"os"
)

// isNormalTermination returns whether the error returned by [ReadLoop]
// or [WriteLoop] indicates that the subtest terminated normally.
//
// A subtest terminates normally when the conn deadline expires at the end of
// the measurement or, for [ReceiverSubtest], when the peer sends us a
// WebSocket CLOSE frame, in which case the error is nil.
func isNormalTermination(err error) bool {
	return err == nil || errors.Is(err, os.ErrDeadlineExceeded)
}
