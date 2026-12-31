// SPDX-License-Identifier: GPL-3.0-or-later

// The jobs section.

import {button, replaceRows, tableRow} from "./table.js";
import {formatOptionalTime} from "./time.js";

// maxTerminated is the maximum number of terminated jobs to show.
const maxTerminated = 5;

// stateStyles maps a job state or result to a class of `style.css`.
const stateStyles = {
	canceled: "warning",
	completed: "ok",
	failed: "error",
	pending: "detail",
	running: "data",
};

const rowsElem = document.getElementById("jobs");

// formatDuration returns the duration of a terminated job, in seconds. We do
// not show the duration of a running job: it would change at each refresh, and
// replacing the rows during a click loses the click.
function formatDuration(info) {
	if (info.startTime === undefined || info.endTime === undefined) {
		return "-";
	}
	const elapsed = new Date(info.endTime) - new Date(info.startTime);
	return `${(elapsed / 1000).toFixed(1)} s`;
}

// stateElement returns the element for the result of a terminated job, or for
// the state of the other jobs.
function stateElement(info) {
	const elem = document.createElement("span");
	elem.textContent = info.jobResult ?? info.jobState;
	elem.className = stateStyles[elem.textContent] ?? "";
	return elem;
}

// jobRow returns the table row for a job. The row contains the job ID as an
// attribute, because the buttons use it (see replaceRows).
function jobRow(info, actions) {
	const buttons = [button("Logs", () => actions.showLogs(info.jobId, info.workflow))];
	if (info.jobState !== "terminated") {
		buttons.push(button("Cancel", () => actions.cancel(info.jobId)));
	}
	const row = tableRow(
		[info.workflow],
		[stateElement(info)],
		[formatOptionalTime(info.startTime)],
		[formatDuration(info)],
		buttons,
	);
	row.dataset.jobId = info.jobId;
	return row;
}

// showJobs replaces the jobs in the page. It shows all the pending and
// running jobs, and only the last terminated ones. The buttons call
// `actions.cancel` with the job ID, and `actions.showLogs` with the job ID
// and the workflow name.
export function showJobs(jobs, actions) {
	const live = jobs.filter((info) => info.jobState !== "terminated");
	const terminated = jobs.filter((info) => info.jobState === "terminated");
	const shown = [...live, ...terminated.slice(0, maxTerminated)];
	replaceRows(rowsElem, shown.map((info) => jobRow(info, actions)));
}
