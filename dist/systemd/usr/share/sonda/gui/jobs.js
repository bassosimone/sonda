// SPDX-License-Identifier: GPL-3.0-or-later

// The jobs section.

import {button, replaceRows, tableRow} from "./table.js";

// maxTerminated is the maximum number of terminated jobs to show.
const maxTerminated = 5;

const rowsElem = document.getElementById("jobs");

// jobRow returns the table row for a job.
function jobRow(info, actions) {
	const buttons = [button("Logs", () => actions.showLogs(info.jobId, info.workflow))];
	if (info.jobState !== "terminated") {
		buttons.push(button("Cancel", () => actions.cancel(info.jobId)));
	}
	return tableRow([info.jobId], [info.workflow], [info.jobState], buttons);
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
