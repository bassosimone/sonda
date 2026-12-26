// SPDX-License-Identifier: GPL-3.0-or-later

// Package ndtarchive implements the [archive.Extractor] for the ndt spans.
package ndtarchive

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"

	"github.com/bassosimone/sonda/internal/etld/archive"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
)

// Extractor is the [archive.Extractor] for the ndt spans.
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
	return "ndt"
}

// Extract implements [archive.Extractor].
//
// It copies the lines of the `result.json` entity that parse as
// [ndtrpc.Response]. The scand ndt action writes a single line.
func (e *Extractor) Extract(dest io.Writer, logger *slog.Logger, span archive.Span) (int64, error) {
	source, err := span.OpenEntity("result.json")
	if err != nil {
		return 0, err
	}
	defer source.Close()
	return extractSpanLoop(dest, logger, source, span)
}

// extractMaxLineSize is the maximum accepted line size.
//
// A 10 s download and upload test produced a 136 KB line on 2026-12-26,
// so 4 MiB leaves a large margin. The scanner buffer grows only as needed.
const extractMaxLineSize = 1 << 22

// extractSpanLoop copies the lines that parse as [ndtrpc.Response] from
// source to dest.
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
		var resp ndtrpc.Response
		if err := json.Unmarshal(line, &resp); err != nil {
			logger.Warn(
				"json.Unmarshal",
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
