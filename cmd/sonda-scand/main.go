// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/command"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/bassosimone/sonda/internal/scand/promhandler"
	"github.com/bassosimone/sonda/internal/scand/scan"
	"github.com/bassosimone/sonda/internal/scand/spool"
	"github.com/bassosimone/vflag"
)

func main() {
	command.Main(mainMain)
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

func mainMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Set the command defaults.
	presets := config.Defaults()
	configErr := config.ReadDefaultsInto(env, presets)
	var (
		cfg           = scan.NewConfig()
		httpAddress   = presets.Metrics.HTTP.Address
		runtimeDir    = config.ScandRuntimeDir
		sliceDir      = ""
		spoolGCMaxAge = time.Duration(presets.Spool.GC.MaxAge)
	)

	// Parse command line flags.
	fset := vflag.NewFlagSet("sonda-scand", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		"Run the `*.yml` workflows in the `--workflow-dir` directories when they are due. "+
			"Each step sends a measurement request to the `sonda-measured` server "+
			"listening in `--measured-runtime-dir`, and stores the results in the spool. "+
			"After each workflow, ask the `sonda-etld` server listening in "+
			"`--etld-runtime-dir` to ingest the results into the workflow pipelines.",
		"Serve sonda Prometheus metrics on the `metrics.sock` Unix socket in "+
			"`--runtime-dir` and, when `--metrics-http-address` is not empty, "+
			"over HTTP at that address. Fetch the ptnop metrics from `sonda-etld` at each scrape and "+
			"when `--slice-dir` is not empty, read the resource usage of the sonda slice from it.",
		"Every hour, remove from `--spool-dir` the spans older than "+
			"`--spool-gc-max-age`, including incomplete ones.",
	)

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&cfg.EtldRuntimeDir, 0, "etld-runtime-dir",
		"Runtime `DIR` containing the `sonda-etld` unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&cfg.MeasuredRuntimeDir, 0, "measured-runtime-dir",
		"Runtime `DIR` containing the `sonda-measured` unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&httpAddress, 0, "metrics-http-address",
		"Export Prometheus metrics at the given TCP `ADDR`.",
		"An empty value disables serving the metrics.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&runtimeDir, 0, "runtime-dir",
		"Runtime `DIR` containing the unix socket.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&sliceDir, 0, "slice-dir",
		"Read the slice resource usage from the cgroup v2 `DIR`.",
		"An empty value disables reading the slice resource usage.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&cfg.SpoolDir, 0, "spool-dir",
		"Top-level spool `DIR` containing the data type directories.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&cfg.StateDir, 0, "state-dir",
		"State `DIR` in which to write the scheduler state.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.DurationVar(&spoolGCMaxAge, 0, "spool-gc-max-age",
		"Remove spans older than `DURATION` from the spool.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringSliceVar(&cfg.WorkflowDirs, 0, "workflow-dir",
		"Load the `*.yml` workflow files from `DIR` (required).",
		"Can be repeated. When a file name appears in more than one `DIR`, the last `DIR` wins.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using ExitOnError

	// Emit structured logs to stderr.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// Defer reporting config errors after flag parsing to honor `-h/--help`.
	if configErr != nil {
		logger.Error("config.ReadDefaultsInto", slog.Any("err", configErr))
		env.Exit(1)
	}

	// Make sure there is something to do.
	if len(cfg.WorkflowDirs) <= 0 {
		logger.Error("no `--workflow-dir` specified; nothing to do.")
		env.Exit(2)
	}

	// Compute the path of the etld metrics socket.
	etldMetricsSocket, err := metricsrpc.SocketPath(cfg.EtldRuntimeDir, "ptnop")
	if err != nil {
		logger.Error("metricsrpc.SocketPath", slog.Any("err", err))
		env.Exit(1)
	}

	// Create the metrics listening socket.
	metricsServer, err := unixrpc.ListenUnix(ctx, env, filepath.Join(runtimeDir, promhandler.SocketName))
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	metricsServer.Logger = logger.With(slog.String("service", "metrics"))

	// Open the spool for garbage collection.
	spoolRootDir, err := spool.NewRootDir(env, cfg.SpoolDir)
	if err != nil {
		logger.Error("spool.NewRootDir", slog.Any("err", err))
		env.Exit(1)
	}

	// Prepare for managing a pool of goroutines. When a server fails,
	// cancel the context, so that all the goroutines stop.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := &atomic.Bool{}
	wg := &sync.WaitGroup{}

	// Create the gatherer shared by the metrics socket and the HTTP server.
	gatherer := promhandler.NewGatherer(ctx, env, logger, etldMetricsSocket, sliceDir)

	// Serve the metrics on the Unix socket.
	wg.Go(func() {
		if err := metricsServer.Serve(ctx, metricsrpc.NewUnixRPCHandler(gatherer)); err != nil {
			// note: log message already printed
			failed.Store(true)
			cancel()
		}
	})

	// Serve the /metrics endpoint if needed.
	if httpAddress != "" {
		listener, err := env.ListenConfig.Listen(ctx, "tcp", httpAddress)
		if err != nil {
			logger.Error("env.ListenConfig.Listen", slog.Any("err", err))
			env.Exit(1)
		}
		defer listener.Close()
		logger.Info("listening", slog.String("addr", httpAddress))

		mux := http.NewServeMux()
		mux.Handle("/metrics", promhandler.New(gatherer))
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

		wg.Go(func() {
			err := srvr.Serve(listener)
			if errors.Is(err, http.ErrServerClosed) {
				return
			}
			logger.Error("srvr.Serve", slog.Any("err", err))
			failed.Store(true)
			cancel()
		})
	}

	// Run the scan service in the background.
	wg.Go(func() {
		scanLoop(ctx, env, logger.With(slog.String("service", "scan")), cfg)
	})

	// Run the gc service in the background.
	wg.Go(func() {
		gcLoop(ctx, logger.With(slog.String("service", "gc")), spoolRootDir, spoolGCMaxAge)
	})

	// Wait for the background goroutines to stop.
	wg.Wait()
	if failed.Load() {
		env.Exit(1)
	}
	return nil
}

// retryDelay is the delay before the next scan when a scan fails.
//
// Without it, the due workflows would remain due and the loop would
// retry immediately.
const retryDelay = time.Minute

// scanLoop runs [scan.Run] and then waits until the earliest next run,
// or for [retryDelay] if [scan.Run] fails, until ctx is done.
func scanLoop(ctx context.Context, env *testable.Environ, logger *slog.Logger, cfg *scan.Config) {
	for {
		wait := retryDelay
		if result, err := scan.Run(ctx, env, logger, cfg); err == nil {
			wait = max(0, time.Until(result.NextRun))
		}
		logger.Debug("waiting", slog.Duration("wait", wait))

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// gcFirstDelay is the delay before the first spool garbage collection.
const gcFirstDelay = time.Minute

// gcInterval is the delay between the end of a spool garbage
// collection and the start of the next one.
const gcInterval = time.Hour

// gcLoop removes the spans older than maxAge from the spool after
// [gcFirstDelay] and then every [gcInterval], until ctx is done.
func gcLoop(ctx context.Context, logger *slog.Logger, rootDir *spool.RootDir, maxAge time.Duration) {
	wait := gcFirstDelay
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		rootDir.GarbageCollect(time.Now().Add(-maxAge), logger)
		wait = gcInterval
	}
}
