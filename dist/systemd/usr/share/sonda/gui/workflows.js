// SPDX-License-Identifier: GPL-3.0-or-later

// The workflows section.

import {button, replaceRows, tableRow} from "./table.js";

const rowsElem = document.getElementById("workflows");

// formatTime formats an RFC 3339 time, which is undefined when there is none.
function formatTime(value) {
	return value === undefined ? "-" : new Date(value).toLocaleString();
}

// workflowRow returns the table row for a workflow.
function workflowRow(info, actions) {
	const name = info.workflow;
	return tableRow(
		[name],
		[info.enabled ? "yes" : "no"],
		[formatTime(info.lastRun)],
		[info.enabled ? formatTime(info.nextRun) : "-"],
		[
			button("Trigger", () => actions.trigger(name)),
			info.enabled ?
				button("Disable", () => actions.disable(name)) :
				button("Enable", () => actions.enable(name)),
		],
	);
}

// showWorkflows replaces the workflows in the page. The buttons call
// `actions.disable`, `actions.enable`, and `actions.trigger` with the
// workflow name.
export function showWorkflows(workflows, actions) {
	replaceRows(rowsElem, workflows.map((info) => workflowRow(info, actions)));
}
