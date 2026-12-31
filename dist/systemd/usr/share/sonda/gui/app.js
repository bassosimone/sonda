// SPDX-License-Identifier: GPL-3.0-or-later

// Connects the API with the sections of the page.

import * as api from "./api.js";
import {showJobs} from "./jobs.js";
import {followJob, showJournalJobs, showJournalWorkflows} from "./journal.js";
import {formatTime} from "./time.js";
import {showWorkflows} from "./workflows.js";

// refreshInterval is the time between two refreshes, in milliseconds.
const refreshInterval = 2000;

const actionElem = document.getElementById("action");
const statusElem = document.getElementById("status");

// actions contains the functions that the buttons call.
const actions = {
	cancel: (jobId) => runAction(`Cancel ${jobId}`, () => api.cancelJob(jobId)),
	disable: (workflow) => runAction(`Disable ${workflow}`, () => api.disableWorkflow(workflow)),
	enable: (workflow) => runAction(`Enable ${workflow}`, () => api.enableWorkflow(workflow)),
	showLogs: followJob,
	trigger: (workflow) => runAction(`Trigger ${workflow}`, async () => {
		const jobId = await api.triggerWorkflow(workflow);
		followJob({jobId, workflow});
	}),
};

// actionRunning is true while an action runs.
let actionRunning = false;

// lastUpdate is the time of the last successful refresh.
let lastUpdate = "never";

// refresh requests the data and updates the page. It does not throw: on
// error, it shows the error and the page keeps the old data.
async function refresh() {
	try {
		const [workflows, jobs] = await Promise.all([api.getWorkflows(), api.getJobs()]);
		showWorkflows(workflows, actions);
		showJobs(jobs, actions);
		showJournalJobs(jobs);
		showJournalWorkflows(workflows.map((info) => info.workflow));
		lastUpdate = formatTime(new Date());
		statusElem.textContent = `Last update: ${lastUpdate}`;
		statusElem.className = "detail";
	} catch (err) {
		statusElem.textContent = `Last update: ${lastUpdate}. Error: ${err.message}`;
		statusElem.className = "error";
	}
}

// runAction runs func, shows whether it worked, and refreshes the page. It
// does not throw. While an action runs, it ignores the other ones, e.g., the
// second click of a double click.
async function runAction(name, func) {
	if (actionRunning) {
		return;
	}
	actionRunning = true;
	actionElem.textContent = `${name}...`;
	actionElem.className = "detail";
	try {
		await func();
		actionElem.textContent = `${name}: ok`;
		actionElem.className = "ok";
	} catch (err) {
		actionElem.textContent = `${name}: error: ${err.message}`;
		actionElem.className = "error";
	}
	actionRunning = false;
	await refresh();
}

// refreshLoop refreshes the page forever. It waits for each refresh to
// finish, so a slow server does not cause many requests at the same time.
async function refreshLoop() {
	await refresh();
	setTimeout(refreshLoop, refreshInterval);
}

refreshLoop();
