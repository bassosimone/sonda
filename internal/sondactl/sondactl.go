// SPDX-License-Identifier: GPL-3.0-or-later

// Package sondactl implements the `sondactl` subcommands.
package sondactl

import "github.com/bassosimone/vclip"

// Config contains the settings for [New].
type Config struct {
	// Prog is the program name to use in the help text (e.g., `sondactl`).
	Prog string

	// RunDir is the directory containing the runtime directories
	// of the daemons (e.g., `/run/sonda`).
	RunDir string
}

// Commands implements the `sondactl` subcommands.
//
// Construct using [New].
type Commands struct {
	cfg Config
}

// New creates a new [*Commands] using the given [Config].
func New(cfg Config) *Commands {
	return &Commands{cfg: cfg}
}

// Register adds the subcommands to the given dispatcher.
func (c *Commands) Register(disp *vclip.DispatcherCommand) {
	disp.AddCommand("cancel", vclip.CommandFunc(c.cancelMain), cancelShortDescr)
	disp.AddCommand("debug", vclip.CommandFunc(c.debugMain), debugShortDescr)
	disp.AddCommand("disable", vclip.CommandFunc(c.disableMain), disableShortDescr)
	disp.AddCommand("enable", vclip.CommandFunc(c.enableMain), enableShortDescr)
	disp.AddCommand("jobs", vclip.CommandFunc(c.jobsMain), jobsShortDescr)
	disp.AddCommand("journal", vclip.CommandFunc(c.journalMain), journalShortDescr)
	disp.AddCommand("trigger", vclip.CommandFunc(c.triggerMain), triggerShortDescr)
	disp.AddCommand("workflows", vclip.CommandFunc(c.workflowsMain), workflowsShortDescr)
}
