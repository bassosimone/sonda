// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/cmd/internal/plugincommand"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/measured/ptnopserver"
	"github.com/bassosimone/vflag"
)

func main() {
	plugincommand.Main(0, mainMain)
}

func mainMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Set the command defaults.
	var (
		maxConns   = int64(unixrpc.DefaultMaxConns)
		runtimeDir = config.MeasuredRuntimeDir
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

	fset.Int64Var(&maxConns, 0, "max-conns",
		"Refuse serving more than `N` concurrent conns.",
		"Default: @DEFAULT_VALUE@.")

	fset.StringVar(&runtimeDir, 0, "runtime-dir",
		"Runtime `DIR` containing the unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// Emit operational logs to the stderr (i.e., the journal).
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// Make sure the flags make sense.
	if maxConns <= 0 {
		logger.Error("invalid --max-conns", slog.Int64("maxConns", maxConns))
		env.Exit(1)
	}

	// Create the ptnop listening socket.
	server, err := unixrpc.ListenUnix(ctx, env, filepath.Join(runtimeDir, ptnoprpc.SocketName))
	if err != nil {
		logger.Error("unixrpc.ListenUnix", slog.Any("err", err))
		env.Exit(1)
	}
	server.Logger = logger.With(slog.String("service", "ptnop"))
	server.MaxConns = int(maxConns)

	// Serve until the context is done.
	handler := ptnoprpc.NewUnixRPCHandler(ptnopserver.NewHandler(env))
	if err := server.Serve(ctx, handler); err != nil {
		// note: log message already printed
		env.Exit(1)
	}
	return nil
}
