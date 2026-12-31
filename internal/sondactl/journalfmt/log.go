// SPDX-License-Identifier: GPL-3.0-or-later

package journalfmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// logField is a field of a log line.
type logField struct {
	key   string
	value json.RawMessage
}

// formatLog formats a log line as the time, the level, the service, the
// message, and the other fields, in their order. It returns false when the
// line is not a log line: only the logs have the `time` field.
func (fw *Writer) formatLog(out *bytes.Buffer, line []byte) bool {
	// 1. Parse the fields with a special position.
	var header struct {
		Level   string    `json:"level"`
		Msg     string    `json:"msg"`
		Service string    `json:"service"`
		Time    time.Time `json:"time"`
	}
	if err := json.Unmarshal(line, &header); err != nil || header.Time.IsZero() {
		return false
	}
	fields, err := parseLogFields(line)
	if err != nil {
		return false
	}

	// 2. Format them.
	level := fmt.Sprintf("%-5s", header.Level)
	switch header.Level { // INFO is plain, so that the others stand out
	case "DEBUG":
		level = fw.style(styleDim, level)
	case "WARN":
		level = fw.style(styleYellow, level)
	case "ERROR":
		level = fw.style(styleRed, level)
	}
	fmt.Fprintf(out, "%s %s ", fw.style(styleDim, header.Time.Format("15:04:05.000")), level)
	if header.Service != "" {
		fmt.Fprintf(out, "%s: ", fw.style(styleMagenta, header.Service))
	}
	out.WriteString(fw.style(styleBold, header.Msg))

	// 3. Format the other fields.
	for _, field := range fields {
		code := styleCyan
		switch field.key {
		case "level", "msg", "service", "time":
			continue
		case "err":
			if value := string(field.value); value == "null" || value == `""` {
				continue
			}
			code = styleRed
		}
		fmt.Fprintf(out, " %s%s", fw.style(styleDim, field.key+"="), fw.style(code, formatLogValue(field)))
	}
	out.WriteString("\n")
	return true
}

// parseLogFields parses a JSON object, preserving the order of the fields.
func parseLogFields(line []byte) ([]logField, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	if _, err := dec.Token(); err != nil { // the initial `{`
		return nil, err
	}
	var fields []logField
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, err
		}
		field := logField{key: fmt.Sprint(token), value: nil}
		if err := dec.Decode(&field.value); err != nil {
			return nil, err
		}
		fields = append(fields, field)
	}
	return fields, nil
}

// formatLogValue returns durations in a readable form, simple strings
// without quotes, and the other values as JSON.
func formatLogValue(field logField) string {
	// 1. The slog JSON handler writes durations as nanoseconds.
	if field.key == "duration" || field.key == "elapsed" {
		if value, err := strconv.ParseInt(string(field.value), 10, 64); err == nil {
			return formatDuration(time.Duration(value))
		}
	}

	// 2. Remove the quotes when they are not needed.
	var text string
	if err := json.Unmarshal(field.value, &text); err != nil || text == "" {
		return string(field.value)
	}
	needsQuotes := func(r rune) bool {
		return r == '"' || unicode.IsSpace(r) || unicode.Is(unicode.C, r)
	}
	if strings.ContainsFunc(text, needsQuotes) {
		return string(field.value)
	}
	return text
}
