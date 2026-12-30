// SPDX-License-Identifier: GPL-3.0-or-later

// The jobs section.

import {replaceRows, tableRow} from "./table.js";

const rowsElem = document.getElementById("jobs");

// jobRow returns the table row for a job.
function jobRow(info) {
	return tableRow(info.jobId, info.workflow, info.jobState);
}

// showJobs replaces the jobs in the page.
export function showJobs(jobs) {
	replaceRows(rowsElem, jobs.map(jobRow));
}
