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
	disp := vclip.NewDispatcherCommand("sonda", vflag.ExitOnError)
	disp.Exit = env.Exit
	disp.Stderr = env.Stderr
	disp.Stdout = env.UsageStdout
	disp.AddDescription(
		"Experimental single binary running all the sonda daemons. " +
			"It targets systems other than Linux, where the sonda package " +
			"runs each daemon as a separate service.")

	// Wire version reporting.
	disp.AddVersionHandlers(buildcfg.Version)

	// Register the subcommands.
	disp.AddCommand("serve", vclip.CommandFunc(serveMain), serveShortDescr)

	// Dispatch to the selected subcommand.
	return disp.Main(ctx, args)
}
