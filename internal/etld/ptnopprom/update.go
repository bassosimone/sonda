// SPDX-License-Identifier: GPL-3.0-or-later

package ptnopprom

import (
	"bufio"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/bassosimone/sonda/internal/measured/ptnopdata"
	"github.com/bassosimone/sonda/internal/scand/spool"
)

// updateMaxLineSize is the maximum accepted line size.
const updateMaxLineSize = 1 << 19

// updateUnifiedEvent is the unified event used to update Prometheus metrics.
type updateUnifiedEvent struct {
	SpanID string

	Pipeline string
	Family   string

	LocalAddr  string
	RemoteAddr string
	Protocol   string

	ReflexiveAddrV4 string
	ReflexiveAddrV6 string

	ConnectDuration        time.Duration
	DNSExchangeDuration    time.Duration
	HTTPBodyStreamDuration time.Duration
	HTTPRoundTripDuration  time.Duration
	TLSHandshakeDuration   time.Duration

	ConnectErr        string
	DNSExchangeErr    string
	HTTPBodyStreamErr string
	HTTPRoundTripErr  string
	TLSHandshakeErr   string

	TLSServerName         string
	TLSCipherSuite        string
	TLSNegotiatedProtocol string
	TLSVersion            string

	HTTPRequestMethod      string
	HTTPRequestUrl         string
	HTTPResponseStatusCode int

	DNSQueryName      string
	DNSQueryType      string
	DNSServerProtocol string

	STUNReflexiveAddr string
	STUNTime          time.Time

	// Stages contains the stages that did not fail, in order.
	Stages []updateStage

	ReadBytesTot  int64
	WriteBytesTot int64
	ConnLifetime  time.Duration

	// FailedAt is the `msg` of the first stage that failed with an error
	// other than `ESKIP`, or empty if no stage failed.
	FailedAt string

	// FailedErr is the `errClass` of the FailedAt stage.
	FailedErr string
}

// updateStage is a stage of a span (e.g., the DNS exchange).
type updateStage struct {
	// Name is the `msg` of the event without the `Done` suffix.
	Name string

	// Duration is the time between the start and the end.
	Duration time.Duration

	// End is when the stage ended.
	End time.Time
}

// maybeAddStage adds the stage that ev ends unless the stage failed.
//
// We also skip durations <= 0, like [metricsObserveStageDuration].
func (uue *updateUnifiedEvent) maybeAddStage(ev *ptnopdata.Event) {
	if d := ev.T.Sub(ev.T0); d > 0 && ev.ErrClass == "" {
		uue.Stages = append(uue.Stages, updateStage{
			Name:     strings.TrimSuffix(ev.Msg, "Done"),
			Duration: d,
			End:      ev.T,
		})
	}
}

// maybeSetFailedAt sets the name of the first event message that failed thus
// not considering "ESKIP" failures into the pipeline failure computation.
func (uue *updateUnifiedEvent) maybeSetFailedAt(ev *ptnopdata.Event) {
	if uue.FailedAt == "" && ev.ErrClass != "" && ev.ErrClass != "ESKIP" {
		uue.FailedAt = ev.Msg
		uue.FailedErr = ev.ErrClass
	}
}

// Update updates the [*updateUnifiedEvent] using the given [*ptnopdata.Event].
func (uue *updateUnifiedEvent) Update(ev *ptnopdata.Event) {
	uue.SpanID = ev.SpanID
	if ev.LocalAddr != "" {
		uue.LocalAddr = ev.LocalAddr
	}
	if ev.RemoteAddr != "" {
		uue.RemoteAddr = ev.RemoteAddr
	}
	if ev.Protocol != "" {
		uue.Protocol = ev.Protocol
	}
	if ev.ReflexiveAddrV4 != "" {
		uue.ReflexiveAddrV4 = ev.ReflexiveAddrV4
	}
	if ev.ReflexiveAddrV6 != "" {
		uue.ReflexiveAddrV6 = ev.ReflexiveAddrV6
	}

	switch ev.Msg {
	case "connectDone":
		uue.ConnectDuration = ev.T.Sub(ev.T0)
		uue.ConnectErr = ev.ErrClass
		uue.maybeSetFailedAt(ev)
		uue.maybeAddStage(ev)

	case "dnsExchangeDone":
		uue.DNSExchangeDuration = ev.T.Sub(ev.T0)
		uue.DNSExchangeErr = ev.ErrClass
		uue.maybeSetFailedAt(ev)
		uue.maybeAddStage(ev)
		uue.DNSQueryName = ev.DNSQueryName
		uue.DNSQueryType = ev.DNSQueryType
		uue.DNSServerProtocol = ev.DNSServerProtocol

	case "httpBodyStreamDone":
		uue.HTTPBodyStreamDuration = ev.T.Sub(ev.T0)
		uue.HTTPBodyStreamErr = ev.ErrClass
		uue.maybeSetFailedAt(ev)
		uue.maybeAddStage(ev)

	case "httpRoundTripDone":
		uue.HTTPRoundTripDuration = ev.T.Sub(ev.T0)
		uue.HTTPRoundTripErr = ev.ErrClass
		uue.maybeSetFailedAt(ev)
		uue.maybeAddStage(ev)
		uue.HTTPRequestMethod = ev.HTTPRequestMethod
		uue.HTTPRequestUrl = ev.HTTPRequestUrl
		uue.HTTPResponseStatusCode = ev.HTTPResponseStatusCode

	case "closeDone":
		uue.ReadBytesTot = ev.IOTotalBytesRead
		uue.WriteBytesTot = ev.IOTotalBytesWritten
		uue.ConnLifetime = ev.ConnLifetime

	case "sondaPtnopRunContext":
		if ev.Request != nil {
			uue.Pipeline = ev.Request.Pipeline
			uue.Family = updateFamily(ev.Request.AddrPort)
		}

	case "stunBindingResult":
		uue.STUNReflexiveAddr = ev.STUNReflexiveAddr
		uue.STUNTime = ev.T

	case "stunExchangeDone":
		uue.maybeSetFailedAt(ev)
		uue.maybeAddStage(ev)

	case "tlsHandshakeDone":
		uue.TLSHandshakeDuration = ev.T.Sub(ev.T0)
		uue.TLSHandshakeErr = ev.ErrClass
		uue.maybeSetFailedAt(ev)
		uue.maybeAddStage(ev)
		uue.TLSServerName = ev.TLSServerName
		uue.TLSCipherSuite = ev.TLSCipherSuite
		uue.TLSNegotiatedProtocol = ev.TLSNegotiatedProtocol
		uue.TLSVersion = ev.TLSVersion
	}
}

// updateFamily returns the family of addrPort ("ipv4" or "ipv6"), or an
// empty string if addrPort is invalid.
func updateFamily(addrPort string) string {
	parsed, err := netip.ParseAddrPort(addrPort)
	if err != nil {
		return ""
	}
	return metricsFamily(parsed.Addr())
}

// Ingest updates Prometheus metrics based on the content of the span with the given ID.
//
// On success, it logs the number of processed events.
//
// This method is concurrency safe.
func (p *Pipeline) Ingest(spanID string) error {
	// Open the span directory.
	spanDir, err := spool.OpenSpanDir(p.spoolDir, "ptnop", spanID)
	if err != nil {
		return fmt.Errorf("spool.OpenSpanDir: %w", err)
	}

	// Open the source entity: `stdout.txt` inside the current span.
	source, err := spanDir.OpenEntity("stdout.txt")
	if err != nil {
		return err
	}
	defer source.Close()

	// Create the scanner.
	scanner := bufio.NewScanner(source)
	scanner.Buffer(nil, updateMaxLineSize)

	// Walk through all input lines.
	var (
		lineID       int64
		numProcessed int64
		unified      = &updateUnifiedEvent{}
	)
	for scanner.Scan() {
		line := scanner.Bytes()
		lineID += 1
		if len(line) <= 0 {
			continue
		}

		ev, err := ptnopdata.ParseEvent(line)
		if err != nil {
			p.logger.Warn(
				"ptnopdata.ParseEvent",
				slog.Any("err", err),
				slog.Int64("line", lineID),
				slog.String("spanID", spanDir.ID()),
			)
			continue
		}

		numProcessed += 1
		unified.Update(ev)
	}

	// Bail if we could not read the whole file.
	if err := scanner.Err(); err != nil {
		return err
	}

	// Update Prometheus metrics and return.
	if numProcessed > 0 {
		p.metrics.Observe(unified)
	}
	p.logger.Info(
		"Ingest",
		slog.Int64("numEventsProcessed", numProcessed),
		slog.String("spanId", spanID),
	)
	return nil
}
