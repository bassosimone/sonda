// SPDX-License-Identifier: GPL-3.0-or-later

// Package journalfmt formats the journal events and logs for humans.
//
// The format is best effort: we format the events that tell what a run is
// doing, we format the warnings and the errors with a generic format, and we
// drop all the other lines, including the lines that are not JSON.
//
// We format all the logs with the same generic format, which does not depend
// on the message. The logs are the lines with the `time` field.
//
// The GUI contains a port of this package (journalformat.js): change them together.
//
// When replacing is enabled, each ndt sample replaces the previous line
// if that line was a sample of the same subtest. To do this, we write the
// sample without its newline, and then we write either the newline or
// "\r\033[K" (carriage return, then erase to the end of the line) before
// the next line. This only makes sense when writing to a terminal.
//
// When color is enabled, we use SGR escape sequences, with one style per
// role: bold for headers, green for success, red for failures, yellow
// for warnings, cyan for the data we learn, magenta for the service that
// logs, and dim for details (e.g., durations). We only use the basic
// colors, so that the terminal theme chooses the actual colors.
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
	// color enables coloring the output.
	color bool

	// ndt maps the span ID and the subtest to the measurementStart event.
	ndt map[string]*event

	// pendingKey is the key of the last line, when we have not
	// written its newline yet, otherwise it is empty.
	pendingKey string

	// replace enables replacing the previous line.
	replace bool

	// w is the underlying writer.
	w io.Writer
}

// WriterOptions contains the options for [NewWriter].
type WriterOptions struct {
	// Color enables coloring the output (see the package documentation).
	Color bool

	// Replace enables replacing the ndt samples (see the package
	// documentation). When true, call [*Writer.Flush] when done.
	Replace bool
}

// NewWriter creates a new [*Writer] writing to w.
func NewWriter(w io.Writer, opts *WriterOptions) *Writer {
	return &Writer{
		color:      opts.Color,
		ndt:        map[string]*event{},
		pendingKey: "",
		replace:    opts.Replace,
		w:          w,
	}
}

// Flush writes the newline of the last line, if we have not written it yet.
func (fw *Writer) Flush() error {
	if fw.pendingKey == "" {
		return nil
	}
	fw.pendingKey = ""
	_, err := fw.w.Write([]byte("\n"))
	return err
}

// Write implements [io.Writer].
//
// On success, it returns len(p), also when it drops all the lines.
func (fw *Writer) Write(p []byte) (int, error) {
	var out bytes.Buffer
	for line := range bytes.Lines(p) {
		var text bytes.Buffer
		key := fw.format(&text, line)
		fw.emit(&out, text.Bytes(), key)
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

// emit writes the formatted text of a line, which is empty when we
// dropped the line, replacing the previous line when needed.
func (fw *Writer) emit(out *bytes.Buffer, text []byte, key string) {
	// 1. Do nothing for dropped lines, so they do not end a sequence of samples.
	if len(text) <= 0 {
		return
	}

	// 2. Without replacing, write the text as is.
	if !fw.replace {
		out.Write(text)
		return
	}

	// 3. Finish the pending line, if any, either replacing or terminating it.
	if fw.pendingKey != "" {
		if key == fw.pendingKey {
			out.WriteString("\r\033[K")
		} else {
			out.WriteString("\n")
		}
	}

	// 4. Hold back the newline of the lines that the next line may replace.
	fw.pendingKey = key
	if key != "" {
		text = bytes.TrimSuffix(text, []byte("\n"))
	}
	out.Write(text)
}

// format formats a single line, if we know how to format it, and returns
// the key of the line: lines with the same nonempty key replace each other.
func (fw *Writer) format(out *bytes.Buffer, line []byte) string {
	// 1. Format the logs.
	if fw.formatLog(out, line) {
		return ""
	}

	// 2. Parse the line, dropping the lines that are not events.
	var ev event
	if err := json.Unmarshal(line, &ev); err != nil {
		return ""
	}

	// 3. Format the events we know.
	if fw.formatNDT(out, &ev) {
		if ev.Msg == "gotIOSample" {
			return "sample/" + ev.SpanID + "/" + ev.Subtest
		}
		return ""
	}
	if fw.formatPtnop(out, &ev) {
		return ""
	}

	// 4. Format the other warnings and errors.
	var code string
	switch ev.Level {
	case "WARN":
		code = styleYellow
	case "ERROR":
		code = styleRed
	default:
		return ""
	}
	text := ev.Level + " " + ev.Msg
	if ev.Err != nil {
		text += ": " + *ev.Err
	}
	fmt.Fprintf(out, "  %s\n", fw.style(code, text))
	return ""
}

// These are the SGR parameters we use. See ECMA-48, section 8.3.117.
const (
	styleBold    = "1"
	styleDim     = "2"
	styleRed     = "31"
	styleGreen   = "32"
	styleYellow  = "33"
	styleMagenta = "35"
	styleCyan    = "36"
)

// style returns text with the given SGR style, when color is enabled,
// and otherwise text unchanged.
func (fw *Writer) style(code, text string) string {
	if !fw.color {
		return text
	}
	return "\033[" + code + "m" + text + "\033[0m"
}

// formatElapsed returns the dim duration between t0 and t, in parentheses.
func (fw *Writer) formatElapsed(ev *event) string {
	return fw.style(styleDim, "("+formatDuration(ev.T.Sub(ev.T0))+")")
}

// formatDuration formats a duration with one decimal digit.
func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

// formatResult returns a green "ok" for a nil or empty error,
// otherwise the error in red.
func (fw *Writer) formatResult(err *string) string {
	if err == nil || *err == "" {
		return fw.style(styleGreen, "ok")
	}
	return fw.style(styleRed, *err)
}
