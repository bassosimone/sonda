// SPDX-License-Identifier: GPL-3.0-or-later

// Client for the control API of `sonda-scand`.

// call sends a request and returns the JSON body of the response, or throws
// an Error. The options are the ones of `fetch`.
async function call(path, options) {
	const resp = await fetch(path, options);
	if (!resp.ok) {
		throw new Error(`${resp.status} ${await resp.text()}`);
	}
	return await resp.json();
}

// post sends a POST request with a JSON body, or throws an Error.
async function post(path, body) {
	await call(path, {method: "POST", body: JSON.stringify(body)});
}

// cancelJob cancels a pending or running job, or throws an Error.
export async function cancelJob(jobId) {
	await post("/api/cancel", {jobId});
}

// disableWorkflow disables a workflow, or throws an Error.
export async function disableWorkflow(workflow) {
	await post("/api/disable", {workflow});
}

// enableWorkflow enables a workflow, or throws an Error.
export async function enableWorkflow(workflow) {
	await post("/api/enable", {workflow});
}

// getJobs returns the pending and running jobs, sorted by workflow, and then
// the last terminated jobs, the last terminated first, or throws an Error.
export async function getJobs() {
	const {jobs} = await call("/api/jobs");
	return jobs;
}

// getWorkflows returns the workflows, sorted by name, or throws an Error.
export async function getWorkflows() {
	const {workflows} = await call("/api/workflows");
	return workflows;
}

// triggerWorkflow asks to run a workflow as soon as possible, or throws
// an Error. It does not wait for the workflow to run.
export async function triggerWorkflow(workflow) {
	await post("/api/trigger", {workflow});
}
