// SPDX-License-Identifier: GPL-3.0-or-later

package ptnopprom

import (
	"maps"
	"net/netip"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// metricsSet contains the Prometheus metrics we export.
type metricsSet struct {
	// Spans whose `stdout.txt` entity we read.
	Spans *prometheus.CounterVec

	// LastDuration is the duration of the last successful stage with the
	// given labels, and LastDurationTime is when that stage ended.
	//
	// A new value replaces the previous one, so we lose the values that
	// live less than the interval between two scrapes.
	LastDuration     *prometheus.GaugeVec
	LastDurationTime *prometheus.GaugeVec

	// Bytes read and written by spans.
	IOBytes *prometheus.CounterVec

	// When a STUN lookup last returned each client address.
	ClientIPLastSeen *prometheus.GaugeVec
}

// metricsStageLabels are the labels shared by the span and stage metrics.
var metricsStageLabels = []string{
	"dns_query_name",
	"dns_query_type",
	"http_request_url",
	"protocol",
	"reflexive_addr_v4",
	"reflexive_addr_v6",
	"remote_addr",
	"tls_server_name",
}

// metricsSpanLabels are the labels of [*metricsSet.Spans].
var metricsSpanLabels = append([]string{
	"err_class",
	"failed_at",
	"family",
	"http_status",
	"pipeline",
}, metricsStageLabels...)

// metricsLastLabels are the labels of [*metricsSet.LastDuration].
var metricsLastLabels = append([]string{"pipeline", "stage"}, metricsStageLabels...)

// newMetricsSet creates a [*metricsSet] registered into reg.
func newMetricsSet(reg prometheus.Registerer) *metricsSet {
	f := promauto.With(reg)
	ms := &metricsSet{
		Spans: f.NewCounterVec(prometheus.CounterOpts{
			Name: "sonda_ptnop_spans_total",
			Help: "Number of ptnop spans processed.",
		}, metricsSpanLabels),

		LastDuration: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ptnop_last_duration_seconds",
			Help: "Duration of the last successful stage.",
		}, metricsLastLabels),

		LastDurationTime: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ptnop_last_duration_timestamp_seconds",
			Help: "Unix time when the last successful stage ended.",
		}, metricsLastLabels),

		IOBytes: f.NewCounterVec(prometheus.CounterOpts{
			Name: "sonda_ptnop_io_bytes_total",
			Help: "Application-layer bytes read and written on ptnop conns.",
		}, []string{"op"}),

		ClientIPLastSeen: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_client_ip_last_seen_timestamp_seconds",
			Help: "Unix time of the last STUN lookup returning this client address.",
		}, []string{"client_ip", "family"}),
	}

	// Create the series now. Otherwise, increase() misses the first span,
	// because it does not see the change from zero.
	ms.addIOBytes(0, 0)
	return ms
}

// Observe updates the metrics using the given unified event.
func (ms *metricsSet) Observe(uue *updateUnifiedEvent) {
	// 1. Count the span along with its outcome.
	stage := prometheus.Labels{
		"dns_query_name":    uue.DNSQueryName,
		"dns_query_type":    uue.DNSQueryType,
		"http_request_url":  uue.HTTPRequestUrl,
		"protocol":          uue.Protocol,
		"reflexive_addr_v4": uue.ReflexiveAddrV4,
		"reflexive_addr_v6": uue.ReflexiveAddrV6,
		"remote_addr":       uue.RemoteAddr,
		"tls_server_name":   uue.TLSServerName,
	}

	span := prometheus.Labels{
		"err_class":   uue.FailedErr,
		"failed_at":   "none",
		"family":      uue.Family,
		"http_status": "",
		"pipeline":    uue.Pipeline,
	}
	if uue.FailedAt != "" {
		span["failed_at"] = uue.FailedAt
	}

	if uue.HTTPResponseStatusCode > 0 {
		span["http_status"] = strconv.Itoa(uue.HTTPResponseStatusCode)
	}

	maps.Copy(span, stage)
	ms.Spans.With(span).Inc()

	// 2. Set the duration of each successful stage.
	for _, entry := range uue.Stages {
		labels := prometheus.Labels{"pipeline": uue.Pipeline, "stage": entry.Name}
		maps.Copy(labels, stage)
		ms.LastDuration.With(labels).Set(entry.Duration.Seconds())
		ms.LastDurationTime.With(labels).Set(float64(entry.End.UnixMilli()) / 1000)
	}

	// 3. Count the bytes.
	ms.addIOBytes(uue.ReadBytesTot, uue.WriteBytesTot)

	// 4. Remember when we last saw the client address.
	ms.setClientIPLastSeen(uue.STUNReflexiveAddr, uue.STUNTime)
}

// setClientIPLastSeen records that a STUN lookup returned addr at time t.
//
// We skip an invalid addr, including the empty one of non-STUN spans,
// and a zero t, since old spans have no time in the STUN event.
func (ms *metricsSet) setClientIPLastSeen(addr string, t time.Time) {
	parsed, err := netip.ParseAddr(addr)
	if err != nil || t.IsZero() {
		return
	}
	parsed = parsed.Unmap()
	ms.ClientIPLastSeen.With(prometheus.Labels{
		"client_ip": parsed.String(),
		"family":    metricsFamily(parsed),
	}).Set(float64(t.UnixMilli()) / 1000)
}

// metricsFamily returns the value of the family label for addr.
func metricsFamily(addr netip.Addr) string {
	if addr.Unmap().Is4() {
		return "ipv4"
	}
	return "ipv6"
}

// addIOBytes counts the bytes read and written by a span.
func (ms *metricsSet) addIOBytes(read, written int64) {
	ms.IOBytes.WithLabelValues("read").Add(float64(max(0, read)))
	ms.IOBytes.WithLabelValues("write").Add(float64(max(0, written)))
}
