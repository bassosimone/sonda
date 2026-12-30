// SPDX-License-Identifier: GPL-3.0-or-later

// Client for the control API of `sonda-scand`.

// get returns the JSON body of a GET request, or throws an Error.
async function get(path) {
	const resp = await fetch(path);
	if (!resp.ok) {
		throw new Error(`${resp.status} ${await resp.text()}`);
	}
	return await resp.json();
}

// getWorkflows returns the workflows, sorted by name, or throws an Error.
export async function getWorkflows() {
	const {workflows} = await get("/api/workflows");
	return workflows;
}
