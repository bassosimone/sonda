// SPDX-License-Identifier: GPL-3.0-or-later

// Connects the API with the sections of the page.

import {getJobs, getWorkflows} from "./api.js";
import {showJobs} from "./jobs.js";
import {showWorkflows} from "./workflows.js";

// refreshInterval is the time between two refreshes, in milliseconds.
const refreshInterval = 2000;

const statusElem = document.getElementById("status");

// lastUpdate is the time of the last successful refresh.
let lastUpdate = "never";

// refresh requests the data and updates the page. It does not throw: on
// error, it shows the error and the page keeps the old data.
async function refresh() {
	try {
		const [workflows, jobs] = await Promise.all([getWorkflows(), getJobs()]);
		showWorkflows(workflows);
		showJobs(jobs);
		lastUpdate = new Date().toLocaleTimeString();
		statusElem.textContent = `Last update: ${lastUpdate}`;
	} catch (err) {
		statusElem.textContent = `Last update: ${lastUpdate}. Error: ${err.message}`;
	}
}

// refreshLoop refreshes the page forever. It waits for each refresh to
// finish, so a slow server does not cause many requests at the same time.
async function refreshLoop() {
	await refresh();
	setTimeout(refreshLoop, refreshInterval);
}

document.getElementById("refresh").addEventListener("click", refresh);
refreshLoop();
