// SPDX-License-Identifier: GPL-3.0-or-later

package main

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
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
	"github.com/bassosimone/vflag"
)

const cancelShortDescr = "Cancel the run of a workflow."

func cancelMain(ctx context.Context, args []string) error {
	return workflowMain(ctx, args, "cancel", (*controlrpc.Client).Cancel,
		cancelShortDescr,
		"Cancel the pending or running run of a workflow. The results of a "+
			"cancelled run are not ingested. If the workflow has no pending "+
			"or running run, we do nothing.",
		"We do not wait for the run to stop.")
}

const disableShortDescr = "Disable a workflow."

func disableMain(ctx context.Context, args []string) error {
	return workflowMain(ctx, args, "disable", (*controlrpc.Client).Disable,
		disableShortDescr,
		"A disabled workflow does not run on schedule. It runs only when triggered.",
		"It stays disabled when `sonda-scand` restarts.")
}

const enableShortDescr = "Enable a workflow."

func enableMain(ctx context.Context, args []string) error {
	return workflowMain(ctx, args, "enable", (*controlrpc.Client).Enable,
		enableShortDescr,
		"An enabled workflow runs on schedule. Workflows are enabled by default.")
}

const triggerShortDescr = "Run a workflow as soon as possible."

func triggerMain(ctx context.Context, args []string) error {
	return workflowMain(ctx, args, "trigger", triggerCall,
		triggerShortDescr,
		"The workflow runs even when it is disabled. If a run is in progress, "+
			"the workflow runs after it. If the workflow is already pending or "+
			"running, and not cancelled, we do nothing. When it is running, we "+
			"print a note on the standard error.",
		"We print the job ID on the standard output (see `sondactl jobs`).",
		"We do not wait for the run to start or to finish. To print its events, "+
			"use `sondactl journal -f -w WORKFLOW`, which prints the newest run "+
			"first, and then the next runs.")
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
func workflowMain(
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
		controlSocket = filepath.Join(config.DefaultScandRuntimeDir(env), controlrpc.SocketName)
	)
	fset := vflag.NewFlagSet("sondactl "+name, vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr
	fset.SetMinMaxPositionalArgs(1, 1)

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.PositionalArgumentsUsage = "WORKFLOW"
	upr.AddDescription(description...)
	upr.AddDescription(
		"The `WORKFLOW` is the workflow file name (e.g., `ndt.yml`).",
		"We communicate with `sonda-scand` using a Unix domain socket.",
		"Exit Code",
		"    0 (success)",
		"    2 (usage error)",
		"    3 (unix socket dial error)",
		"    4 (any other error)")

	upr.AddExamples(
		"Using the ndt.yml workflow",
		"    sondactl "+name+" ndt.yml")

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
