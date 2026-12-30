// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/sonda/internal/scand/journal"
	"github.com/bassosimone/sonda/internal/sondactl/journalfmt"
	"github.com/bassosimone/vflag"
	"golang.org/x/term"
)

const journalShortDescr = "Print the events of a workflow run, or the logs of sonda-scand."

func journalMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(config.DefaultScandRuntimeDir(env), controlrpc.SocketName)
		follow        = false
		output        = "json"
		workflow      = journal.ScandName
	)
	fset := vflag.NewFlagSet("sondactl journal", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(journalShortDescr,
		"With `--workflow`, we print the events of the newest run of the workflow. "+
			"Without it, we print the logs of the process serving the control socket "+
			"(i.e., `sonda-scand`, or all the daemons with `sonda serve`).",
		"The `sonda-scand` journal is in memory: it keeps the last 16 runs, and the last "+
			"256 KiB of each run and of the logs. Thus, the output may miss lines, in "+
			"which case we print a warning on the stderr.",
		"We communicate with `sonda-scand` using a Unix domain socket.",
		"Output",
		"    With `-o json` (the default), NDJSON. Each line is an event or a log record.",
		"    With `-o short`, one line per event that we can format.",
		"Exit Code",
		"    0 (success, or interrupted while following)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error, including a workflow that did not run yet)")

	upr.AddExamples(
		"Printing the events of the newest ndt.yml run",
		"    sondactl journal -w ndt.yml",
		"Following the ndt.yml runs",
		"    sondactl journal -f -w ndt.yml",
		"Following the ndt.yml runs, in a human readable form",
		"    sondactl journal -f -o short -w ndt.yml",
		"Following the logs of sonda-scand",
		"    sondactl journal -f")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&controlSocket, 0, "control-socket",
		"Unix domain socket `PATH` of the `sonda-scand` control service.",
		"Default: `@DEFAULT_VALUE@`.")

	fset.BoolVar(&follow, 'f', "follow",
		"Keep printing new lines. At the end of the run, wait for the next run.",
		"Without `--workflow`, keep printing the new log records.")

	fset.StringVar(&output, 'o', "output",
		"Print the journal in the given `FORMAT`: `json` (the default) or `short`.",
		"The `short` format requires `--workflow`.")

	fset.StringVar(&workflow, 'w', "workflow",
		"Print the events of the `WORKFLOW` (e.g., `ndt.yml`).")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError
	switch {
	case output == "short" && workflow == journal.ScandName:
		fset.PrintUsageError(env.Stderr, errors.New("`-o short` requires `--workflow`"))
		env.Exit(2)
	case output != "json" && output != "short":
		fset.PrintUsageError(env.Stderr, fmt.Errorf("invalid output format: %q", output))
		env.Exit(2)
	}

	// 3. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 4. With `-o short`, format the events. We follow https://no-color.org:
	// a nonempty NO_COLOR disables color.
	tty := isTerminal(env.Stdout)
	fw := journalfmt.NewWriter(env.Stdout, &journalfmt.WriterOptions{
		Color:   tty && env.Getenv("NO_COLOR") == "",
		Replace: tty,
	})
	var w io.Writer = env.Stdout
	if output == "short" {
		w = fw
	}

	// 5. Print the journal. The client applies a timeout to each request.
	clnt := controlrpc.NewClient(env, controlSocket)
	err := clnt.Journal(ctx, w, &controlrpc.JournalOptions{
		Follow:   follow,
		Logger:   logger,
		Workflow: workflow,
	})
	if ferr := fw.Flush(); err == nil {
		err = ferr
	}

	// 6. Map the error to the exit code. When ctx is done (e.g., Ctrl-C),
	// the user asked to stop, so this is a success.
	var operr *net.OpError
	switch {
	case err == nil || ctx.Err() != nil:
		return nil
	case errors.As(err, &operr) && operr.Op == "dial":
		logger.Error("controlrpc.Journal", slog.Any("err", err))
		env.Exit(3)
	default:
		logger.Error("controlrpc.Journal", slog.Any("err", err))
		env.Exit(4)
	}
	return nil
}

// isTerminal returns whether w is a terminal.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}
