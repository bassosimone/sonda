// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/command"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/measured/ndtserver"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/measured/ptnopserver"
	"github.com/bassosimone/vflag"
)

func main() {
	command.Main(mainMain)
}

func mainMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Set the command defaults.
	var (
		ptnopMaxConns = int64(unixrpc.DefaultMaxConns)
		runtimeDir    = config.MeasuredRuntimeDir
	)

	// Parse command line flags.
	fset := vflag.NewFlagSet("sonda-measured", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription("Sonda network measurement daemon. Serve network measurement requests " +
		"on Unix sockets: one socket per service in the `--runtime-dir`.")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.Int64Var(&ptnopMaxConns, 0, "ptnop-max-conns",
		"Refuse serving more than `N` concurrent ptnop conns.",
		"Default: @DEFAULT_VALUE@.")

	fset.StringVar(&runtimeDir, 0, "runtime-dir",
		"Runtime `DIR` containing the unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// Emit operational logs to the stderr (i.e., the journal).
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// Make sure the flags make sense.
	if ptnopMaxConns <= 0 {
		logger.Error("invalid --ptnop-max-conns", slog.Int64("ptnopMaxConns", ptnopMaxConns))
		env.Exit(1)
	}

	// Create the ndt listening socket.
	//
	// We serve a single conn because concurrent ndt tests would
	// compete for the bandwidth and disturb each other.
	ndtServer, err := unixrpc.ListenUnix(ctx, env, filepath.Join(runtimeDir, ndtrpc.SocketName))
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	ndtServer.Logger = logger.With(slog.String("service", "ndt"))
	ndtServer.MaxConns = 1

	// Create the ptnop listening socket.
	ptnopServer, err := unixrpc.ListenUnix(ctx, env, filepath.Join(runtimeDir, ptnoprpc.SocketName))
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	ptnopServer.Logger = logger.With(slog.String("service", "ptnop"))
	ptnopServer.MaxConns = int(ptnopMaxConns)

	// Run the servers in the background until the context is done. When
	// a server fails, cancel the context, so that all the servers stop.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := &atomic.Bool{}
	wg := &sync.WaitGroup{}

	wg.Go(func() {
		if err := ndtServer.Serve(ctx, ndtrpc.NewUnixRPCHandler(ndtserver.NewHandler(env))); err != nil {
			// note: log message already printed
			failed.Store(true)
			cancel()
		}
	})

	wg.Go(func() {
		if err := ptnopServer.Serve(ctx, ptnoprpc.NewUnixRPCHandler(ptnopserver.NewHandler(env))); err != nil {
			// note: log message already printed
			failed.Store(true)
			cancel()
		}
	})

	// Wait for the servers to stop.
	wg.Wait()
	if failed.Load() {
		env.Exit(1)
	}
	return nil
}
