// SPDX-License-Identifier: GPL-3.0-or-later

package archive

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/bassosimone/sonda/internal/scand/spool"
)

// Ingest uses the configured [Extractor] to append the lines of the span with
// the given ID to the daily file of the pipeline directory.
//
// It skips the spans older than the configured maxAge, logging a warning.
//
// On success, it logs the number of lines written.
//
// This method is concurrency safe. It serializes calls, so that the lines
// of each span are contiguous in the daily file, regardless of how the
// operating system handles concurrent appends.
func (p *Pipeline) Ingest(spanID string) error {
	// Serialize the calls.
	p.mu.Lock()
	defer p.mu.Unlock()

	// Open the span directory.
	spanDir, err := spool.OpenSpanDir(p.spoolDir, p.extractor.DataType(), spanID)
	if err != nil {
		return fmt.Errorf("spool.OpenSpanDir: %w", err)
	}

	// Skip old spans: [*Pipeline.Maintain] assumes we do.
	if spanDir.Created().Before(time.Now().Add(-p.maxAge)) {
		p.logger.Warn("skip old span", slog.String("spanID", spanID))
		return nil
	}

	// Open the destination file.
	dateOnlyTimestampUTC := spanDir.Created().UTC().Format("20060102") + "T000000Z"
	outputPath := filepath.Join(p.dir, dateOnlyTimestampUTC+".jsonl")
	dest, err := p.env.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0640)
	if err != nil {
		return err
	}

	// Extract the data.
	numWritten, err := p.extractor.Extract(dest, p.logger, spanDir)
	if err != nil {
		dest.Close()
		return err
	}

	// Make sure we close the output file.
	if err := dest.Close(); err != nil {
		return err
	}
	p.logger.Info(
		"Ingest",
		slog.Int64("numLinesWritten", numWritten),
		slog.String("spanId", spanID),
	)
	return nil
}
