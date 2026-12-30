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
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
	"github.com/bassosimone/vflag"
)

const disableShortDescr = "Disable a workflow."

func (c *Commands) disableMain(ctx context.Context, args []string) error {
	return c.workflowMain(ctx, args, "disable", (*controlrpc.Client).Disable,
		disableShortDescr,
		"A disabled workflow does not run on schedule. It runs only when triggered.",
		"It stays disabled when `sonda-scand` restarts.")
}

const enableShortDescr = "Enable a workflow."

func (c *Commands) enableMain(ctx context.Context, args []string) error {
	return c.workflowMain(ctx, args, "enable", (*controlrpc.Client).Enable,
		enableShortDescr,
		"An enabled workflow runs on schedule. Workflows are disabled by default.")
}

const triggerShortDescr = "Run a workflow as soon as possible."

func (c *Commands) triggerMain(ctx context.Context, args []string) error {
	return c.workflowMain(ctx, args, "trigger", triggerCall,
		triggerShortDescr,
		"The workflow runs even when it is disabled. If a run is in progress, "+
			"the workflow runs after it. If the workflow is already pending or "+
			"running, we do nothing. When it is running, we "+
			"print a note on the standard error.",
		"We print the job ID on the standard output (see `"+c.cfg.Prog+" jobs`).",
		"We do not wait for the run to start or to finish. To print its events, "+
			"use `"+c.cfg.Prog+" journal -f -j JOBID`.")
}

func triggerCall(clnt *controlrpc.Client, ctx context.Context, workflow string) error {
	info, err := clnt.Trigger(ctx, workflow)
	if err != nil {
		return err
	}
	env := testable.ContextEnviron(ctx)
	fmt.Fprintf(env.Stdout, "%s\n", info.JobID)
	if info.State == jobcontrol.StateRunning {
		fmt.Fprintf(env.Stderr, "%s is already running: no new run\n", workflow)
	}
	return nil
}

// workflowMain implements the commands that send a single workflow name
// to the control socket of `sonda-scand`.
func (c *Commands) workflowMain(
	ctx context.Context,
	args []string,
	name string,
	call func(*controlrpc.Client, context.Context, string) error,
	description ...string,
) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(c.cfg.RunDir, "scand", controlrpc.SocketName)
	)
	fset := vflag.NewFlagSet(c.cfg.Prog+" "+name, vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr
	fset.SetMinMaxPositionalArgs(1, 1)

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.PositionalArgumentsUsage = "WORKFLOW"
	upr.AddDescription(description...)
	upr.AddDescription(
		"The `WORKFLOW` is the workflow file name (e.g., `ndt.yml`), "+
			"see `"+c.cfg.Prog+" workflows`.",
		"We communicate with `sonda-scand` using a Unix domain socket.",
		"Exit Code",
		"    0 (success)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error)")

	upr.AddExamples(
		"Using the ndt.yml workflow",
		"    "+c.cfg.Prog+" "+name+" ndt.yml")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&controlSocket, 0, "control-socket",
		"Unix domain socket `PATH` of the `sonda-scand` control service.",
		"Default: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError
	workflow := fset.Args()[0]               // cannot fail: exactly one positional argument

	// 3. Create the structured logger.
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))

	// 4. Send the request to `sonda-scand`. The client applies
	// a timeout to each request.
	clnt := controlrpc.NewClient(env, controlSocket)
	err := call(clnt, ctx, workflow)

	// 5. Map the error to the exit code.
	var operr *net.OpError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &operr) && operr.Op == "dial":
		logger.Error("controlrpc."+name, slog.Any("err", err))
		env.Exit(3)
	default:
		logger.Error("controlrpc."+name, slog.Any("err", err))
		env.Exit(4)
	}
	return nil
}
