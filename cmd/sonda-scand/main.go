// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/command"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/localhttp"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/bassosimone/sonda/internal/scand"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/sonda/internal/scand/controlserver"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
	"github.com/bassosimone/sonda/internal/scand/journal"
	"github.com/bassosimone/sonda/internal/scand/promhandler"
	"github.com/bassosimone/sonda/internal/scand/scan"
	"github.com/bassosimone/sonda/internal/scand/spool"
	"github.com/bassosimone/sonda/internal/scand/workflows"
	"github.com/bassosimone/vflag"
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
		cfg           = scan.NewConfig()
		httpAddress   = presets.Metrics.HTTP.Address
		runtimeDir    = config.ScandRuntimeDir
		spoolGCMaxAge = time.Duration(presets.Spool.GC.MaxAge)
		stateDir      = config.ScanStateDir
		workflowDirs  = []string{}
	)

	cfg.Resolvers = presets.Scan.DNS.Resolvers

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
		"When `--metrics-http-address` is not empty, serve sonda Prometheus metrics "+
			"over HTTP at that address. Fetch the metrics from `sonda-etld` at each scrape.",
		"Every hour, remove from `--spool-dir` the spans older than "+
			"`--spool-gc-max-age`, including incomplete ones.",
		"Serve control requests (e.g., disabling a workflow) over HTTP on a Unix "+
			"socket in `--runtime-dir` (i.e., `$runtimeDir/control.sock`).",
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
		"Runtime `DIR` in which to create the control unix socket.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&cfg.SpoolDir, 0, "spool-dir",
		"Top-level spool `DIR` containing the data type directories.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&stateDir, 0, "state-dir",
		"State `DIR` in which to write the scheduler state.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.DurationVar(&spoolGCMaxAge, 0, "spool-gc-max-age",
		"Remove spans older than `DURATION` from the spool.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringSliceVar(&workflowDirs, 0, "workflow-dir",
		"Load the `*.yml` workflow files from `DIR` (required).",
		"Can be repeated. When a file name appears in more than one `DIR`, the last `DIR` wins.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using ExitOnError

	// The journal records the events of the workflow runs and our logs.
	jx := journal.New()

	// Emit structured logs to stderr, and to the journal as JSON.
	logger := slog.New(slog.NewMultiHandler(
		slog.NewTextHandler(env.Stderr, nil),
		slog.NewJSONHandler(jx.ScandWriter(), nil),
	))

	// Defer reporting config errors after flag parsing to honor `-h/--help`.
	if configErr != nil {
		logger.Error("config.ReadDefaultsInto", slog.Any("err", configErr))
		env.Exit(1)
	}

	// Make sure there is something to do.
	if len(workflowDirs) <= 0 {
		logger.Error("no `--workflow-dir` specified; nothing to do.")
		env.Exit(2)
	}

	// Open the spool for garbage collection.
	spoolRootDir, err := spool.NewRootDir(env, cfg.SpoolDir)
	if err != nil {
		logger.Error("spool.NewRootDir", slog.Any("err", err))
		env.Exit(1)
	}

	// Create the control listening socket.
	controlListener, err := env.ListenConfig.Listen(ctx, "unix",
		filepath.Join(runtimeDir, controlrpc.SocketName))
	if err != nil {
		logger.Error("env.ListenConfig.Listen", slog.Any("err", err))
		env.Exit(1)
	}
	defer controlListener.Close()

	// Prepare for managing a pool of goroutines. When a server fails,
	// cancel the context, so that all the goroutines stop.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := &atomic.Bool{}
	wg := &sync.WaitGroup{}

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
		gatherer := promhandler.NewGatherer(ctx, env, logger,
			filepath.Join(cfg.EtldRuntimeDir, metricsrpc.SocketName))
		mux.Handle("/metrics", promhandler.New(gatherer))
		srvr := localhttp.NewServer(listener)
		srvr.Logger = logger
		wg.Go(func() {
			if err := srvr.Serve(ctx, scand.ValidateHost(mux)); err != nil {
				// note: log message already printed
				failed.Store(true)
				cancel()
			}
		})
	}

	store := workflows.NewStore(env, stateDir, workflowDirs...)

	// The control server adds the triggered jobs, and wakes up the
	// scan loop after each change.
	jobs := jobcontrol.NewJobs()
	wakeup := scand.NewWakeup()

	// Serve the control requests in the background.
	wg.Go(func() {
		mux := http.NewServeMux()
		controlrpc.NewHTTPHandler(controlserver.NewHandler(jobs, store, wakeup)).Register(mux)
		controlrpc.NewJournalHTTPHandler(jobs, jx).Register(mux)
		srvr := localhttp.NewServer(controlListener)
		srvr.Logger = logger.With(slog.String("service", "control"))
		if err := srvr.Serve(ctx, mux); err != nil {
			// note: log message already printed
			failed.Store(true)
			cancel()
		}
	})

	// Run the scan service in the background.
	wg.Go(func() {
		scand.ScanLoop(ctx, env, logger.With(slog.String("service", "scan")), cfg, jobs, wakeup, jx, store)
	})

	// Run the gc service in the background.
	wg.Go(func() {
		scand.GCLoop(ctx, logger.With(slog.String("service", "gc")), spoolRootDir, spoolGCMaxAge)
	})

	// Wait for the background goroutines to stop.
	wg.Wait()
	if failed.Load() {
		env.Exit(1)
	}
	return nil
}
