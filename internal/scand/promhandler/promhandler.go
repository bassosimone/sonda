// SPDX-License-Identifier: GPL-3.0-or-later

// Package promhandler implements the gatherer and the HTTP handler
// exporting the sonda Prometheus metrics.
//
// At each scrape, the gatherer fetches the metrics from the
// `sonda-etld` metrics socket and merges them with the resource usage
// of the sonda cgroup v2 slice.
package promhandler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
)

// SocketName is the name of the `sonda-scand` metrics socket
// inside its runtime directory.
const SocketName = "metrics.sock"

// NewGatherer returns a [prometheus.Gatherer] gathering the `sonda-etld` metrics
// fetched from metricsSocket merged with the resource usage of the cgroup
// v2 sliceDir (e.g., `/sys/fs/cgroup/system.slice/system-sonda.slice`).
//
// When sliceDir is empty, the gatherer does not export the resource usage.
//
// When fetching or reading fails, the gatherer logs and omits the
// corresponding metrics, rather than failing the scrape, to avoid
// returning a 500.
//
// The ctx bounds the fetches from metricsSocket.
func NewGatherer(ctx context.Context, env *testable.Environ, logger *slog.Logger,
	metricsSocket, sliceDir string) prometheus.Gatherer {
	reg := prometheus.NewRegistry()
	if sliceDir != "" {
		reg.MustRegister(newCgroupCollector(env, logger, sliceDir))
	}
	return prometheus.Gatherers{
		prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
			return gatherRemote(ctx, env, logger, metricsSocket), nil
		}),
		reg,
	}
}

// New returns an [http.Handler] serving the metrics of the given gatherer.
func New(gatherer prometheus.Gatherer) http.Handler {
	return promhttp.HandlerFor(gatherer, promhttp.HandlerOpts{})
}

// gatherTimeout is the maximum time to fetch the metrics from sonda-etld.
//
// It must be shorter than the 10s default Prometheus scrape_timeout.
const gatherTimeout = 5 * time.Second

// gatherRemote fetches the metrics from the sonda-etld metricsSocket.
//
// Like [*cgroupCollector], when fetching fails, it logs and returns no metrics,
// rather than failing the scrape, to avoid returning a 500.
func gatherRemote(ctx context.Context, env *testable.Environ,
	logger *slog.Logger, metricsSocket string) []*dto.MetricFamily {
	ctx, cancel := context.WithTimeout(ctx, gatherTimeout)
	defer cancel()

	uconn, err := unixrpc.DialUnix(ctx, env, metricsSocket)
	if err != nil {
		logger.Warn("unixrpc.DialUnix", slog.Any("err", err), slog.String("path", metricsSocket))
		return nil
	}
	conn := metricsrpc.NewClientConn(uconn)
	defer conn.Close()

	families, err := conn.Gather(ctx)
	if err != nil {
		logger.Warn("metricsrpc.Gather", slog.Any("err", err))
		return nil
	}
	return families
}
