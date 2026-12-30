// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/config"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/controlrpc"
	"github.com/bassosimone/vflag"
)

const guiShortDescr = "Show the graphical user interface."

// guiMain replaces this process with `gjs` running the GUI script. Thus, it
// only returns on error.
//
// It is not part of [sondactl.Commands] because `sonda` targets systems
// where GTK is unusual.
func guiMain(ctx context.Context, args []string) error {
	// 1. Inject dependencies using testable.
	env := testable.ContextEnviron(ctx)

	// 2. Parse command line flags.
	var (
		controlSocket = filepath.Join(config.DefaultRunDir(env), "scand", controlrpc.SocketName)
	)
	fset := vflag.NewFlagSet("sondactl gui", vflag.ExitOnError)

	fset.Exit = env.Exit
	fset.Stdout = env.UsageStdout
	fset.Stderr = env.Stderr

	upr := vflag.NewDefaultUsagePrinter()
	fset.UsagePrinter = upr
	upr.AddDescription(
		guiShortDescr,
		"We need the `gjs` and `gir1.2-webkit-6.0` packages.",
		"We communicate with `sonda-scand` using a Unix domain socket.",
		"Exit Code",
		"    0 (success)",
		"    1 (cannot show the interface)",
		"    2 (usage error)")

	fset.AutoHelp('h', "help", "Show this help message and exit.")

	fset.StringVar(&controlSocket, 0, "control-socket",
		"Unix domain socket `PATH` of the `sonda-scand` control service.",
		"Default: `@DEFAULT_VALUE@`.")

	runtimex.PanicOnError0(fset.Parse(args)) // cannot fail: using vflag.ExitOnError

	// 3. Become gjs.
	gjs, err := env.LookPath("gjs")
	if err != nil {
		return fmt.Errorf("sondactl gui: please, install gjs and gir1.2-webkit-6.0: %w", err)
	}
	script := filepath.Join(config.DefaultDataDir(env), "gui", "main.js")
	argv := []string{"gjs", "-m", script, controlSocket}
	if err := env.UnixExec(gjs, argv, env.Environ()); err != nil {
		return fmt.Errorf("sondactl gui: cannot execute %s: %w", gjs, err)
	}
	return nil
}
