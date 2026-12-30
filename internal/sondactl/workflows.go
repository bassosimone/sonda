// SPDX-License-Identifier: GPL-3.0-or-later

package sondactl

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/vflag"
)

const workflowsShortDescr = "List the workflows."

func (c *Commands) workflowsMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(c.cfg.RunDir, "scand", controlrpc.SocketName)
	)
	fset := vflag.NewFlagSet(c.cfg.Prog+" workflows", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		workflowsShortDescr,
		"We print one line per workflow, sorted by name, containing the name, "+
			"the state (`enabled` or `disabled`), and the time of the next run. "+
			"The time is `-` when the workflow is disabled, or never ran.",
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

	// 4. Get and print the workflows.
	clnt := controlrpc.NewClient(env, controlSocket)
	infos, err := clnt.Workflows(ctx)
	for _, info := range infos {
		state, nextRun := "disabled", "-"
		if info.Enabled {
			state = "enabled"
			if !info.NextRun.IsZero() {
				nextRun = info.NextRun.Local().Format(time.RFC3339)
			}
		}
		fmt.Fprintf(env.Stdout, "%s %s %s\n", info.Workflow, state, nextRun)
	}

	// 5. Map the error to the exit code.
	var operr *net.OpError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &operr) && operr.Op == "dial":
		logger.Error("controlrpc.Workflows", slog.Any("err", err))
		env.Exit(3)
	default:
		logger.Error("controlrpc.Workflows", slog.Any("err", err))
		env.Exit(4)
	}
	return nil
}
