// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/cmd/internal/plugincommand"
	"github.com/bassosimone/sonda/internal/config"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/bassosimone/sonda/internal/testable"
	"github.com/bassosimone/sonda/internal/unixrpc"
	"github.com/bassosimone/vflag"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
)

func main() {
	plugincommand.Main(0, realMain)
}

// validHost maps valid host names to true.
var validHost = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"::1":       true,
}

// validateHostHandler ensures that the host is localhost-adjacent so that a DNS rebinding
// attack does not allow a browser to reach out to our service.
func validateHostHandler(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if !validHost[req.Host] {
			addr, _, err := net.SplitHostPort(req.Host)
			if err != nil || !validHost[addr] {
				rw.WriteHeader(http.StatusMisdirectedRequest)
				return
			}
			// fallthrough
		}
		mux.ServeHTTP(rw, req)
	})
}

func realMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Set the command defaults.
	var (
		etldRuntimeDir = config.EtldRuntimeDir
		httpEpnt       = "127.0.0.1:9774"
		sliceDir       = cgroupDefaultSliceDir
	)

	// Parse command line flags.
	fset := vflag.NewFlagSet("sonda-etl-ptnop-prom", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		"Export sonda Prometheus metrics.",
		"Fetch the ptnop metrics from `$etldRuntimeDir/ptnop-metrics.sock` at each scrape.",
		"Read the resource usage of the sonda slice from `--slice-dir`.",
		"Export metrics at `--http <endpoint>`.",
	)

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&etldRuntimeDir, 0, "etld-runtime-dir",
		"Runtime `DIR` containing the `sonda-etld` unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&httpEpnt, 0, "http",
		"Export Prometheus metrics at the given `EPNT`.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&sliceDir, 0, "slice-dir",
		"Read the slice resource usage from the cgroup v2 `DIR`.",
		"Default: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using ExitOnError

	// Emit structured logs to stderr.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// Compute the metrics socket path.
	metricsSocket, err := config.EtldMetricsSocketPath(etldRuntimeDir, "ptnop")
	if err != nil {
		logger.Error("config.EtldMetricsSocketPath", slog.Any("err", err))
		env.Exit(1)
	}

	// Merge the ptnop metrics of sonda-etld with the local cgroup metrics.
	reg := prometheus.NewRegistry()
	reg.MustRegister(newCgroupCollector(env, logger, sliceDir))
	gatherers := prometheus.Gatherers{
		prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
			return gatherRemote(ctx, env, logger, metricsSocket), nil
		}),
		reg,
	}

	// Create the listener for HTTP
	listener, err := env.ListenConfig.Listen(ctx, "tcp", httpEpnt)
	if err != nil {
		logger.Error("env.ListenConfig.Listen", slog.Any("err", err))
		env.Exit(1)
	}
	logger.Info("listening", slog.String("addr", httpEpnt))

	// Setup the HTTP mux exporting metrics and the server
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(gatherers, promhttp.HandlerOpts{}))
	srvr := &http.Server{
		Handler:             validateHostHandler(mux),
		ReadTimeout:         30 * time.Second,
		ReadHeaderTimeout:   30 * time.Second,
		WriteTimeout:        30 * time.Second,
		IdleTimeout:         30 * time.Second,
		MaxHeaderBytes:      1 << 20,
		MaxHeaderValueCount: 1 << 10,
	}
	stop := context.AfterFunc(ctx, func() {
		srvr.Close()
	})
	defer stop()

	// Serve and handle the case where the server is closed
	err = srvr.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	if err != nil {
		logger.Error("srvr.Serve", slog.Any("err", err))
		env.Exit(1)
	}

	// Stop listening.
	listener.Close()
	return nil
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
