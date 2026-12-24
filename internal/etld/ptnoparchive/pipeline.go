// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnoparchive archives the ptnop events of the spool spans.
package ptnoparchive

import (
	"log/slog"

	"github.com/bassosimone/sonda/internal/testable"
)

// Pipeline is the ETL pipeline archiving ptnop events.
//
// Construct using [NewPipeline].
type Pipeline struct {
	dir    string
	env    *testable.Environ
	logger *slog.Logger
}

// NewPipeline creates a [*Pipeline] archiving into dir (e.g., `/var/lib/sonda/archive/ptnop`).
func NewPipeline(env *testable.Environ, logger *slog.Logger, dir string) *Pipeline {
	return &Pipeline{dir: dir, env: env, logger: logger}
}
