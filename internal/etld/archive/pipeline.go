// SPDX-License-Identifier: GPL-3.0-or-later

// Package archive archives the spool spans into daily files.
package archive

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/spool"
)

// Span is the span that an [Extractor] reads.
//
// [*spool.SpanDir] implements it.
type Span interface {
	// ID returns the span ID.
	ID() string

	// OpenEntity opens the named entity of the span for reading.
	OpenEntity(name string) (io.ReadCloser, error)
}

// Extractor extracts the lines to archive from the spans of a data type.
//
// The [*Pipeline] calls its methods while holding its lock.
type Extractor interface {
	// DataType returns the data type of the spans (e.g., "ptnop").
	DataType() string

	// Extract writes the lines to archive from span to dest, each followed
	// by a newline, and returns the number of lines written.
	//
	// On error, dest may contain part of the lines.
	Extract(dest io.Writer, logger *slog.Logger, span Span) (int64, error)
}

// Pipeline is the ETL pipeline archiving the spans of a data type.
//
// Construct using [NewPipeline].
//
// We assume that a single process writes into the archive directory.
type Pipeline struct {
	dir       string
	env       *testable.Environ
	extractor Extractor
	logger    *slog.Logger
	maxAge    time.Duration
	maxDays   int
	mu        sync.Mutex
	spoolDir  *spool.RootDir
}

// NewPipeline creates a [*Pipeline] reading the spans of the extractor data
// type from the spoolDir spool root (e.g., `/var/spool/sonda`) and archiving
// the lines returned by the extractor into dir (e.g., `/var/lib/sonda/archive/ptnop`).
//
// The pipeline skips the spans older than maxAge (see [*Pipeline.Ingest]) and
// removes the daily files older than maxDays (see [*Pipeline.Maintain]).
//
// Returns an error if maxDays is negative, if maxDays is positive and maxAge
// exceeds maxDays days, or if [spool.NewRootDir] fails.
func NewPipeline(env *testable.Environ, logger *slog.Logger,
	spoolDir, dir string, extractor Extractor, maxAge time.Duration, maxDays int) (*Pipeline, error) {
	if err := checkRetention(maxAge, maxDays); err != nil {
		return nil, err
	}
	spoolRootDir, err := spool.NewRootDir(env, spoolDir)
	if err != nil {
		return nil, err
	}
	pipeline := &Pipeline{
		dir:       dir,
		env:       env,
		extractor: extractor,
		logger:    logger,
		maxAge:    maxAge,
		maxDays:   maxDays,
		mu:        sync.Mutex{},
		spoolDir:  spoolRootDir,
	}
	return pipeline, nil
}

// checkRetention checks that maxDays is not negative and that it is compatible
// with maxAge. Zero maxDays means that we never remove the daily files.
//
// The two are compatible when maxAge does not exceed maxDays days. Otherwise, a
// span could belong to a day that [*Pipeline.Maintain] has already removed:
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
