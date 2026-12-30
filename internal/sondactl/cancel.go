// SPDX-License-Identifier: GPL-3.0-or-later

package sondactl

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"path/filepath"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
	"github.com/bassosimone/vflag"
)

const cancelShortDescr = "Cancel a pending or running job."

func cancelMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(config.DefaultScandRuntimeDir(env), controlrpc.SocketName)
	)
	fset := vflag.NewFlagSet("sondactl cancel", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr
	fset.SetMinMaxPositionalArgs(1, 1)

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.PositionalArgumentsUsage = "JOBID"
	upr.AddDescription(
		cancelShortDescr,
		"The `JOBID` is the job ID that `sondactl jobs` and `sondactl trigger` print.",
		"The results of a cancelled job are not ingested. We do not wait for "+
			"the job to stop. It is an error if the job is not pending or running.",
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

	runtimex.PanicOnError0(fset.Parse(args))  // cannot fail: using vflag.ExitOnError
	jobID := jobcontrol.JobID(fset.Args()[0]) // cannot fail: exactly one positional argument

	// 3. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 4. Send the request to `sonda-scand`.
	clnt := controlrpc.NewClient(env, controlSocket)
	err := clnt.Cancel(ctx, jobID)

	// 5. Map the error to the exit code.
	var operr *net.OpError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &operr) && operr.Op == "dial":
		logger.Error("controlrpc.Cancel", slog.Any("err", err))
		env.Exit(3)
	default:
		logger.Error("controlrpc.Cancel", slog.Any("err", err))
		env.Exit(4)
	}
	return nil
}
