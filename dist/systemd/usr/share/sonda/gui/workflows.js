// SPDX-License-Identifier: GPL-3.0-or-later

// The workflows section.

const rowsElem = document.getElementById("workflows");

// formatTime formats an RFC 3339 time, which is undefined when there is none.
function formatTime(value) {
	return value === undefined ? "-" : new Date(value).toLocaleString();
}

// tableRow returns a table row with a cell for each text.
function tableRow(...texts) {
	const row = document.createElement("tr");
	for (const text of texts) {
		row.insertCell().textContent = text;
	}
	return row;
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
	rowsElem.replaceChildren(...workflows.map(workflowRow));
}
