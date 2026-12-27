// SPDX-License-Identifier: GPL-3.0-or-later

// Package etld contains the `sonda-etld` policy that every
// command running the etld servers must share.
package etld

import (
	"context"
	"time"

	"github.com/bassosimone/sonda/internal/etld/archive"
)

// maintenanceInterval is the interval between two maintenance runs.
const maintenanceInterval = time.Hour

// MaintainLoop runs [*archive.Pipeline.Maintain] for each of the archives at
// startup and then every [maintenanceInterval], until the context is done.
func MaintainLoop(ctx context.Context, archives ...*archive.Pipeline) {
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	for {
		for _, a := range archives {
			_ = a.Maintain() // note: log messages already printed
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
