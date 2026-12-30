// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"path/filepath"

	"github.com/bassosimone/sonda/internal/common/buildcfg"
	"github.com/bassosimone/sonda/internal/common/command"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/sondactl"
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
		"Experimental single binary running all the sonda daemons, " +
			"and the client that controls and debugs them. " +
			"It targets systems other than Linux, where the sonda package " +
			"runs each daemon as a separate service.")

	// Wire version reporting.
	disp.AddVersionHandlers(buildcfg.Version)

	// Register the subcommands.
	//
	// TODO(bassosimone): `serve` uses short relative socket paths, while the
	// client uses the full path. With a long root directory, the full path exceeds
	// the `sun_path` limit (see unix(7)), and the client cannot connect.
	rootDir, err := findRootDir(env)
	if err != nil {
		return err
	}
	disp.AddCommand("serve", vclip.CommandFunc(serveMain), serveShortDescr)
	cmds := sondactl.New(sondactl.Config{
		Prog:   "sonda",
		RunDir: filepath.Join(rootDir, runDir),
	})
	cmds.Register(disp)

	// Dispatch to the selected subcommand.
	return disp.Main(ctx, args)
}
