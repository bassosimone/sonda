// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/vflag"
)

const serveShortDescr = "Run all the sonda daemons in a single process."

func serveMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Parse command line flags.
	fset := vflag.NewFlagSet("sonda serve", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(serveShortDescr)

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// Emit structured logs to stderr.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// TODO(bassosimone): implement.
	logger.Error("not implemented yet")
	env.Exit(1)
	return nil
}
