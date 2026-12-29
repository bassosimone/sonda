// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/sonda/internal/scand/journalfmt"
	"github.com/bassosimone/vflag"
	"golang.org/x/term"
)

const triggerShortDescr = "Run a workflow as soon as possible."

func triggerMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(config.DefaultScandRuntimeDir(env), controlrpc.SocketName)
		follow        = false
		jsonOutput    = false
	)
	fset := vflag.NewFlagSet("sondactl trigger", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr
	fset.SetMinMaxPositionalArgs(1, 1)

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.PositionalArgumentsUsage = "WORKFLOW"
	upr.AddDescription(triggerShortDescr,
		"The workflow runs even when it is disabled. If a run is in progress, "+
			"the workflow runs after it.",
		"Without `--follow`, we do not wait for the run to start or to finish.",
		"The `WORKFLOW` is the workflow file name (e.g., `ndt.yml`).",
		"We communicate with `sonda-scand` using a Unix domain socket.",
		"Output",
		"    With `--follow`, one line per event that we can format.",
		"    With `--follow --json`, NDJSON. Each line is an event.",
		"Exit Code",
		"    0 (success, or interrupted while following)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error)")

	upr.AddExamples(
		"Running the ndt.yml workflow",
		"    sondactl trigger ndt.yml",
		"Running the ndt.yml workflow and printing its events",
		"    sondactl trigger -f ndt.yml",
		"Running the ndt.yml workflow and printing its raw events",
		"    sondactl trigger -f --json ndt.yml",
		"Running the ndt.yml workflow and waiting for it to finish",
		"    sondactl trigger -f ndt.yml >/dev/null")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&controlSocket, 0, "control-socket",
		"Unix domain socket `PATH` of the `sonda-scand` control service.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.BoolVar(&follow, 'f', "follow",
		"Wait for the triggered run to start, and print its events until it ends.",
		"The run ends before `sonda-scand` ingests its results, and the exit code",
		"does not say whether the run succeeded.")

	fset.BoolVar(&jsonOutput, 0, "json",
		"With `--follow`, print the events as NDJSON, without formatting them.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError
	workflow := fset.Args()[0]               // cannot fail: exactly one positional argument

	// 3. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 4. Send the trigger request to `sonda-scand`. The client applies
	// a timeout to each request.
	clnt := controlrpc.NewClient(env, controlSocket)
	since, err := clnt.Trigger(ctx, workflow)
	apiName := "controlrpc.Trigger"

	// 5. Follow the triggered run. When ctx is done (e.g., Ctrl-C), the user
	// asked to stop, so this is a success.
	if err == nil && follow {
		// We follow https://no-color.org: a nonempty NO_COLOR disables color.
		tty := isTerminal(env.Stdout)
		fw := journalfmt.NewWriter(env.Stdout, &journalfmt.WriterOptions{
			Color:   tty && env.Getenv("NO_COLOR") == "",
			Replace: tty,
		})
		var w io.Writer = fw
		if jsonOutput {
			w = env.Stdout
		}
		err = clnt.Journal(ctx, w, &controlrpc.JournalOptions{
			Follow:   false,
			HasSince: true,
			Logger:   logger,
			Since:    since,
			Workflow: workflow,
		})
		if ferr := fw.Flush(); err == nil {
			err = ferr
		}
		apiName = "controlrpc.Journal"
		if ctx.Err() != nil {
			return nil
		}
	}

	// 6. Map the error to the exit code.
	var operr *net.OpError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &operr) && operr.Op == "dial":
		logger.Error(apiName, slog.Any("err", err))
		env.Exit(3)
	default:
		logger.Error(apiName, slog.Any("err", err))
		env.Exit(4)
	}
	return nil
}

// isTerminal returns whether w is a terminal.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}
