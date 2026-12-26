// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnoparchive implements the [archive.Extractor] for the ptnop spans.
package ptnoparchive

import (
	"bufio"
	"io"
	"log/slog"

	"github.com/bassosimone/sonda/internal/etld/archive"
	"github.com/bassosimone/sonda/internal/measured/ptnopdata"
)

// Extractor is the [archive.Extractor] for the ptnop spans.
//
// Construct using [NewExtractor].
type Extractor struct{}

// NewExtractor creates a new [*Extractor].
func NewExtractor() *Extractor {
	return &Extractor{}
}

var _ archive.Extractor = &Extractor{}

// DataType implements [archive.Extractor].
func (e *Extractor) DataType() string {
	return "ptnop"
}

// Extract implements [archive.Extractor].
//
// It copies the lines of the `stdout.txt` entity that parse as ptnop events.
func (e *Extractor) Extract(dest io.Writer, logger *slog.Logger, span archive.Span) (int64, error) {
	source, err := span.OpenEntity("stdout.txt")
	if err != nil {
		return 0, err
	}
	defer source.Close()
	return extractSpanLoop(dest, logger, source, span)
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
	span archive.Span,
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
		// Validate the shape of the known fields, but do not normalize: we
		// archive the original line.
		_, err := ptnopdata.ParseEvent(line)
		if err != nil {
			logger.Warn(
				"ptnopdata.ParseEvent",
				slog.Any("err", err),
				slog.Int64("line", lineID),
				slog.String("spanID", span.ID()),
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
