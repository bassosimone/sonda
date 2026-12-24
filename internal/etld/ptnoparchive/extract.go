// SPDX-License-Identifier: GPL-3.0-or-later

package ptnoparchive

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/bassosimone/sonda/internal/measured/ptnopdata"
	"github.com/bassosimone/sonda/internal/spool"
)

// Ingest extracts the stdout of the span with the given ID into the daily
// file of the pipeline directory.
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
	spanDir, err := spool.OpenSpanDir(p.spoolDir, "ptnop", spanID)
	if err != nil {
		return fmt.Errorf("spool.OpenSpanDir: %w", err)
	}

	// Skip old spans: [*Pipeline.CompressClosedDays] assumes we do.
	if spanDir.Created().Before(time.Now().Add(-p.maxAge)) {
		p.logger.Warn("skip old span", slog.String("spanID", spanID))
		return nil
	}

	// Open the source entity: `stdout.txt` inside the current span.
	source, err := spanDir.OpenEntity("stdout.txt")
	if err != nil {
		return err
	}
	defer source.Close()

	// Open the destination file.
	dateOnlyTimestampUTC := spanDir.Created().UTC().Format("20060102") + "T000000Z"
	outputPath := filepath.Join(p.dir, dateOnlyTimestampUTC+".jsonl")
	dest, err := p.env.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0640)
	if err != nil {
		return err
	}

	// Extract the data.
	numWritten, err := extractSpanLoop(dest, p.logger, source, spanDir)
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
		slog.Int64("numEventsWritten", numWritten),
		slog.String("spanId", spanID),
	)
	return nil
}

// extractMaxLineSize is the maximum accepted line size.
const extractMaxLineSize = 1 << 19

// extractSpanLoop copies the lines that parse as events from source to dest.
//
// Returns the number of lines written and/or an error.
func extractSpanLoop(
	dest io.Writer,
	logger *slog.Logger,
	sourceFp io.Reader,
	spanDir spool.SpanDir,
) (int64, error) {
	// Create the scanner.
	scanner := bufio.NewScanner(sourceFp)
	scanner.Buffer(nil, extractMaxLineSize)

	// Walk through all input lines.
	var (
		lineID     int64
		numWritten int64
	)
	for scanner.Scan() {
		line := scanner.Bytes()
		lineID += 1
		if len(line) <= 0 {
			continue
		}
		_, err := ptnopdata.ParseEvent(line)
		if err != nil {
			logger.Warn(
				"ptnopdata.ParseEvent",
				slog.Any("err", err),
				slog.Int64("line", lineID),
				slog.String("spanID", spanDir.ID()),
			)
			continue
		}
		if _, err := dest.Write(append(line, '\n')); err != nil {
			return numWritten, err
		}
		numWritten += 1
	}

	// Return a potential scanner error.
	return numWritten, scanner.Err()
}
