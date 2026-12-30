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

	// LastSpeed is the average speed of the last subtest for each client
	// address and side, and LastSpeedTime is when that subtest ended.
	//
	// We keep the values of the old addresses. Use LastSpeedTime to tell
	// whether a value is new.
	LastSpeed     *prometheus.GaugeVec
	LastSpeedTime *prometheus.GaugeVec

	// LastMinRTT is the min RTT measured by the server during the download.
	// LastMinRTT and LastMinRTTTime are like LastSpeed and LastSpeedTime.
	LastMinRTT     *prometheus.GaugeVec
	LastMinRTTTime *prometheus.GaugeVec

	// LastLossRatio is the ratio of retransmitted to sent bytes measured by
	// the server during the download.
	// LastLossRatio and LastLossRatioTime are like LastSpeed and LastSpeedTime.
	LastLossRatio     *prometheus.GaugeVec
	LastLossRatioTime *prometheus.GaugeVec

	// IOBytes counts the bytes read and written by each subtest.
	IOBytes *prometheus.CounterVec
}

// metricsSideLabels are the labels of the [*metricsSet] gauges.
var metricsSideLabels = []string{
	"client_ip",
	"direction",
	"source",
}

// newMetricsSet creates a [*metricsSet] registered into reg.
func newMetricsSet(reg prometheus.Registerer) *metricsSet {
	f := promauto.With(reg)
	ms := &metricsSet{
		Tests: f.NewCounterVec(prometheus.CounterOpts{
			Name: "sonda_ndt_tests_total",
			Help: "Number of ndt results processed.",
		}, []string{"exit_code"}),

		LastSpeed: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_speed_bits_per_second",
			Help: "Average speed in bit/s of the last subtest.",
		}, metricsSideLabels),

		LastSpeedTime: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_speed_timestamp_seconds",
			Help: "Unix time when the last subtest with a speed ended.",
		}, metricsSideLabels),

		LastMinRTT: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_min_rtt_seconds",
			Help: "Min RTT of the last download.",
		}, metricsSideLabels),

		LastMinRTTTime: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_min_rtt_timestamp_seconds",
			Help: "Unix time when the last download with a min RTT ended.",
		}, metricsSideLabels),

		LastLossRatio: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_loss_ratio",
			Help: "Retransmitted to sent bytes of the last download.",
		}, metricsSideLabels),

		LastLossRatioTime: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_ndt_last_loss_ratio_timestamp_seconds",
			Help: "Unix time when the last download with a loss ratio ended.",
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

// observeSubtest sets the speed of both sides. The client speed uses the application-level
// bytes (AppInfo), which the server does not send. The server speed uses the
// serverBytes of the last server TCPInfo.
func (ms *metricsSet) observeSubtest(clientIP, direction string,
	st *ndtarchival.Subtest, serverBytes func(ti *ndtguts.WireTCPInfo) int64) {
	// 1. Set the client speed.
	if ai := metricsLastAppInfo(st.ClientMeasurements); ai != nil {
		labels := prometheus.Labels{"client_ip": clientIP, "direction": direction, "source": "client"}
		ms.observeSpeed(labels, 8e6*float64(ai.NumBytes)/float64(ai.ElapsedTime), st.EndTime)
	}

	// 2. Set the server speed.
	if ti := metricsLastTCPInfo(st.ServerMeasurements); ti != nil {
		labels := prometheus.Labels{"client_ip": clientIP, "direction": direction, "source": "server"}
		ms.observeSpeed(labels, 8e6*float64(serverBytes(ti))/float64(ti.ElapsedTime), st.EndTime)
	}
}

// observeSpeed sets the speed in bit/s of a subtest that ended at time t.
func (ms *metricsSet) observeSpeed(labels prometheus.Labels, speed float64, t time.Time) {
	ms.LastSpeed.With(labels).Set(speed)
	ms.LastSpeedTime.With(labels).Set(metricsUnixSeconds(t))
}

// metricsUnixSeconds returns t as a Unix time with millisecond precision.
func metricsUnixSeconds(t time.Time) float64 {
	return float64(t.UnixMilli()) / 1000
}

// observeDownloadQuality sets the min RTT and the loss ratio of the last
// server TCPInfo of the download, where the server is the sender.
func (ms *metricsSet) observeDownloadQuality(clientIP string, st *ndtarchival.Subtest) {
	ti := metricsLastTCPInfo(st.ServerMeasurements)
	if ti == nil {
		return
	}
	labels := prometheus.Labels{"client_ip": clientIP, "direction": "download", "source": "server"}
	if ti.MinRTT > 0 {
		minRTT := float64(ti.MinRTT) / 1e6
		ms.LastMinRTT.With(labels).Set(minRTT)
		ms.LastMinRTTTime.With(labels).Set(metricsUnixSeconds(st.EndTime))
	}
	if ti.BytesSent > 0 {
		lossRatio := float64(ti.BytesRetrans) / float64(ti.BytesSent)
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
