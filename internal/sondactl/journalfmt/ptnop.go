// SPDX-License-Identifier: GPL-3.0-or-later

package journalfmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
)

// formatPtnop formats the ptnop events and returns whether it knew the event.
//
// We assume `optimize: size`, where only the Done events exist (see the
// [ptnoprpc.Request] Optimize field). Thus, the prologue states the deadline,
// and each Done event ends an operation.
func (fw *Writer) formatPtnop(out *bytes.Buffer, ev *event) bool {
	switch ev.Msg {
	case "sondaPtnopRunContext":
		fw.formatPtnopPrologue(out, ev)

	case "connectDone":
		fmt.Fprintf(out, "  connect %s %s: %s %s\n",
			ev.Protocol, ev.RemoteAddr, fw.formatResult(ev.Err), fw.formatElapsed(ev))

	case "tlsHandshakeDone":
		fmt.Fprintf(out, "  tls handshake: %s%s %s\n",
			fw.formatResult(ev.Err), fw.formatALPN(ev), fw.formatElapsed(ev))

	case "dnsExchangeDone":
		fmt.Fprintf(out, "  dns exchange: %s %s\n", fw.formatResult(ev.Err), fw.formatElapsed(ev))

	case "stunExchangeDone":
		fmt.Fprintf(out, "  stun exchange: %s %s\n", fw.formatResult(ev.Err), fw.formatElapsed(ev))

	case "httpRoundTripDone":
		fmt.Fprintf(out, "  http round trip: %s %s\n", fw.formatHTTPResult(ev), fw.formatElapsed(ev))

	case "httpBodyStreamDone":
		fmt.Fprintf(out, "  http body: %s %s\n", fw.formatResult(ev.Err), fw.formatElapsed(ev))

	case "sondaDnsRecordsA":
		fmt.Fprintf(out, "  A %s\n", fw.style(styleCyan, strings.Join(ev.DNSRecordsList, " ")))

	case "sondaDnsRecordsAAAA":
		fmt.Fprintf(out, "  AAAA %s\n", fw.style(styleCyan, strings.Join(ev.DNSRecordsList, " ")))

	case "sondaDnsRecordsCNAME":
		fmt.Fprintf(out, "  CNAME %s\n", fw.style(styleCyan, strings.Join(ev.DNSRecordsList, " ")))

	case "stunBindingResult":
		fmt.Fprintf(out, "  stun reflexive address %s\n",
			fw.style(styleCyan, fmt.Sprintf("%s:%d", ev.StunReflexiveAddr, ev.StunReflexivePort)))

	case "sondaFailure":
		text := "FAIL " + ev.Operation + ": "
		if ev.Err != nil {
			text += *ev.Err
		}
		fmt.Fprintf(out, "  %s\n", fw.style(styleRed, text))

	default:
		return false
	}
	return true
}

// formatPtnopPrologue formats the pipeline, the target, and the timeout.
func (fw *Writer) formatPtnopPrologue(out *bytes.Buffer, ev *event) {
	var req ptnoprpc.Request
	if err := json.Unmarshal(ev.Request, &req); err != nil {
		return
	}

	fields := []string{req.Pipeline, req.AddrPort}
	if req.HTTPHost != "" {
		fields = append(fields, req.HTTPScheme+"://"+req.HTTPHost+req.URLPath)
	}
	if req.DNSQueryName != "" {
		fields = append(fields, req.DNSQueryType, req.DNSQueryName)
	}

	header := fw.style(styleBold, strings.Join(fields, " "))

	// An older sonda-measured does not log the deadline.
	if !ev.Deadline.IsZero() && !ev.T.IsZero() {
		header += " " + fw.style(styleDim, "(timeout "+formatDuration(ev.Deadline.Sub(ev.T))+")")
	}
	fmt.Fprintf(out, "%s\n", header)
}

// formatALPN returns the negotiated protocol, if any, preceded by a comma.
func (fw *Writer) formatALPN(ev *event) string {
	if ev.TLSNegotiatedProtocol == "" {
		return ""
	}
	return ", " + fw.style(styleCyan, ev.TLSNegotiatedProtocol)
}

// formatHTTPResult returns the error in red, or the status code: green
// below 400, otherwise yellow, because such status codes are data that
// may be worth a look, not failures of the measurement.
func (fw *Writer) formatHTTPResult(ev *event) string {
	if ev.Err != nil && *ev.Err != "" {
		return fw.formatResult(ev.Err)
	}
	code := styleGreen
	if ev.HTTPResponseStatusCode >= 400 {
		code = styleYellow
	}
	return fw.style(code, fmt.Sprintf("%d", ev.HTTPResponseStatusCode))
}
