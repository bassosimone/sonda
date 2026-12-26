// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/etld/metricsrpc"
	"github.com/bassosimone/sonda/internal/scand/promhandler"
	"github.com/bassosimone/vflag"
	"github.com/prometheus/common/expfmt"
)

const debugMetricsShortDescr = "Print the Prometheus metrics gathered by sonda-scand."

func debugMetricsMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		metricsSocket = filepath.Join(config.DefaultScandRuntimeDir(env), promhandler.SocketName)
		timeout       = 10 * time.Second
	)
	fset := vflag.NewFlagSet("sondactl debug metrics", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(debugMetricsShortDescr,
		"We communicate with `sonda-scand` using a Unix domain socket.",
		"Output",
		"    The metrics in the Prometheus text format.",
		"Exit Code",
		"    0 (success)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error)")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&metricsSocket, 0, "metrics-socket",
		"Unix domain socket `PATH` of the `sonda-scand` metrics service.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.DurationVar(&timeout, 0, "timeout",
		"Timeout the request after `DURATION`.",
		"Default value: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// 3. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 4. Create the connection with `sonda-scand`.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	uconn, err := unixrpc.DialUnix(ctx, env, metricsSocket)
	if err != nil {
		logger.Error("unixrpc.DialUnix", slog.Any("err", err))
		env.Exit(3)
	}
	conn := metricsrpc.NewClientConn(uconn)
	defer conn.Close()

	// 5. Gather the metrics.
	families, err := conn.Gather(ctx)
	if err != nil {
		logger.Error("metricsrpc.Gather", slog.Any("err", err))
		env.Exit(4)
	}

	// 6. Print the metrics in the Prometheus text format.
	for _, family := range families {
		if _, err := expfmt.MetricFamilyToText(env.Stdout, family); err != nil {
			logger.Error("expfmt.MetricFamilyToText", slog.Any("err", err))
			env.Exit(4)
		}
	}
	return nil
}
