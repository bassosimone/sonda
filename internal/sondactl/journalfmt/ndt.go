// SPDX-License-Identifier: GPL-3.0-or-later

package journalfmt

import (
	"bytes"
	"fmt"

	"github.com/bassosimone/unitscale"
)

// formatNDT formats the ndt events and returns whether it knew the event.
//
// See internal/measured/ndtserver for the events.
func (fw *Writer) formatNDT(out *bytes.Buffer, ev *event) bool {
	key := ev.SpanID + "/" + ev.Subtest
	switch ev.Msg {
	case "sondaNdtRunContext":
		fmt.Fprintf(out, "%s\n", fw.style(styleBold, "ndt"))

	case "locateDone":
		if ev.Err != nil {
			fmt.Fprintf(out, "  locate: %s\n", fw.formatResult(ev.Err))
			return true
		}
		fmt.Fprintf(out, "  locate: %s %s\n",
			fw.style(styleCyan, fmt.Sprintf("%d servers", ev.NumServers)), fw.formatElapsed(ev))

	case "tcpDialDone":
		fmt.Fprintf(out, "  %s: connect %s: %s %s\n",
			ev.Subtest, ev.RemoteAddr, fw.formatResult(ev.Err), fw.formatElapsed(ev))

	case "tlsHandshakeDone":
		if ev.Subtest == "" {
			return false // a ptnop event
		}
		fmt.Fprintf(out, "  %s: tls handshake with %s: %s %s\n",
			ev.Subtest, ev.TLSServerName, fw.formatResult(ev.Err), fw.formatElapsed(ev))

	case "wsUpgradeDone":
		fmt.Fprintf(out, "  %s: websocket upgrade: %s %s\n",
			ev.Subtest, fw.formatResult(ev.Err), fw.formatElapsed(ev))

	case "measurementStart":
		fw.ndt[key] = ev

	case "gotConnectionInfo":
		fmt.Fprintf(out, "  %s: server %s, uuid %s\n",
			ev.Subtest, fw.style(styleCyan, ev.Server), fw.style(styleCyan, ev.UUID))

	case "gotIOSample":
		fw.formatNDTSample(out, ev, fw.ndt[key])

	case "subtestDone":
		delete(fw.ndt, key)
		if ev.Err != nil {
			fmt.Fprintf(out, "  %s: %s\n", ev.Subtest, fw.formatResult(ev.Err))
			return true
		}
		fmt.Fprintf(out, "  %s: %s\n", ev.Subtest, fw.style(styleGreen, "done"))

	default:
		return false
	}
	return true
}

// formatNDTSample formats the progress and the speed of a subtest.
//
// The elapsed time of a sample counts from the measurementStart sample
// (see internal/measured/ndtserver/subtesttracer.go). We drop the samples
// without a measurementStart, and the samples of unknown subtests.
func (fw *Writer) formatNDTSample(out *bytes.Buffer, ev *event, start *event) {
	if start == nil || ev.Elapsed <= 0 {
		return
	}

	var count int64
	switch ev.Subtest {
	case "download":
		count = ev.TotalBytesRecv - start.TotalBytesRecv0
	case "upload":
		count = ev.TotalBytesSent - start.TotalBytesSent0
	default:
		return
	}
	speed := float64(count) * 8 / ev.Elapsed.Seconds()

	progress := 100.0
	if total := start.Deadline.Sub(start.T0); total > 0 {
		progress = min(100*ev.Elapsed.Seconds()/total.Seconds(), 100)
	}
	fmt.Fprintf(out, "  %s: %s %s\n", ev.Subtest,
		fw.style(styleDim, fmt.Sprintf("%3.0f%%", progress)),
		fw.style(styleCyan, unitscale.SI(speed, "bit/s")))
}
