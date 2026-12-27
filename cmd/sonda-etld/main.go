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
	"github.com/bassosimone/sonda/internal/common/command"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/etld/archive"
	"github.com/bassosimone/sonda/internal/etld/ingestrpc"
	"github.com/bassosimone/sonda/internal/etld/ingestserver"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/bassosimone/sonda/internal/etld/ndtarchive"
	"github.com/bassosimone/sonda/internal/etld/ndtprom"
	"github.com/bassosimone/sonda/internal/etld/ptnoparchive"
	"github.com/bassosimone/sonda/internal/etld/ptnopprom"
	"github.com/bassosimone/sonda/internal/etld/sliceprom"
	"github.com/bassosimone/vflag"
	"github.com/prometheus/client_golang/prometheus"
)

func main() {
	command.Main(mainMain)
}

func mainMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Set the command defaults.
	presets := config.Defaults()
	configErr := config.ReadDefaultsInto(env, presets)
	var (
		archiveDir   = config.ArchiveDir
		maxConns     = int64(unixrpc.DefaultMaxConns)
		maxSpanAge   = 24 * time.Hour
		ndtMaxDays   = presets.Archive.NDT.MaxDays
		ptnopMaxDays = presets.Archive.Ptnop.MaxDays
		runtimeDir   = config.EtldRuntimeDir
		sliceDir     = ""
		spoolDir     = config.SpoolDir
	)

	// Parse command line flags.
	fset := vflag.NewFlagSet("sonda-etld", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		"Sonda ETL daemon. Serve ingest and metrics requests on Unix sockets in the `--runtime-dir`",
		"(i.e., `$runtimeDir/ingest.sock` and `$runtimeDir/metrics.sock`).",
		"Read the data of each data type (`ndt`, `ptnop`) from `$spoolDir/$dataType`.",
		"Archive the data of each data type to `$archiveDir/$dataType`.",
		"When `--slice-dir` is not empty, also export the resource usage of the sonda slice.",
	)

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&archiveDir, 0, "archive-dir",
		"Top-level archive `DIR` containing the data type directories.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.Int64Var(&maxConns, 0, "max-conns",
		"Refuse serving more than `N` concurrent conns per socket.",
		"Default: @DEFAULT_VALUE@.")

	fset.DurationVar(&maxSpanAge, 0, "max-span-age",
		"Ignore spans older than `DURATION`.")

	fset.IntVar(&ndtMaxDays, 0, "ndt-max-days",
		"Remove the ndt daily archive files older than `DAYS`. Zero means never.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.IntVar(&ptnopMaxDays, 0, "ptnop-max-days",
		"Remove the ptnop daily archive files older than `DAYS`. Zero means never.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&runtimeDir, 0, "runtime-dir",
		"Runtime `DIR` containing the unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&sliceDir, 0, "slice-dir",
		"Read the slice resource usage from the cgroup v2 `DIR`.",
		"An empty value disables reading the slice resource usage.",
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
	if ndtMaxDays < 0 {
		logger.Error("invalid --ndt-max-days", slog.Int("ndtMaxDays", ndtMaxDays))
		env.Exit(2)
	}
	if ptnopMaxDays < 0 {
		logger.Error("invalid --ptnop-max-days", slog.Int("ptnopMaxDays", ptnopMaxDays))
		env.Exit(2)
	}

	// Make sure the archive directories exist.
	ndtArchiveDir := filepath.Join(archiveDir, "ndt")
	if err := env.MkdirAll(ndtArchiveDir, 0750); err != nil {
		logger.Error("env.MkdirAll", slog.Any("err", err))
		env.Exit(1)
	}
	ptnopArchiveDir := filepath.Join(archiveDir, "ptnop")
	if err := env.MkdirAll(ptnopArchiveDir, 0750); err != nil {
		logger.Error("env.MkdirAll", slog.Any("err", err))
		env.Exit(1)
	}

	// Create the archive pipelines.
	ndtArchive, err := archive.NewPipeline(env,
		logger.With(slog.String("dataType", "ndt"), slog.String("pipeline", "archive")),
		spoolDir, ndtArchiveDir, ndtarchive.NewExtractor(), maxSpanAge, ndtMaxDays)
	if err != nil {
		logger.Error("archive.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}
	ptnopArchive, err := archive.NewPipeline(env,
		logger.With(slog.String("dataType", "ptnop"), slog.String("pipeline", "archive")),
		spoolDir, ptnopArchiveDir, ptnoparchive.NewExtractor(), maxSpanAge, ptnopMaxDays)
	if err != nil {
		logger.Error("archive.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}

	// Create the prometheus pipelines.
	reg := prometheus.NewRegistry()
	ndtProm, err := ndtprom.NewPipeline(env,
		logger.With(slog.String("dataType", "ndt"), slog.String("pipeline", "prom")),
		reg, spoolDir)
	if err != nil {
		logger.Error("ndtprom.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}
	ptnopProm, err := ptnopprom.NewPipeline(env,
		logger.With(slog.String("dataType", "ptnop"), slog.String("pipeline", "prom")),
		reg, spoolDir)
	if err != nil {
		logger.Error("ptnopprom.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}

	// Export the slice resource usage if needed.
	if sliceDir != "" {
		reg.MustRegister(sliceprom.NewCollector(env,
			logger.With(slog.String("collector", "slice")), sliceDir))
	}

	// Create the ingest listening socket.
	ingestServer, err := unixrpc.ListenUnix(ctx, env, filepath.Join(runtimeDir, ingestrpc.SocketName))
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	ingestServer.Logger = logger.With(slog.String("service", "ingest"))
	ingestServer.MaxConns = int(maxConns)

	// Create the metrics listening socket.
	metricsServer, err := unixrpc.ListenUnix(ctx, env, filepath.Join(runtimeDir, metricsrpc.SocketName))
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	metricsServer.Logger = logger.With(slog.String("service", "metrics"))
	metricsServer.MaxConns = int(maxConns)

	// Register the pipelines for each data type using the names that the workflows list.
	ingestHandler := ingestserver.NewHandler()
	ingestHandler.AddPipeline("ndt", "archive", ndtArchive)
	ingestHandler.AddPipeline("ndt", "prom", ndtProm)
	ingestHandler.AddPipeline("ptnop", "archive", ptnopArchive)
	ingestHandler.AddPipeline("ptnop", "prom", ptnopProm)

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
		maintain(ctx, ndtArchive, ptnopArchive)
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

// maintain runs [*archive.Pipeline.Maintain] for each of the archives at
// startup and then every [maintenanceInterval], until the context is done.
func maintain(ctx context.Context, archives ...*archive.Pipeline) {
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	for {
		for _, a := range archives {
			_ = a.Maintain() // note: log messages already printed
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
