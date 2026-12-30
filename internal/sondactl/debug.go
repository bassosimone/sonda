// SPDX-License-Identifier: GPL-3.0-or-later

package sondactl

import (
	"context"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/vclip"
	"github.com/bassosimone/vflag"
)

const debugShortDescr = "Send debugging requests to the sonda daemons."

func (c *Commands) debugMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Create and init the debug dispatcher command.
	disp := vclip.NewDispatcherCommand(c.cfg.Prog+" debug", vflag.ExitOnError)
	disp.Exit = env.Exit
	disp.Stderr = env.Stderr
	disp.Stdout = env.UsageStdout
	disp.AddDescription(debugShortDescr)

	// Register the subcommands.
	disp.AddCommand("metrics", vclip.CommandFunc(c.debugMetricsMain), debugMetricsShortDescr)
	disp.AddCommand("ndt", vclip.CommandFunc(c.debugNdtMain), debugNdtShortDescr)
	disp.AddCommand("ptnop", vclip.CommandFunc(c.debugPtnopMain), debugPtnopShortDescr)

	// Dispatch to the selected subcommand.
	return disp.Main(ctx, args)
}
