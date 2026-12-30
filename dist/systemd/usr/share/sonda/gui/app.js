// SPDX-License-Identifier: GPL-3.0-or-later

// Connects the API with the sections of the page.

import {getWorkflows} from "./api.js";
import {showWorkflows} from "./workflows.js";

const statusElem = document.getElementById("status");

// refresh requests the data and updates the page.
async function refresh() {
	try {
		showWorkflows(await getWorkflows());
		statusElem.textContent = `Updated at ${new Date().toLocaleTimeString()}`;
	} catch (err) {
		statusElem.textContent = `Error: ${err.message}`;
	}
}

document.getElementById("refresh").addEventListener("click", refresh);
refresh();
