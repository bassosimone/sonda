// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/cmd/internal/plugincommand"
	"github.com/bassosimone/sonda/internal/config"
	"github.com/bassosimone/sonda/internal/etld/ingestrpc"
	"github.com/bassosimone/sonda/internal/etld/ingestserver"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/bassosimone/sonda/internal/etld/ptnoparchive"
	"github.com/bassosimone/sonda/internal/etld/ptnopprom"
	"github.com/bassosimone/sonda/internal/testable"
	"github.com/bassosimone/sonda/internal/unixrpc"
	"github.com/bassosimone/vflag"
	"github.com/prometheus/client_golang/prometheus"
)

func main() {
	plugincommand.Main(0, mainMain)
}

func mainMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Set the command defaults.
	presets := config.Defaults()
	configErr := config.ReadDefaultsInto(env, presets)
	var (
		archiveDir = config.ArchiveDir
		maxConns   = int64(unixrpc.DefaultMaxConns)
		maxDays    = presets.Archive.Ptnop.MaxDays
		maxSpanAge = 24 * time.Hour
		runtimeDir = config.EtldRuntimeDir
		spoolDir   = config.SpoolDir
	)

	// Parse command line flags.
	fset := vflag.NewFlagSet("sonda-etld", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		"Sonda ETL daemon. Serve ptnop ingest and metrics requests on Unix sockets in the `--runtime-dir`",
		"(i.e., `$runtimeDir/ptnop-ingest.sock` and `$runtimeDir/ptnop-metrics.sock`).",
		"Read the ptnop data from `$spoolDir/ptnop`.",
		"Archive the ptnop data to `$archiveDir/ptnop`.",
	)

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&archiveDir, 0, "archive-dir",
		"Top-level archive `DIR` containing the data type directories.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.Int64Var(&maxConns, 0, "max-conns",
		"Refuse serving more than `N` concurrent conns per socket.",
		"Default: @DEFAULT_VALUE@.")

	fset.IntVar(&maxDays, 0, "max-days",
		"Remove the daily archive files older than `DAYS`. Zero means never.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.DurationVar(&maxSpanAge, 0, "max-span-age",
		"Ignore spans older than `DURATION`.")

	fset.StringVar(&runtimeDir, 0, "runtime-dir",
		"Runtime `DIR` containing the unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&spoolDir, 0, "spool-dir",
		"Top-level spool `DIR` containing the data type directories.",
		"Default: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// Emit operational logs to the stderr (i.e., the journal).
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// Defer reporting config errors after flag parsing to honor `-h/--help`.
	if configErr != nil {
		logger.Error("config.ReadDefaultsInto", slog.Any("err", configErr))
		env.Exit(1)
	}

	// Make sure the flags make sense.
	if maxConns <= 0 {
		logger.Error("invalid --max-conns", slog.Int64("maxConns", maxConns))
		env.Exit(1)
	}
	if maxDays < 0 {
		logger.Error("invalid --max-days", slog.Int("maxDays", maxDays))
		env.Exit(2)
	}

	// Make sure the archive directory exists.
	ptnopArchiveDir := filepath.Join(archiveDir, "ptnop")
	if err := env.MkdirAll(ptnopArchiveDir, 0750); err != nil {
		logger.Error("env.MkdirAll", slog.Any("err", err))
		env.Exit(1)
	}

	// Create the archive pipeline.
	archive, err := ptnoparchive.NewPipeline(env, logger.With(slog.String("pipeline", "etl-ptnop-archive")),
		spoolDir, ptnopArchiveDir, maxSpanAge, maxDays)
	if err != nil {
		logger.Error("ptnoparchive.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}

	// Create the prometheus pipeline.
	reg := prometheus.NewRegistry()
	prom, err := ptnopprom.NewPipeline(env, logger.With(slog.String("pipeline", "etl-ptnop-prom")),
		reg, spoolDir)
	if err != nil {
		logger.Error("ptnopprom.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}

	// Compute the socket paths.
	ingestSocket, err := config.EtldIngestSocketPath(runtimeDir, "ptnop")
	if err != nil {
		logger.Error("config.EtldIngestSocketPath", slog.Any("err", err))
		env.Exit(1)
	}
	metricsSocket, err := config.EtldMetricsSocketPath(runtimeDir, "ptnop")
	if err != nil {
		logger.Error("config.EtldMetricsSocketPath", slog.Any("err", err))
		env.Exit(1)
	}

	// Create the ingest listening socket.
	ingestServer, err := unixrpc.ListenUnix(ctx, env, ingestSocket)
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	ingestServer.Logger = logger.With(slog.String("service", "ingest"))
	ingestServer.MaxConns = int(maxConns)

	// Create the metrics listening socket.
	metricsServer, err := unixrpc.ListenUnix(ctx, env, metricsSocket)
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	metricsServer.Logger = logger.With(slog.String("service", "metrics"))
	metricsServer.MaxConns = int(maxConns)

	// Register the pipelines using the names that the workflows list.
	ingestHandler := ingestserver.NewHandler()
	ingestHandler.AddPipeline("etl-ptnop-archive", archive)
	ingestHandler.AddPipeline("etl-ptnop-prom", prom)

	// Run the servers and the maintenance in the background. When a server
	// fails, cancel the context, so that all the goroutines stop.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := &atomic.Bool{}
	wg := &sync.WaitGroup{}

	wg.Go(func() {
		if err := ingestServer.Serve(ctx, ingestrpc.NewUnixRPCHandler(ingestHandler)); err != nil {
			// note: log message already printed
			failed.Store(true)
			cancel()
		}
	})

	wg.Go(func() {
		if err := metricsServer.Serve(ctx, metricsrpc.NewUnixRPCHandler(reg)); err != nil {
			// note: log message already printed
			failed.Store(true)
			cancel()
		}
	})

	wg.Go(func() {
		maintain(ctx, archive)
	})

	// Wait for the goroutines to stop.
	wg.Wait()
	if failed.Load() {
		env.Exit(1)
	}
	return nil
}

// maintenanceInterval is the interval between two maintenance runs.
const maintenanceInterval = time.Hour

// maintain runs [*ptnoparchive.Pipeline.Maintain] at startup and then every
// [maintenanceInterval], until the context is done.
func maintain(ctx context.Context, archive *ptnoparchive.Pipeline) {
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	for {
		_ = archive.Maintain() // note: log messages already printed
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
