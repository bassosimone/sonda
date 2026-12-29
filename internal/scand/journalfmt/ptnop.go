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
func formatPtnop(out *bytes.Buffer, ev *event) bool {
	switch ev.Msg {
	case "sondaPtnopRunContext":
		formatPtnopPrologue(out, ev)

	case "connectDone":
		fmt.Fprintf(out, "  connect %s %s: %s (%s)\n",
			ev.Protocol, ev.RemoteAddr, formatResult(ev.Err), formatDuration(ev.T.Sub(ev.T0)))

	case "tlsHandshakeDone":
		fmt.Fprintf(out, "  tls handshake: %s%s (%s)\n",
			formatResult(ev.Err), formatALPN(ev), formatDuration(ev.T.Sub(ev.T0)))

	case "dnsExchangeDone":
		fmt.Fprintf(out, "  dns exchange: %s (%s)\n", formatResult(ev.Err), formatDuration(ev.T.Sub(ev.T0)))

	case "httpRoundTripDone":
		result := formatResult(ev.Err)
		if ev.Err == nil {
			result = fmt.Sprintf("%d", ev.HTTPResponseStatusCode)
		}
		fmt.Fprintf(out, "  http round trip: %s (%s)\n", result, formatDuration(ev.T.Sub(ev.T0)))

	case "httpBodyStreamDone":
		fmt.Fprintf(out, "  http body: %s (%s)\n", formatResult(ev.Err), formatDuration(ev.T.Sub(ev.T0)))

	case "sondaDnsRecordsA":
		fmt.Fprintf(out, "  A %s\n", strings.Join(ev.DNSRecordsList, " "))

	case "sondaDnsRecordsAAAA":
		fmt.Fprintf(out, "  AAAA %s\n", strings.Join(ev.DNSRecordsList, " "))

	case "sondaDnsRecordsCNAME":
		fmt.Fprintf(out, "  CNAME %s\n", strings.Join(ev.DNSRecordsList, " "))

	case "stunBindingResult":
		fmt.Fprintf(out, "  stun reflexive address %s:%d\n", ev.StunReflexiveAddr, ev.StunReflexivePort)

	case "sondaFailure":
		fmt.Fprintf(out, "  FAIL %s: %s\n", ev.Operation, formatResult(ev.Err))

	default:
		return false
	}
	return true
}

// formatPtnopPrologue formats the pipeline, the target, and the timeout.
func formatPtnopPrologue(out *bytes.Buffer, ev *event) {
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

	// An older sonda-measured does not log the deadline.
	if !ev.Deadline.IsZero() && !ev.T.IsZero() {
		fields = append(fields, "(timeout "+formatDuration(ev.Deadline.Sub(ev.T))+")")
	}
	fmt.Fprintf(out, "%s\n", strings.Join(fields, " "))
}

// formatALPN returns the negotiated protocol, if any, preceded by a comma.
func formatALPN(ev *event) string {
	if ev.TLSNegotiatedProtocol == "" {
		return ""
	}
	return ", " + ev.TLSNegotiatedProtocol
}
