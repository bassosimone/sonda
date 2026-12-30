// SPDX-License-Identifier: GPL-3.0-or-later

package sondactl

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/vflag"
)

const jobsShortDescr = "List the pending, running, and last terminated jobs."

func (c *Commands) jobsMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(c.cfg.RunDir, "scand", controlrpc.SocketName)
	)
	fset := vflag.NewFlagSet(c.cfg.Prog+" jobs", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		jobsShortDescr,
		"We print one line per job, containing the job ID, the state (`pending`, "+
			"`running`, or `terminated`), and the workflow. The terminated jobs "+
			"come last, starting from the last terminated. Without jobs, we "+
			"print nothing.",
		"We communicate with `sonda-scand` using a Unix domain socket.",
		"Exit Code",
		"    0 (success)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error)")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&controlSocket, 0, "control-socket",
		"Unix domain socket `PATH` of the `sonda-scand` control service.",
		"Default: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// 3. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 4. Get and print the jobs.
	clnt := controlrpc.NewClient(env, controlSocket)
	jobs, err := clnt.Jobs(ctx)
	for _, job := range jobs {
		fmt.Fprintf(env.Stdout, "%s %s %s\n", job.ID, job.State, job.Workflow)
	}

	// 5. Map the error to the exit code.
	var operr *net.OpError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &operr) && operr.Op == "dial":
		logger.Error("controlrpc.Jobs", slog.Any("err", err))
		env.Exit(3)
	default:
		logger.Error("controlrpc.Jobs", slog.Any("err", err))
		env.Exit(4)
	}
	return nil
}
