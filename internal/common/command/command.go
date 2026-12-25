// SPDX-License-Identifier: GPL-3.0-or-later

// Package command contains common boilerplate wrapping the `main` of commands.
package command

import (
	"context"
	"os"

	"github.com/bassosimone/deferexit"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/vclip"
)

// Main runs the `main` function inside a scope with this setup:
//
//  1. It is safe to use [deferexit] because a [deferexit.Panic] is
//     recovered by [deferexit.Recover], which passes the exit code
//     to [os.Exit].
//
//  2. A [*testable.Environ] is created using [testable.NewEnvironOS]
//     and bound to the context passed to the `main` function using
//     the [testable.WithEnviron] function.
//
//  3. The `main` function runs inside a [*vclip.RootCommand] so that
//     signals cancel the context passed to `main`.
//
//  4. [*vclip.RootCommand.LogFatalOnError0] is re-routed to use
//     the [*testable.Environ.LogFatalOnError0] func.
func Main(main func(ctx context.Context, args []string) error) {
	defer deferexit.Recover(os.Exit)

	rootEnv := testable.NewEnvironOS()
	ctx := testable.WithEnviron(context.Background(), rootEnv)

	root := vclip.NewRootCommand(vclip.CommandFunc(main))
	root.LogFatalOnError0 = rootEnv.LogFatalOnError0

	root.Main(ctx, rootEnv.Args[1:])
}
