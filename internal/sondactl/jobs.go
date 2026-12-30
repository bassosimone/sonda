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
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/vflag"
)

const jobsShortDescr = "List the pending and running jobs."

func jobsMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(config.DefaultScandRuntimeDir(env), controlrpc.SocketName)
	)
	fset := vflag.NewFlagSet("sondactl jobs", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		jobsShortDescr,
		"We print one line per job, sorted by workflow, containing the job ID, "+
			"the state (`pending` or `running`), and the workflow. Without "+
			"jobs, we print nothing.",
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
