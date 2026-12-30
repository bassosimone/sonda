// SPDX-License-Identifier: GPL-3.0-or-later

package ndtprom

import (
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/ndt/ndtarchival"
	"github.com/bassosimone/sonda/internal/ndt/ndtguts"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// metricsSet contains the Prometheus metrics we export.
//
// The speed, min RTT, and loss rate follow the definitions of the M-Lab
// ETL, which IQB uses (see https://github.com/m-lab/etl/blob/1ea8fa4/parser/ndt7_result.go#L133).
// We compute the speed on both sides, because the server measurements are
// sent inline with the test data and may arrive late or not at all.
type metricsSet struct {
	// Tests counts the ndt results by exit code.
	Tests *prometheus.CounterVec

	// Speeds is the average speed of each subtest and side.
	Speeds *prometheus.HistogramVec

	// LastSpeed is the speed of the last subtest for each client address,
	// and LastSpeedTime is when that subtest ended.
	//
	// We keep the values of the old addresses. Use LastSpeedTime to tell
	// whether a value is new.
	LastSpeed     *prometheus.GaugeVec
	LastSpeedTime *prometheus.GaugeVec

	// MinRTTs is the min RTT measured by the server during the download.
	MinRTTs *prometheus.HistogramVec

	// LastMinRTT and LastMinRTTTime are like LastSpeed and LastSpeedTime.
	LastMinRTT     *prometheus.GaugeVec
	LastMinRTTTime *prometheus.GaugeVec

	// LossRatios is the ratio of retransmitted to sent bytes measured by
	// the server during the download.
	LossRatios *prometheus.HistogramVec

	// LastLossRatio and LastLossRatioTime are like LastSpeed and LastSpeedTime.
	LastLossRatio     *prometheus.GaugeVec
	LastLossRatioTime *prometheus.GaugeVec

	// Measurements is the number of measurements of each subtest and side.
	Measurements *prometheus.HistogramVec

	// LastElapsed is the elapsed time of the last measurement of each
	// subtest and side, which shows how late the measurements arrived.
	//
	// Each side measures the elapsed time from its own zero, so compare
	// it with [ndtguts.SubtestDuration] rather than across sides.
	LastElapsed *prometheus.HistogramVec

	// IOBytes counts the bytes read and written by each subtest.
	IOBytes *prometheus.CounterVec
}

// metricsSideLabels are the labels of the [*metricsSet] histograms and gauges.
var metricsSideLabels = []string{
	"client_ip",
	"direction",
	"source",
}

// metricsCountBuckets are the buckets for the number of measurements.
//
// On 2026-12-26, we saw 27-50 server and 87-100 client measurements per subtest.
var metricsCountBuckets = []float64{0, 1, 5, 10, 20, 30, 40, 50, 60, 80, 100, 150, 200}

// metricsElapsedBuckets are the buckets in seconds for the elapsed time of the last
// measurement: 0.5 s steps up to 12 s, since a subtest lasts [ndtguts.SubtestDuration].
var metricsElapsedBuckets = prometheus.LinearBuckets(0.5, 0.5, 24)

// metricsLossBuckets are the buckets for the loss ratio: from 0.01% to ~82%.
var metricsLossBuckets = prometheus.ExponentialBuckets(0.0001, 2, 14)

// metricsTimeBuckets are the histogram buckets in seconds (same as ptnopprom).
var metricsTimeBuckets = prometheus.ExponentialBuckets(0.001, 2, 15)

// metricsSpeedBuckets are the histogram buckets (bit/s) using the
// Renard R10 series (ISO 3): 10 buckets per decade, ~26% apart (same as ptnopprom).
var metricsSpeedBuckets = []float64{
	1e05, 1.25e05, 1.6e05, 2e05, 2.5e05, 3.15e05, 4e05, 5e05, 6.3e05, 8e05, // 100 kbit/s
	1e06, 1.25e06, 1.6e06, 2e06, 2.5e06, 3.15e06, 4e06, 5e06, 6.3e06, 8e06, // Mbit/s
	1e07, 1.25e07, 1.6e07, 2e07, 2.5e07, 3.15e07, 4e07, 5e07, 6.3e07, 8e07,
	1e08, 1.25e08, 1.6e08, 2e08, 2.5e08, 3.15e08, 4e08, 5e08, 6.3e08, 8e08,
	1e09, 1.25e09, 1.6e09, 2e09, 2.5e09, 3.15e09, 4e09, 5e09, 6.3e09, 8e09, // Gbit/s
	1e10,
}

// newMetricsSet creates a [*metricsSet] registered into reg.
func newMetricsSet(reg prometheus.Registerer) *metricsSet {
	f := promauto.With(reg)
	ms := &metricsSet{
		Tests: f.NewCounterVec(prometheus.CounterOpts{
			Name: "sonda_ndt_tests_total",
			Help: "Number of ndt results processed.",
		}, []string{"exit_code"}),

		Speeds: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "sonda_ndt_speed_bits_per_second",
			Help:    "Average speed in bit/s of each subtest and side.",
			Buckets: metricsSpeedBuckets,
		}, metricsSideLabels),

		LastSpeed: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_speed_bits_per_second",
			Help: "Average speed in bit/s of the last subtest.",
		}, metricsSideLabels),

		LastSpeedTime: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_speed_timestamp_seconds",
			Help: "Unix time when the last subtest with a speed ended.",
		}, metricsSideLabels),

		MinRTTs: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "sonda_ndt_min_rtt_seconds",
			Help:    "Min RTT measured by the server during the download.",
			Buckets: metricsTimeBuckets,
		}, metricsSideLabels),

		LastMinRTT: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_min_rtt_seconds",
			Help: "Min RTT of the last download.",
		}, metricsSideLabels),

		LastMinRTTTime: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_min_rtt_timestamp_seconds",
			Help: "Unix time when the last download with a min RTT ended.",
		}, metricsSideLabels),

		LossRatios: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "sonda_ndt_loss_ratio",
			Help:    "Retransmitted to sent bytes measured by the server during the download.",
			Buckets: metricsLossBuckets,
		}, metricsSideLabels),

		LastLossRatio: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_loss_ratio",
			Help: "Retransmitted to sent bytes of the last download.",
		}, metricsSideLabels),

		LastLossRatioTime: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_loss_ratio_timestamp_seconds",
			Help: "Unix time when the last download with a loss ratio ended.",
		}, metricsSideLabels),

		Measurements: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "sonda_ndt_subtest_measurements",
			Help:    "Number of measurements of each subtest and side.",
			Buckets: metricsCountBuckets,
		}, metricsSideLabels),

		LastElapsed: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "sonda_ndt_last_measurement_elapsed_seconds",
			Help:    "Elapsed time of the last measurement of each subtest and side.",
			Buckets: metricsElapsedBuckets,
		}, metricsSideLabels),

		IOBytes: f.NewCounterVec(prometheus.CounterOpts{
			Name: "sonda_ndt_io_bytes_total",
			Help: "Bytes read and written on the ndt conns, below TLS.",
		}, []string{"direction", "op"}),
	}

	// Create the series now. Otherwise, increase() misses the first test,
	// because it does not see the change from zero.
	for _, direction := range []string{"download", "upload"} {
		ms.AddIOBytes(direction, 0, 0)
	}
	for _, exitCode := range []string{"0", "1"} {
		ms.Tests.WithLabelValues(exitCode)
	}
	return ms
}

// AddIOBytes counts the bytes read and written by the given subtest.
func (ms *metricsSet) AddIOBytes(direction string, read, written int64) {
	ms.IOBytes.WithLabelValues(direction, "read").Add(float64(max(0, read)))
	ms.IOBytes.WithLabelValues(direction, "write").Add(float64(max(0, written)))
}

// Observe updates the metrics using the given ndt result.
func (ms *metricsSet) Observe(resp *ndtrpc.Response) {
	// 1. Count the test along with its exit code.
	ms.Tests.WithLabelValues(strconv.Itoa(resp.ExitCode)).Inc()

	// 2. Find the subtests that started.
	var download, upload *ndtarchival.Subtest
	if resp.Download != nil {
		download = resp.Download.Download
	}
	if resp.Upload != nil {
		upload = resp.Upload.Upload
	}
	clientIP := metricsClientIP(download, upload)

	// 3. During the download, the server sends and the client receives.
	if download != nil {
		ms.observeSubtest(clientIP, "download", download, func(ti *ndtguts.WireTCPInfo) int64 {
			return ti.BytesAcked
		})
		ms.observeDownloadQuality(clientIP, download)
	}

	// 4. During the upload, the client sends and the server receives.
	if upload != nil {
		ms.observeSubtest(clientIP, "upload", upload, func(ti *ndtguts.WireTCPInfo) int64 {
			return ti.BytesReceived
		})
	}
}

// observeSubtest observes the number of measurements, the elapsed time of the last
// measurement, and the speed of both sides. The client speed uses the application-level
// bytes (AppInfo), which the server does not send. The server speed uses the
// serverBytes of the last server TCPInfo.
func (ms *metricsSet) observeSubtest(clientIP, direction string,
	st *ndtarchival.Subtest, serverBytes func(ti *ndtguts.WireTCPInfo) int64) {
	// 1. Observe the measurements of each side.
	sides := []struct {
		source   string
		messages []*ndtguts.WireMessage
	}{
		{"client", st.ClientMeasurements},
		{"server", st.ServerMeasurements},
	}
	for _, side := range sides {
		labels := prometheus.Labels{"client_ip": clientIP, "direction": direction, "source": side.source}
		ms.Measurements.With(labels).Observe(float64(len(side.messages)))
		if elapsed := metricsLastElapsed(side.messages); elapsed > 0 {
			ms.LastElapsed.With(labels).Observe(float64(elapsed) / 1e6)
		}
	}

	// 2. Observe the client speed.
	if ai := metricsLastAppInfo(st.ClientMeasurements); ai != nil {
		labels := prometheus.Labels{"client_ip": clientIP, "direction": direction, "source": "client"}
		ms.observeSpeed(labels, 8e6*float64(ai.NumBytes)/float64(ai.ElapsedTime), st.EndTime)
	}

	// 3. Observe the server speed.
	if ti := metricsLastTCPInfo(st.ServerMeasurements); ti != nil {
		labels := prometheus.Labels{"client_ip": clientIP, "direction": direction, "source": "server"}
		ms.observeSpeed(labels, 8e6*float64(serverBytes(ti))/float64(ti.ElapsedTime), st.EndTime)
	}
}

// observeSpeed observes the speed in bit/s of a subtest that ended at time t.
func (ms *metricsSet) observeSpeed(labels prometheus.Labels, speed float64, t time.Time) {
	ms.Speeds.With(labels).Observe(speed)
	ms.LastSpeed.With(labels).Set(speed)
	ms.LastSpeedTime.With(labels).Set(metricsUnixSeconds(t))
}

// metricsUnixSeconds returns t as a Unix time with millisecond precision.
func metricsUnixSeconds(t time.Time) float64 {
	return float64(t.UnixMilli()) / 1000
}

// observeDownloadQuality observes the min RTT and the loss ratio of the last
// server TCPInfo of the download, where the server is the sender.
func (ms *metricsSet) observeDownloadQuality(clientIP string, st *ndtarchival.Subtest) {
	ti := metricsLastTCPInfo(st.ServerMeasurements)
	if ti == nil {
		return
	}
	labels := prometheus.Labels{"client_ip": clientIP, "direction": "download", "source": "server"}
	if ti.MinRTT > 0 {
		minRTT := float64(ti.MinRTT) / 1e6
		ms.MinRTTs.With(labels).Observe(minRTT)
		ms.LastMinRTT.With(labels).Set(minRTT)
		ms.LastMinRTTTime.With(labels).Set(metricsUnixSeconds(st.EndTime))
	}
	if ti.BytesSent > 0 {
		lossRatio := float64(ti.BytesRetrans) / float64(ti.BytesSent)
		ms.LossRatios.With(labels).Observe(lossRatio)
		ms.LastLossRatio.With(labels).Set(lossRatio)
		ms.LastLossRatioTime.With(labels).Set(metricsUnixSeconds(st.EndTime))
	}
}

// metricsClientIP returns the client IP address that the server saw, without
// the port, or an empty string if no server measurement contains it.
func metricsClientIP(subtests ...*ndtarchival.Subtest) string {
	for _, st := range subtests {
		if st == nil {
			continue
		}
		for _, message := range st.ServerMeasurements {
			if message.ConnectionInfo == nil || message.ConnectionInfo.Client == "" {
				continue
			}
			host, _, err := net.SplitHostPort(message.ConnectionInfo.Client)
			if err != nil {
				return ""
			}
			return host
		}
	}
	return ""
}

// metricsLastAppInfo returns the last AppInfo with positive ElapsedTime, or nil.
func metricsLastAppInfo(messages []*ndtguts.WireMessage) *ndtguts.WireAppInfo {
	for _, message := range slices.Backward(messages) {
		if ai := message.AppInfo; ai != nil && ai.ElapsedTime > 0 {
			return ai
		}
	}
	return nil
}

// metricsLastTCPInfo returns the last TCPInfo with positive ElapsedTime, or nil.
func metricsLastTCPInfo(messages []*ndtguts.WireMessage) *ndtguts.WireTCPInfo {
	for _, message := range slices.Backward(messages) {
		if ti := message.TCPInfo; ti != nil && ti.ElapsedTime > 0 {
			return ti
		}
	}
	return nil
}

// metricsLastElapsed returns the largest ElapsedTime in microseconds among the
// AppInfo, BBRInfo, and TCPInfo of the messages, or zero if there is none.
func metricsLastElapsed(messages []*ndtguts.WireMessage) int64 {
	var elapsed int64
	for _, message := range messages {
		if message.AppInfo != nil {
			elapsed = max(elapsed, message.AppInfo.ElapsedTime)
		}
		if message.BBRInfo != nil {
			elapsed = max(elapsed, message.BBRInfo.ElapsedTime)
		}
		if message.TCPInfo != nil {
			elapsed = max(elapsed, message.TCPInfo.ElapsedTime)
		}
	}
	return elapsed
}
