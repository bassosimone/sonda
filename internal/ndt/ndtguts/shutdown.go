// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"

	"github.com/bassosimone/llws"
)

func shutdown(ctx context.Context, conn *llws.Conn) {
	ctx, cancel := context.WithTimeout(ctx, CloseTimeout)
	defer cancel()
	nc := conn.NetConn()
	remove := context.AfterFunc(ctx, func() {
		CloseReset(nc)
	})
	defer remove()
	frame := conn.PrepareCloseFrame(llws.StatusNormalClosure)
	conn.WritePreparedFrame(frame)
	conn.Close()
}
