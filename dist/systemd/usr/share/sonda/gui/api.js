// SPDX-License-Identifier: GPL-3.0-or-later

// Client for the control API of `sonda-scand`.

// responseError returns the Error for a failed response. The body contains JSON
// when it comes from scand, and text when it comes from `main.js`. The status
// property of the Error contains the HTTP status.
async function responseError(resp) {
	const text = await resp.text();
	let message = text;
	try {
		message = JSON.parse(text).error ?? text;
	} catch {
		// not JSON
	}
	return Object.assign(new Error(`${resp.status} ${message}`), {status: resp.status});
}

// call sends a request and returns the JSON body of the response, or throws
// an Error. The options are the ones of `fetch`.
async function call(path, options) {
	const resp = await fetch(path, options);
	if (!resp.ok) {
		throw await responseError(resp);
	}
	return await resp.json();
}

// post sends a POST request with a JSON body and returns the JSON body of the
// response, or throws an Error.
async function post(path, body) {
	return await call(path, {method: "POST", body: JSON.stringify(body)});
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

// getJournal returns the bytes of the journal from offset as `{start, eof, data}`,
// or throws an Error. Without data to return, it waits a few seconds.
//
// The source is `{jobId, workflow}`, with at most one nonempty string. With
// two empty strings, it reads the logs of scand.
export async function getJournal({jobId, workflow}, offset) {
	const query = new URLSearchParams({jobId, workflow, offset});
	const resp = await fetch(`/api/journal?${query}`);
	if (!resp.ok) {
		throw await responseError(resp);
	}
	const body = new Uint8Array(await resp.arrayBuffer());
	const index = body.indexOf(10); // the first line contains the metadata
	const {start, eof} = JSON.parse(new TextDecoder().decode(body.subarray(0, index)));
	return {start, eof, data: body.subarray(index + 1)};
}

// getWorkflows returns the workflows, sorted by name, or throws an Error.
export async function getWorkflows() {
	const {workflows} = await call("/api/workflows");
	return workflows;
}

// triggerWorkflow asks to run a workflow as soon as possible and returns the
// ID of its job, or throws an Error. It does not wait for the workflow to run.
export async function triggerWorkflow(workflow) {
	const {jobId} = await post("/api/trigger", {workflow});
	return jobId;
}
