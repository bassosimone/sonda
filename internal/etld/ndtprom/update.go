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

	return p.ingestIOBytes(spanDir)
}

// updateIOSample is the "gotIOSample" event in `stdout.txt`.
type updateIOSample struct {
	Msg            string `json:"msg"`
	Subtest        string `json:"subtest"`
	TotalBytesRecv int64  `json:"totalBytesRecv"`
	TotalBytesSent int64  `json:"totalBytesSent"`
}

// ingestIOBytes counts the I/O bytes using the last sample of each subtest,
// since the samples are cumulative.
//
// We use `stdout.txt` because `result.json` only has the bytes received by the
// download and those sent by the upload, not those of the counterflow messages.
func (p *Pipeline) ingestIOBytes(spanDir *spool.SpanDir) error {
	// 1. Open the source entity.
	source, err := spanDir.OpenEntity("stdout.txt")
	if err != nil {
		return err
	}
	defer source.Close()

	// 2. Find the last sample of each subtest.
	scanner := bufio.NewScanner(source)
	scanner.Buffer(nil, updateMaxLineSize)
	var download, upload updateIOSample
	for scanner.Scan() {
		var sample updateIOSample
		if err := json.Unmarshal(scanner.Bytes(), &sample); err != nil {
			p.logger.Warn(
				"json.Unmarshal",
				slog.Any("err", err),
				slog.String("entity", "stdout.txt"),
				slog.String("spanID", spanDir.ID()),
			)
			continue
		}
		if sample.Msg != "gotIOSample" {
			continue
		}
		switch sample.Subtest {
		case "download":
			download = sample
		case "upload":
			upload = sample
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	// 3. Update the metrics.
	p.metrics.AddIOBytes("download", download.TotalBytesRecv, download.TotalBytesSent)
	p.metrics.AddIOBytes("upload", upload.TotalBytesRecv, upload.TotalBytesSent)
	return nil
}
