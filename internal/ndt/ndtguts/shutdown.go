// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"time"

	"github.com/bassosimone/llws"
)

func shutdown(ctx context.Context, conn *llws.Conn) {
	deadline := time.Now().Add(CloseTimeout)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	nc := conn.NetConn()
	remove := context.AfterFunc(ctx, func() {
		CloseReset(nc)
	})
	defer remove()
	conn.SetDeadline(deadline)
	frame := conn.PrepareCloseFrame(llws.StatusNormalClosure)
	conn.WritePreparedFrame(frame)
	conn.Close()
}
