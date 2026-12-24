// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"log/slog"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/cmd/internal/plugincommand"
	"github.com/bassosimone/sonda/internal/scand/scan"
	"github.com/bassosimone/sonda/internal/testable"
	"github.com/bassosimone/vflag"
)

func main() {
	plugincommand.Main(0, scanMain)
}

// scanMain is the main function of the `sonda scan` subcommand.
func scanMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Set the command defaults.
	var (
		cfg  = scan.NewConfig()
		fail = false
	)

	// Parse command line flags.
	fset := vflag.NewFlagSet("sonda-scan", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stderr = env.Stderr
	fset.Stdout = env.UsageStdout

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		"Run the steps listed in the `--workflow-file` YAML file, in order. " +
			"Each step sends a measurement request to the `sonda-measured` server " +
			"listening at `--ptnop-socket`, and stores the results in the spool. " +
			"After each workflow, it asks the `sonda-etld` server listening in " +
			"`--etld-runtime-dir` to ingest the results into the workflow pipelines. " +
			"A failed step does not stop the scan unless `--fail` is set.")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&cfg.EtldRuntimeDir, 0, "etld-runtime-dir",
		"Runtime `DIR` containing the `sonda-etld` unix sockets.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.BoolVar(&fail, 0, "fail", "Exit with error if any failure occurs.")

	fset.StringVar(&cfg.PtnopSocket, 0, "ptnop-socket",
		"Unix domain socket `PATH` of the `sonda-measured` ptnop service.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&cfg.SchedulerStateFile, 0, "scheduler-state",
		"File `PATH` in which to write the scheduler state.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringVar(&cfg.SpoolDir, 0, "spool-dir",
		"Top-level spool `DIR` containing the data type directories.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.StringSliceVar(
		&cfg.WorkflowFiles, 0, "workflow-file",
		"Load the workflow steps from `FILE` (required).",
		"Can be repeated to run multiple workflows.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// Emit structured logs to stderr.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// Provide useful output when no flags were specified.
	if len(args) <= 0 {
		fset.PrintUsageString(fset.Stdout)
		env.Exit(0)
	}

	// Make sure there is something to do.
	if len(cfg.WorkflowFiles) <= 0 {
		logger.Error("no `--workflow-file` specified; nothing to do.")
		env.Exit(2)
	}

	// Run the due workflows once.
	result, err := scan.Run(ctx, env, logger, cfg)
	if err != nil {
		// note: log message already printed
		env.Exit(1)
	}

	// Deferred exit from running the spec if there were errors.
	if len(result.Errors) > 0 && fail {
		env.Exit(1)
	}
	return nil
}
