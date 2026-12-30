// SPDX-License-Identifier: GPL-3.0-or-later

// The journal section. Unlike the other sections, it requests its own data,
// because it follows one source at a time, using long polling.

import {readJournal} from "./journalreader.js";

// maxLines is the maximum number of lines in the page.
const maxLines = 1000;

// retryInterval is the time to wait after an error, in milliseconds.
const retryInterval = 5000;

const jobsElem = document.getElementById("journal-jobs");
const linesElem = document.getElementById("journal-lines");
const sourceElem = document.getElementById("journal-source");
const stateElem = document.getElementById("journal-state");
const workflowsElem = document.getElementById("journal-workflows");

// current is the source that we follow: `{jobId, workflow}`.
let current = null;

// formatTime returns the time of day in an RFC 3339 time, with milliseconds.
function formatTime(value) {
	const match = /T(\d+:\d+:\d+)(\.\d+)?/.exec(value);
	return match === null ? "" : match[1] + (match[2] ?? ".").slice(0, 4).padEnd(4, "0");
}

// formatValue returns simple strings verbatim, and other values as JSON.
function formatValue(value) {
	const simple = typeof value === "string" && /^[^\s"\p{C}]+$/u.test(value);
	return simple ? value : JSON.stringify(value);
}

// formatLine formats a JSON line as the time, the level, the message, and the
// other fields. It returns a line that is not a JSON object verbatim.
function formatLine(line) {
	let event;
	try {
		event = JSON.parse(line);
	} catch {
		return line;
	}
	if (typeof event !== "object" || event === null) {
		return line;
	}
	// The logs contain `time`, and most events contain `t`.
	const {time, t, level, msg, ...others} = event;
	const fields = Object.entries(others).map(([key, value]) => `${key}=${formatValue(value)}`);
	return [
		formatTime(time ?? t).padEnd(12),
		String(level ?? "").padEnd(5),
		formatValue(msg ?? ""),
		...fields,
	].join(" ");
}

// appendLines appends lines to the page and removes the oldest ones. It keeps
// showing the last line, unless the user scrolled up.
function appendLines(lines) {
	const bottom = linesElem.scrollHeight - linesElem.clientHeight;
	const following = linesElem.scrollTop >= bottom - 5;
	for (const line of lines.slice(-maxLines)) {
		const elem = document.createElement("div");
		elem.textContent = line;
		linesElem.append(elem);
	}
	while (linesElem.childElementCount > maxLines) {
		linesElem.firstElementChild.remove();
	}
	if (following) {
		linesElem.scrollTop = linesElem.scrollHeight;
	}
}

// follow shows the journal of source until the job ends, or until the user
// chooses another source. After an error, it starts again from the oldest
// event, because sonda-scand may have restarted, which clears the journal.
//
// It does not try again with a job, because a restart also forgets the jobs.
async function follow(source) {
	current = source;
	linesElem.replaceChildren();
	stateElem.textContent = "Loading...";
	for (;;) {
		let first = true;
		try {
			for await (const {lines, lost} of readJournal(source)) {
				if (current !== source) {
					return;
				}
				if (first) {
					linesElem.replaceChildren();
					stateElem.textContent = "Following.";
					first = false;
				}
				if (lost > 0) {
					appendLines([`[lost ${lost} bytes]`]);
				}
				appendLines(lines.map(formatLine));
			}
			stateElem.textContent = "The job has no more events.";
			return;
		} catch (err) {
			if (current !== source) {
				return;
			}
			stateElem.textContent = `Error: ${err.message}`;
		}
		if (source.jobId !== "") {
			return;
		}
		await new Promise((resolve) => setTimeout(resolve, retryInterval));
		if (current !== source) {
			return;
		}
	}
}

// sourceOption returns the option to select a source.
function sourceOption(text, source) {
	const elem = document.createElement("option");
	elem.textContent = text;
	elem.dataset.jobId = source.jobId;
	elem.dataset.workflow = source.workflow;
	return elem;
}

// followSelected follows the selected source.
function followSelected() {
	const {jobId, workflow} = sourceElem.selectedOptions[0].dataset;
	follow({jobId, workflow});
}

// followJob selects and follows a job.
export function followJob(jobId, workflow) {
	const option = sourceOption(`${workflow} ${jobId}`, {jobId, workflow: ""});
	jobsElem.replaceChildren(option);
	option.selected = true;
	followSelected();
}

// showJournalWorkflows replaces the workflows that the user can select, unless
// they are the same.
export function showJournalWorkflows(names) {
	const old = Array.from(workflowsElem.children, (elem) => elem.dataset.workflow);
	if (old.join() === names.join()) {
		return;
	}
	workflowsElem.replaceChildren(...names.map((name) => {
		const option = sourceOption(name, {jobId: "", workflow: name});
		option.selected = name === current.workflow;
		return option;
	}));
}

sourceElem.addEventListener("change", followSelected);
followSelected();
