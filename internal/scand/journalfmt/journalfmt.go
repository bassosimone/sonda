// SPDX-License-Identifier: GPL-3.0-or-later

// Package journalfmt formats the journal events for humans.
//
// The format is best effort: we format the events that tell what a run is
// doing, we format the warnings and the errors with a generic format, and we
// drop all the other lines, including the lines that are not JSON.
package journalfmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// Writer formats the journal events written to it.
//
// Each Write MUST contain zero or more whole lines, each ending with
// a newline, like the writes of [controlrpc.Client.Journal].
//
// Construct using [NewWriter].
type Writer struct {
	// ndt maps the span ID and the subtest to the measurementStart event.
	ndt map[string]*event

	// w is the underlying writer.
	w io.Writer
}

// NewWriter creates a new [*Writer] writing to w.
func NewWriter(w io.Writer) *Writer {
	return &Writer{
		ndt: map[string]*event{},
		w:   w,
	}
}

// Write implements [io.Writer].
//
// On success, it returns len(p), also when it drops all the lines.
func (fw *Writer) Write(p []byte) (int, error) {
	var out bytes.Buffer
	for line := range bytes.Lines(p) {
		fw.format(&out, line)
	}
	if out.Len() > 0 {
		if _, err := fw.w.Write(out.Bytes()); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// event contains the fields of all the events we format.
type event struct {
	DNSQueryName           string          `json:"dnsQueryName"`
	DNSQueryType           string          `json:"dnsQueryType"`
	DNSRecordsList         []string        `json:"dnsRecordsList"`
	Deadline               time.Time       `json:"deadline"`
	Elapsed                time.Duration   `json:"elapsed"`
	Err                    *string         `json:"err"`
	HTTPResponseStatusCode int64           `json:"httpResponseStatusCode"`
	Level                  string          `json:"level"`
	Msg                    string          `json:"msg"`
	NumServers             int64           `json:"numServers"`
	Operation              string          `json:"operation"`
	Protocol               string          `json:"protocol"`
	RemoteAddr             string          `json:"remoteAddr"`
	Request                json.RawMessage `json:"request"`
	Server                 string          `json:"server"`
	SpanID                 string          `json:"spanId"`
	StunReflexiveAddr      string          `json:"stunReflexiveAddr"`
	StunReflexivePort      int64           `json:"stunReflexivePort"`
	Subtest                string          `json:"subtest"`
	T                      time.Time       `json:"t"`
	T0                     time.Time       `json:"t0"`
	TLSNegotiatedProtocol  string          `json:"tlsNegotiatedProtocol"`
	TLSServerName          string          `json:"tlsServerName"`
	TotalBytesRecv         int64           `json:"totalBytesRecv"`
	TotalBytesRecv0        int64           `json:"totalBytesRecv0"`
	TotalBytesSent         int64           `json:"totalBytesSent"`
	TotalBytesSent0        int64           `json:"totalBytesSent0"`
	UUID                   string          `json:"uuid"`
}

// format formats a single line, if we know how to format it.
func (fw *Writer) format(out *bytes.Buffer, line []byte) {
	// 1. Parse the line, dropping the lines that are not events.
	var ev event
	if err := json.Unmarshal(line, &ev); err != nil {
		return
	}

	// 2. Format the events we know.
	if fw.formatNDT(out, &ev) || formatPtnop(out, &ev) {
		return
	}

	// 3. Format the other warnings and errors.
	switch ev.Level {
	case "WARN", "ERROR":
		if ev.Err != nil {
			fmt.Fprintf(out, "  %s %s: %s\n", ev.Level, ev.Msg, *ev.Err)
			return
		}
		fmt.Fprintf(out, "  %s %s\n", ev.Level, ev.Msg)
	}
}

// formatDuration formats a duration with one decimal digit.
func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

// formatResult returns "ok" for a nil or empty error, otherwise the error.
func formatResult(err *string) string {
	if err == nil || *err == "" {
		return "ok"
	}
	return *err
}
