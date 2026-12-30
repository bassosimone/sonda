// SPDX-License-Identifier: GPL-3.0-or-later

const statusElem = document.getElementById("status");
const workflowsElem = document.getElementById("workflows");

// get returns the JSON body of a GET request, or throws an Error.
async function get(path) {
	const resp = await fetch(path);
	if (!resp.ok) {
		throw new Error(`${resp.status} ${await resp.text()}`);
	}
	return await resp.json();
}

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

// refresh reads the workflows and updates the page.
async function refresh() {
	try {
		const {workflows} = await get("/api/workflows");
		workflowsElem.replaceChildren(...workflows.map(workflowRow));
		statusElem.textContent = `Updated at ${new Date().toLocaleTimeString()}`;
	} catch (err) {
		statusElem.textContent = `Error: ${err.message}`;
	}
}

document.getElementById("refresh").addEventListener("click", refresh);
refresh();
