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
		fmt.Fprintf(out, "ndt\n")

	case "locateDone":
		if ev.Err != nil {
			fmt.Fprintf(out, "  locate: %s\n", *ev.Err)
			return true
		}
		fmt.Fprintf(out, "  locate: %d servers (%s)\n", ev.NumServers, formatDuration(ev.T.Sub(ev.T0)))

	case "tcpDialDone":
		fmt.Fprintf(out, "  %s: connect %s: %s (%s)\n",
			ev.Subtest, ev.RemoteAddr, formatResult(ev.Err), formatDuration(ev.T.Sub(ev.T0)))

	case "tlsHandshakeDone":
		if ev.Subtest == "" {
			return false // a ptnop event
		}
		fmt.Fprintf(out, "  %s: tls handshake with %s: %s (%s)\n",
			ev.Subtest, ev.TLSServerName, formatResult(ev.Err), formatDuration(ev.T.Sub(ev.T0)))

	case "wsUpgradeDone":
		fmt.Fprintf(out, "  %s: websocket upgrade: %s (%s)\n",
			ev.Subtest, formatResult(ev.Err), formatDuration(ev.T.Sub(ev.T0)))

	case "measurementStart":
		fw.ndt[key] = ev

	case "gotConnectionInfo":
		fmt.Fprintf(out, "  %s: server %s, uuid %s\n", ev.Subtest, ev.Server, ev.UUID)

	case "gotIOSample":
		fw.formatNDTSample(out, ev, fw.ndt[key])

	case "subtestDone":
		delete(fw.ndt, key)
		if ev.Err != nil {
			fmt.Fprintf(out, "  %s: %s\n", ev.Subtest, *ev.Err)
			return true
		}
		fmt.Fprintf(out, "  %s: done\n", ev.Subtest)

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
	fmt.Fprintf(out, "  %s: %3.0f%% %s\n", ev.Subtest, progress, unitscale.SI(speed, "bit/s"))
}
