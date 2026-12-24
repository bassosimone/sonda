// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnoparchive archives the ptnop events of the spool spans.
package ptnoparchive

import (
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/bassosimone/sonda/internal/spool"
	"github.com/bassosimone/sonda/internal/spoolfs"
	"github.com/bassosimone/sonda/internal/testable"
)

// Pipeline is the ETL pipeline archiving ptnop events.
//
// Construct using [NewPipeline].
//
// We assume that a single process writes into the archive directory.
type Pipeline struct {
	dir      string
	env      *testable.Environ
	logger   *slog.Logger
	maxAge   time.Duration
	maxDays  int
	mu       sync.Mutex
	spoolDir spool.RootDir
}

// NewPipeline creates a [*Pipeline] reading spans from the spoolDir spool root
// (e.g., `/var/spool/sonda`) and archiving into dir (e.g., `/var/lib/sonda/archive/ptnop`).
//
// The pipeline skips the spans older than maxAge (see [*Pipeline.CompressClosedDays]) and
// removes the daily files older than maxDays (see [*Pipeline.ExpireOldDays]).
//
// Returns an error if maxDays is negative, if maxDays and maxAge are not
// compatible (see [checkRetention]), or if [spoolfs.NewRootDir] fails.
func NewPipeline(env *testable.Environ, logger *slog.Logger,
	spoolDir, dir string, maxAge time.Duration, maxDays int) (*Pipeline, error) {
	if err := checkRetention(maxAge, maxDays); err != nil {
		return nil, err
	}
	spoolRootDir, err := spoolfs.NewRootDir(env, spoolDir)
	if err != nil {
		return nil, err
	}
	pipeline := &Pipeline{
		dir:      dir,
		env:      env,
		logger:   logger,
		maxAge:   maxAge,
		maxDays:  maxDays,
		mu:       sync.Mutex{},
		spoolDir: spoolRootDir,
	}
	return pipeline, nil
}

// checkRetention checks that maxDays is not negative and that it is compatible
// with maxAge. Zero maxDays means that we never remove the daily files.
//
// The two are compatible when maxAge does not exceed maxDays days. Otherwise, a
// span could belong to a day that [*Pipeline.ExpireOldDays] has already removed:
// [*Pipeline.Ingest] would recreate the daily file and the next expiration would
// remove it again, wasting the work.
func checkRetention(maxAge time.Duration, maxDays int) error {
	const day = 24 * time.Hour
	switch {
	case maxDays < 0:
		return fmt.Errorf("negative maxDays: %d", maxDays)
	case maxDays == 0:
		return nil
	case int64(maxDays) > math.MaxInt64/int64(day):
		return nil // maxDays days do not fit a [time.Duration], so they exceed any maxAge
	case maxAge > time.Duration(maxDays)*day:
		return fmt.Errorf("maxAge %s exceeds maxDays %d days", maxAge, maxDays)
	default:
		return nil
	}
}
