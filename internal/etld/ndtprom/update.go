// SPDX-License-Identifier: GPL-3.0-or-later

package ndtprom

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/scand/spool"
)

// updateMaxLineSize is the maximum accepted line size.
//
// A 10 s download and upload test produced a 136 KB line on 2026-12-26,
// so 4 MiB leaves a large margin. The scanner buffer grows only as needed.
const updateMaxLineSize = 1 << 22

// Ingest updates Prometheus metrics based on the content of the span with the given ID.
//
// On success, it logs the number of processed results.
//
// This method is concurrency safe.
func (p *Pipeline) Ingest(spanID string) error {
	// Open the span directory.
	spanDir, err := spool.OpenSpanDir(p.spoolDir, "ndt", spanID)
	if err != nil {
		return fmt.Errorf("spool.OpenSpanDir: %w", err)
	}

	// Open the source entity: `result.json` inside the current span.
	source, err := spanDir.OpenEntity("result.json")
	if err != nil {
		return err
	}
	defer source.Close()

	// Create the scanner.
	scanner := bufio.NewScanner(source)
	scanner.Buffer(nil, updateMaxLineSize)

	// Walk through all input lines. The scand ndt action writes a single line.
	var (
		lineID       int64
		numProcessed int64
	)
	for scanner.Scan() {
		line := scanner.Bytes()
		lineID += 1
		if len(line) <= 0 {
			continue
		}

		var resp ndtrpc.Response
		if err := json.Unmarshal(line, &resp); err != nil {
			p.logger.Warn(
				"json.Unmarshal",
				slog.Any("err", err),
				slog.Int64("line", lineID),
				slog.String("spanID", spanDir.ID()),
			)
			continue
		}

		numProcessed += 1
		p.metrics.Observe(&resp)
	}

	// Bail if we could not read the whole file.
	if err := scanner.Err(); err != nil {
		return err
	}

	p.logger.Info(
		"Ingest",
		slog.Int64("numResultsProcessed", numProcessed),
		slog.String("spanId", spanID),
	)
	return nil
}
