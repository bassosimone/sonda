// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"

	"github.com/bassosimone/sonda/internal/common/buildcfg"
	"github.com/bassosimone/sonda/internal/common/command"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/vclip"
	"github.com/bassosimone/vflag"
)

func main() {
	command.Main(mainMain)
}

func mainMain(ctx context.Context, args []string) error {
	// Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// Create and init the root dispatcher command.
	disp := vclip.NewDispatcherCommand("sondactl", vflag.ExitOnError)
	disp.Exit = env.Exit
	disp.Stderr = env.Stderr
	disp.Stdout = env.UsageStdout
	disp.AddDescription("Control and debug the sonda daemons.")

	// Wire version reporting.
	disp.AddVersionHandlers(buildcfg.Version)

	// Register the subcommands.
	disp.AddCommand("cancel", vclip.CommandFunc(cancelMain), cancelShortDescr)
	disp.AddCommand("debug", vclip.CommandFunc(debugMain), debugShortDescr)
	disp.AddCommand("disable", vclip.CommandFunc(disableMain), disableShortDescr)
	disp.AddCommand("enable", vclip.CommandFunc(enableMain), enableShortDescr)
	disp.AddCommand("jobs", vclip.CommandFunc(jobsMain), jobsShortDescr)
	disp.AddCommand("journal", vclip.CommandFunc(journalMain), journalShortDescr)
	disp.AddCommand("trigger", vclip.CommandFunc(triggerMain), triggerShortDescr)

	// Dispatch to the selected subcommand.
	return disp.Main(ctx, args)
}
