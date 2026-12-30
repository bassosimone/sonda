// SPDX-License-Identifier: GPL-3.0-or-later

// The jobs section.

import {replaceRows, tableRow} from "./table.js";

// maxTerminated is the maximum number of terminated jobs to show.
const maxTerminated = 5;

const rowsElem = document.getElementById("jobs");

// jobRow returns the table row for a job.
function jobRow(info) {
	return tableRow(info.jobId, info.workflow, info.jobState);
}

// showJobs replaces the jobs in the page. It shows all the pending and
// running jobs, and only the last terminated ones.
export function showJobs(jobs) {
	const live = jobs.filter((info) => info.jobState !== "terminated");
	const terminated = jobs.filter((info) => info.jobState === "terminated");
	replaceRows(rowsElem, [...live, ...terminated.slice(0, maxTerminated)].map(jobRow));
}
