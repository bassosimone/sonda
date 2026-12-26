// SPDX-License-Identifier: GPL-3.0-or-later

// Package promhandler implements the HTTP handler exporting the sonda
// Prometheus metrics.
//
// At each scrape, the handler fetches the ptnop metrics from the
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

// New returns an [http.Handler] serving the ptnop metrics fetched from
// metricsSocket merged with the resource usage of the cgroup v2 sliceDir
// (e.g., `/sys/fs/cgroup/system.slice/system-sonda.slice`).
//
// When sliceDir is empty, the handler does not export the resource usage.
//
// When fetching or reading fails, the handler logs and omits the
// corresponding metrics, rather than failing the scrape, to avoid
// returning a 500.
//
// The ctx bounds the fetches from metricsSocket.
func New(ctx context.Context, env *testable.Environ, logger *slog.Logger,
	metricsSocket, sliceDir string) http.Handler {
	reg := prometheus.NewRegistry()
	if sliceDir != "" {
		reg.MustRegister(newCgroupCollector(env, logger, sliceDir))
	}
	gatherers := prometheus.Gatherers{
		prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
			return gatherRemote(ctx, env, logger, metricsSocket), nil
		}),
		reg,
	}
	return promhttp.HandlerFor(gatherers, promhttp.HandlerOpts{})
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
	defer uconn.Close()

	families, err := metricsrpc.NewClientConn(uconn).Gather(ctx)
	if err != nil {
		logger.Warn("metricsrpc.Gather", slog.Any("err", err))
		return nil
	}
	return families
}
