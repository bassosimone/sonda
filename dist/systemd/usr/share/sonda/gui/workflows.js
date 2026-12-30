// SPDX-License-Identifier: GPL-3.0-or-later

// The workflows section.

import {replaceRows, tableRow} from "./table.js";

const rowsElem = document.getElementById("workflows");

// formatTime formats an RFC 3339 time, which is undefined when there is none.
function formatTime(value) {
	return value === undefined ? "-" : new Date(value).toLocaleString();
}

// workflowRow returns the table row for a workflow.
function workflowRow(info) {
	return tableRow(
		info.workflow,
		info.enabled ? "yes" : "no",
		formatTime(info.lastRun),
		info.enabled ? formatTime(info.nextRun) : "-",
	);
}

// showWorkflows replaces the workflows in the page.
export function showWorkflows(workflows) {
	replaceRows(rowsElem, workflows.map(workflowRow));
}
