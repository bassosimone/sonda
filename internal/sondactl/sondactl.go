// SPDX-License-Identifier: GPL-3.0-or-later

// Package sondactl implements the `sondactl` subcommands.
package sondactl

import "github.com/bassosimone/vclip"

// AddCommands adds the subcommands to the given dispatcher.
func AddCommands(disp *vclip.DispatcherCommand) {
	disp.AddCommand("cancel", vclip.CommandFunc(cancelMain), cancelShortDescr)
	disp.AddCommand("debug", vclip.CommandFunc(debugMain), debugShortDescr)
	disp.AddCommand("disable", vclip.CommandFunc(disableMain), disableShortDescr)
	disp.AddCommand("enable", vclip.CommandFunc(enableMain), enableShortDescr)
	disp.AddCommand("jobs", vclip.CommandFunc(jobsMain), jobsShortDescr)
	disp.AddCommand("journal", vclip.CommandFunc(journalMain), journalShortDescr)
	disp.AddCommand("trigger", vclip.CommandFunc(triggerMain), triggerShortDescr)
}
