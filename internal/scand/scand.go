// SPDX-License-Identifier: GPL-3.0-or-later

// Package scand contains the `sonda-scand` policy that every
// command running the scand services must share.
package scand

import (
	"context"
	"log/slog"
	"time"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/scan"
	"github.com/bassosimone/sonda/internal/scand/spool"
)

// retryDelay is the delay before the next scan when a scan fails.
//
// Without it, the due workflows would remain due and the loop would
// retry immediately.
const retryDelay = time.Minute

// ScanLoop runs [scan.Run] and then waits until the earliest next run,
// or for [retryDelay] if [scan.Run] fails, until ctx is done.
func ScanLoop(ctx context.Context, env *testable.Environ, logger *slog.Logger, cfg *scan.Config) {
	for {
		wait := retryDelay
		if result, err := scan.Run(ctx, env, logger, cfg); err == nil {
			wait = max(0, time.Until(result.NextRun))
		}
		logger.Debug("waiting", slog.Duration("wait", wait))

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// gcFirstDelay is the delay before the first spool garbage collection.
const gcFirstDelay = time.Minute

// gcInterval is the delay between the end of a spool garbage
// collection and the start of the next one.
const gcInterval = time.Hour

// GCLoop removes the spans older than maxAge from the spool after
// [gcFirstDelay] and then every [gcInterval], until ctx is done.
func GCLoop(ctx context.Context, logger *slog.Logger, rootDir *spool.RootDir, maxAge time.Duration) {
	wait := gcFirstDelay
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		rootDir.GarbageCollect(time.Now().Add(-maxAge), logger)
		wait = gcInterval
	}
}
