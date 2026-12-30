// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/localhttp"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/etld"
	"github.com/bassosimone/sonda/internal/etld/archive"
	"github.com/bassosimone/sonda/internal/etld/diskprom"
	"github.com/bassosimone/sonda/internal/etld/ingestrpc"
	"github.com/bassosimone/sonda/internal/etld/ingestserver"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/bassosimone/sonda/internal/etld/ndtarchive"
	"github.com/bassosimone/sonda/internal/etld/ndtprom"
	"github.com/bassosimone/sonda/internal/etld/ptnoparchive"
	"github.com/bassosimone/sonda/internal/etld/ptnopprom"
	"github.com/bassosimone/sonda/internal/measured"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/measured/ndtserver"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/measured/ptnopserver"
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
	"github.com/prometheus/client_golang/prometheus"
)

const serveShortDescr = "Run all the sonda daemons in a single process."

// genericFiles contains the default config and workflows.
//
//go:embed dist/generic/etc/sonda dist/generic/usr/share/sonda/workflows
var genericFiles embed.FS

// genericRoot is the directory inside [genericFiles] that maps to the
// sonda root directory.
const genericRoot = "dist/generic"

// The paths below are relative to the sonda root directory and mirror the
// paths of the Linux package (see `dist/systemd/usr/lib/tmpfiles.d/sonda.conf`).
var (
	archiveDir     = filepath.Join("var", "lib", "sonda", "archive")
	configPath     = filepath.Join("etc", "sonda", "config.toml")
	etldRunDir     = filepath.Join("run", "sonda", "etld")
	measuredRunDir = filepath.Join("run", "sonda", "measured")
	runDir         = filepath.Join("run", "sonda")
	scandRunDir    = filepath.Join("run", "sonda", "scand")
	spoolDir       = filepath.Join("var", "spool", "sonda")
	stateDir       = filepath.Join("var", "lib", "sonda", "scan")
	userWorkflows  = filepath.Join("etc", "sonda", "workflows")
	workflowsDir   = filepath.Join("usr", "share", "sonda", "workflows")
)

// findRootDir returns `$SONDA_ROOT_PATH` or, when it is empty, `.sonda`
// inside the user home directory.
func findRootDir(env *testable.Environ) (string, error) {
	if rootDir := env.Getenv("SONDA_ROOT_PATH"); rootDir != "" {
		return rootDir, nil
	}
	homeDir, err := env.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(homeDir, ".sonda"), nil
}

func serveMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var force bool
	fset := vflag.NewFlagSet("sonda serve", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(serveShortDescr,
		"The sonda root directory is `$SONDA_ROOT_PATH` or, when it is empty, "+
			"`.sonda` inside the user home directory. "+
			"Its layout mirrors the Linux package: `etc/sonda` contains the config "+
			"and the user workflows, `usr/share/sonda/workflows` the default workflows, "+
			"`run/sonda` the sockets, `var/lib/sonda` the archive and the scheduler "+
			"state, and `var/spool/sonda` the spool.",
		"At every start, replace the default workflows in `usr/share/sonda/workflows` "+
			"and create `etc/sonda/config.toml` when it does not exist. "+
			"To add workflows, or to replace a default one, write files "+
			"in `etc/sonda/workflows`. The workflows are disabled by default: "+
			"use `sonda enable` to run them on schedule.",
		"Any fatal error stops all the daemons.")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.BoolVar(&force, 'f', "force",
		"Remove the sockets that a previous run left behind.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// 3. Emit structured logs to stderr, and to the journal as JSON. In
	// this single process, the journal also records the etld and measured logs.
	jx := journal.New()
	logger := slog.New(slog.NewMultiHandler(
		slog.NewTextHandler(env.Stderr, nil),
		slog.NewJSONHandler(jx.ScandWriter(), nil),
	))

	// 4. Find the sonda root directory, create it, and change into it, so that
	// the socket paths are relative and short (see unix(7) for the `sun_path` limit).
	rootDir, err := findRootDir(env)
	if err != nil {
		logger.Error("findRootDir", slog.Any("err", err))
		env.Exit(1)
	}
	if err := env.MkdirAll(rootDir, 0700); err != nil {
		logger.Error("env.MkdirAll", slog.Any("err", err))
		env.Exit(1)
	}
	if err := env.Chdir(rootDir); err != nil {
		logger.Error("env.Chdir", slog.Any("err", err))
		env.Exit(1)
	}
	logger.Info("using root directory", slog.String("path", rootDir))

	// 5. Read the config file and make sure the settings make sense.
	presets := config.Defaults()
	if err := config.ReadInto(env, configPath, presets); err != nil {
		logger.Error("config.ReadInto", slog.Any("err", err))
		env.Exit(1)
	}
	if presets.Archive.NDT.MaxDays < 0 {
		logger.Error("invalid archive.ndt.max-days", slog.Int("maxDays", presets.Archive.NDT.MaxDays))
		env.Exit(2)
	}
	if presets.Archive.Ptnop.MaxDays < 0 {
		logger.Error("invalid archive.ptnop.max-days", slog.Int("maxDays", presets.Archive.Ptnop.MaxDays))
		env.Exit(2)
	}

	// 6. Write the default config and workflows.
	if err := writeDefaults(env); err != nil {
		logger.Error("writeDefaults", slog.Any("err", err))
		env.Exit(1)
	}

	// 7. Remove the stale sockets, if requested, and create the directories.
	if force {
		if err := env.RemoveAll(runDir); err != nil {
			logger.Error("env.RemoveAll", slog.Any("err", err))
			env.Exit(1)
		}
	}
	dirs := []struct {
		path string
		perm fs.FileMode
	}{
		{runDir, 0700},
		{etldRunDir, 0700},
		{measuredRunDir, 0700},
		{scandRunDir, 0700},
		{filepath.Join(archiveDir, "ndt"), 0750},
		{filepath.Join(archiveDir, "ptnop"), 0750},
		{stateDir, 0750},
		{filepath.Join(stateDir, "state"), 0750},
		{userWorkflows, 0750},
		{filepath.Join(spoolDir, "ndt"), 0750},
		{filepath.Join(spoolDir, "ptnop"), 0750},
	}
	for _, d := range dirs {
		if err := env.MkdirAll(d.path, d.perm); err != nil {
			logger.Error("env.MkdirAll", slog.Any("err", err))
			env.Exit(1)
		}
	}

	// 8. Refuse to start when sockets exist, because another `sonda serve`
	// may be running. Go removes the sockets when the listener closes, so
	// they only remain after a crash.
	for _, dir := range []string{etldRunDir, measuredRunDir, scandRunDir} {
		entries, err := env.ReadDir(dir)
		if err != nil {
			logger.Error("env.ReadDir", slog.Any("err", err))
			env.Exit(1)
		}
		if len(entries) > 0 {
			logger.Error("sockets exist: make sure sonda is not running, then use `--force`",
				slog.String("dir", filepath.Join(rootDir, dir)))
			env.Exit(1)
		}
	}

	// 9. Create the etld archive and prometheus pipelines.
	maxSpanAge := 24 * time.Hour
	ndtArchive, err := archive.NewPipeline(env,
		logger.With(slog.String("dataType", "ndt"), slog.String("pipeline", "archive")),
		spoolDir, filepath.Join(archiveDir, "ndt"), ndtarchive.NewExtractor(),
		maxSpanAge, presets.Archive.NDT.MaxDays)
	if err != nil {
		logger.Error("archive.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}
	ptnopArchive, err := archive.NewPipeline(env,
		logger.With(slog.String("dataType", "ptnop"), slog.String("pipeline", "archive")),
		spoolDir, filepath.Join(archiveDir, "ptnop"), ptnoparchive.NewExtractor(),
		maxSpanAge, presets.Archive.Ptnop.MaxDays)
	if err != nil {
		logger.Error("archive.NewPipeline", slog.Any("err", err))
		env.Exit(1)
	}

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

	diskUsage := diskprom.NewUpdater(env,
		logger.With(slog.String("updater", "disk")), reg, spoolDir, archiveDir)

	// 10. Register the pipelines using the names that the workflows list.
	ingestHandler := ingestserver.NewHandler(reg)
	ingestHandler.AddPipeline("ndt", "archive", ndtArchive)
	ingestHandler.AddPipeline("ndt", "prom", ndtProm)
	ingestHandler.AddPipeline("ptnop", "archive", ptnopArchive)
	ingestHandler.AddPipeline("ptnop", "prom", ptnopProm)

	// 11. Open the spool for garbage collection.
	spoolRootDir, err := spool.NewRootDir(env, spoolDir)
	if err != nil {
		logger.Error("spool.NewRootDir", slog.Any("err", err))
		env.Exit(1)
	}

	// 12. Create all the sockets before starting any service, so that the scan
	// loop never dials a socket that does not exist yet.
	ingestServer := listenUnix(ctx, env, logger, filepath.Join(etldRunDir, ingestrpc.SocketName), "ingest")
	metricsServer := listenUnix(ctx, env, logger, filepath.Join(etldRunDir, metricsrpc.SocketName), "metrics")
	ndtServer := listenUnix(ctx, env, logger, filepath.Join(measuredRunDir, ndtrpc.SocketName), "ndt")
	ndtServer.MaxConns = measured.NdtMaxConns
	ptnopServer := listenUnix(ctx, env, logger, filepath.Join(measuredRunDir, ptnoprpc.SocketName), "ptnop")
	controlListener, err := env.ListenConfig.Listen(ctx, "unix", filepath.Join(scandRunDir, controlrpc.SocketName))
	if err != nil {
		logger.Error("env.ListenConfig.Listen", slog.Any("err", err))
		env.Exit(1)
	}
	defer controlListener.Close()

	// 13. Prepare for managing a pool of goroutines. When a server fails,
	// cancel the context, so that all the goroutines stop.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := &atomic.Bool{}
	wg := &sync.WaitGroup{}

	// 14. Serve the /metrics endpoint if needed.
	if httpAddress := presets.Metrics.HTTP.Address; httpAddress != "" {
		listener, err := env.ListenConfig.Listen(ctx, "tcp", httpAddress)
		if err != nil {
			logger.Error("env.ListenConfig.Listen", slog.Any("err", err))
			env.Exit(1)
		}
		defer listener.Close()
		logger.Info("listening", slog.String("addr", httpAddress))

		mux := http.NewServeMux()
		gatherer := promhandler.NewGatherer(ctx, env, logger,
			filepath.Join(etldRunDir, metricsrpc.SocketName))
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

	// 15. Run the unix servers.
	servers := []struct {
		server  *unixrpc.Server
		handler unixrpc.Handler
	}{
		{ingestServer, ingestrpc.NewUnixRPCHandler(ingestHandler)},
		{metricsServer, metricsrpc.NewUnixRPCHandler(reg)},
		{ndtServer, ndtrpc.NewUnixRPCHandler(ndtserver.NewHandler(env))},
		{ptnopServer, ptnoprpc.NewUnixRPCHandler(ptnopserver.NewHandler(env))},
	}
	for _, s := range servers {
		wg.Go(func() {
			if err := s.server.Serve(ctx, s.handler); err != nil {
				// note: log message already printed
				failed.Store(true)
				cancel()
			}
		})
	}

	// 16. Run the archive maintenance, disk usage, scan, and spool gc loops,
	// and the control server, which shares the scan config with the scan loop
	// and wakes it up after each change.
	wg.Go(func() {
		etld.MaintainLoop(ctx, ndtArchive, ptnopArchive)
	})

	wg.Go(func() {
		diskUsage.Loop(ctx)
	})

	cfg := scan.NewConfig()
	cfg.EtldRuntimeDir = etldRunDir
	cfg.MeasuredRuntimeDir = measuredRunDir
	cfg.Resolvers = presets.Scan.DNS.Resolvers
	cfg.SpoolDir = spoolDir
	store := workflows.NewStore(env, stateDir, workflowsDir, userWorkflows)
	jobs := jobcontrol.NewJobs()
	wakeup := scand.NewWakeup()
	wg.Go(func() {
		scand.ScanLoop(ctx, env, logger.With(slog.String("service", "scan")), cfg, jobs, wakeup, jx, store)
	})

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

	wg.Go(func() {
		scand.GCLoop(ctx, logger.With(slog.String("service", "gc")),
			spoolRootDir, time.Duration(presets.Spool.GC.MaxAge))
	})

	// 17. Wait for the goroutines to stop.
	wg.Wait()
	if failed.Load() {
		env.Exit(1)
	}
	return nil
}

// listenUnix returns a [*unixrpc.Server] listening at socketPath, or exits on failure.
func listenUnix(ctx context.Context, env *testable.Environ,
	logger *slog.Logger, socketPath, service string) *unixrpc.Server {
	server, err := unixrpc.ListenUnix(ctx, env, socketPath)
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	server.Logger = logger.With(slog.String("service", service))
	return server
}

// writeDefaults writes the files in [genericFiles] into the root directory.
//
// It removes [workflowsDir] and writes it again, so that it contains exactly
// the default workflows of this binary, but never overwrites the config
// file, which the user edits. It writes each file to a temporary file
// and renames it, so that a crash never leaves a partial file.
func writeDefaults(env *testable.Environ) error {
	if err := env.RemoveAll(workflowsDir); err != nil {
		return err
	}
	return fs.WalkDir(genericFiles, genericRoot, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(name, genericRoot), "/")
		if rel == "" {
			return nil // the root directory, which already exists
		}
		dest := filepath.FromSlash(rel)
		if d.IsDir() {
			return env.MkdirAll(dest, 0750)
		}
		if dest == configPath {
			_, err := env.ReadFile(dest)
			if err == nil {
				return nil
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		data, err := genericFiles.ReadFile(name)
		if err != nil {
			return err
		}
		if err := env.WriteFile(dest+".tmp", data, 0640); err != nil {
			return err
		}
		return env.Rename(dest+".tmp", dest)
	})
}
