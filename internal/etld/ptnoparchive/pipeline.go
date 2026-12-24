// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnoparchive archives the ptnop events of the spool spans.
package ptnoparchive

import (
	"log/slog"
	"time"

	"github.com/bassosimone/sonda/internal/spool"
	"github.com/bassosimone/sonda/internal/testable"
)

// Pipeline is the ETL pipeline archiving ptnop events.
//
// Construct using [NewPipeline].
type Pipeline struct {
	dir      string
	env      *testable.Environ
	logger   *slog.Logger
	maxAge   time.Duration
	spoolDir spool.RootDir
}

// NewPipeline creates a [*Pipeline] reading spans from spoolDir and archiving
// into dir (e.g., `/var/lib/sonda/archive/ptnop`).
//
// The pipeline skips the spans older than maxAge (see [*Pipeline.CompressClosedDays]).
func NewPipeline(env *testable.Environ, logger *slog.Logger,
	spoolDir spool.RootDir, dir string, maxAge time.Duration) *Pipeline {
	return &Pipeline{dir: dir, env: env, logger: logger, maxAge: maxAge, spoolDir: spoolDir}
}
