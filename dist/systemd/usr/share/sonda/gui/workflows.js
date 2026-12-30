// SPDX-License-Identifier: GPL-3.0-or-later

// The workflows section.

import {button, replaceRows, tableRow} from "./table.js";
import {formatOptionalTime} from "./time.js";

const rowsElem = document.getElementById("workflows");

// workflowRow returns the table row for a workflow.
function workflowRow(info, actions) {
	const name = info.workflow;
	return tableRow(
		[name],
		[info.enabled ? "yes" : "no"],
		[formatOptionalTime(info.lastRun)],
		[info.enabled ? formatOptionalTime(info.nextRun) : "-"],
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
