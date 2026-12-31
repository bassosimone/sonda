// SPDX-License-Identifier: GPL-3.0-or-later

// The journal section. Unlike the other sections, it requests its own data,
// because it follows one source at a time, using long polling.

import {formatTime, formatValue, JournalFormatter} from "./journalformat.js";
import {readJournal} from "./journalreader.js";
import {button} from "./table.js";
import {formatOptionalTime} from "./time.js";

// maxLines is the maximum number of lines in the page.
const maxLines = 1000;

// retryInterval is the time to wait after an error, in milliseconds.
const retryInterval = 5000;

// scandSource is the source containing the logs of sonda-scand.
const scandSource = {jobId: "", workflow: ""};

const jobElem = document.getElementById("journal-job");
const linesElem = document.getElementById("journal-lines");
const rawElem = document.getElementById("journal-raw");
const scandElem = document.getElementById("journal-scand");
const stateElem = document.getElementById("journal-state");
const tabsElem = document.getElementById("journal-tabs");
const workflowsElem = document.getElementById("journal-workflows");

// current is the source that we follow: `{jobId, workflow}`.
let current = null;

// following is whether to keep showing the last line: the user did not scroll up.
let following = true;

// formatRaw formats a JSON line as the time, the level, the message, and the
// other fields. It returns a line that is not a JSON object verbatim.
function formatRaw(line) {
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

// newFormat returns the function that formats the lines of a source. It returns
// null or a formatted line (see journalformat.js).
function newFormat() {
	if (rawElem.checked) {
		return (line) => ({key: "", parts: [formatRaw(line)]});
	}
	const formatter = new JournalFormatter();
	return (line) => formatter.format(line);
}

// lineElement returns the element for a formatted line.
function lineElement({key, parts}) {
	const elem = document.createElement("div");
	elem.dataset.key = key;
	for (const part of parts) {
		if (typeof part === "string") {
			elem.append(part);
			continue;
		}
		const span = document.createElement("span");
		span.className = part.style;
		span.textContent = part.text;
		elem.append(span);
	}
	return elem;
}

// appendLines appends formatted lines to the page and removes the oldest
// ones. It keeps showing the last line, unless the user scrolled up.
function appendLines(lines) {
	for (const line of lines.slice(-maxLines)) {
		const last = linesElem.lastElementChild;
		if (line.key !== "" && last?.dataset.key === line.key) {
			last.remove();
		}
		linesElem.append(lineElement(line));
	}
	while (linesElem.childElementCount > maxLines) {
		linesElem.firstElementChild.remove();
	}
	showLastLine();
}

// showLastLine scrolls to the last line, unless the user scrolled up.
function showLastLine() {
	if (following) {
		linesElem.scrollTop = linesElem.scrollHeight;
	}
}

// showState shows the state of following the source, using a class of `style.css`.
function showState(style, text) {
	stateElem.className = style;
	stateElem.textContent = text;
}

// follow shows the journal of source until the job ends, or until the user
// chooses another source. After an error, it starts again from the oldest
// event, because sonda-scand may have restarted, which clears the journal.
//
// It does not try again with a job, because a restart also forgets the jobs.
async function follow(source) {
	current = source;
	following = true;
	linesElem.replaceChildren();
	showState("detail", "○ loading");
	for (;;) {
		const format = newFormat();
		let first = true;
		try {
			for await (const {lines, lost} of readJournal(source)) {
				if (current !== source) {
					return;
				}
				if (first) {
					linesElem.replaceChildren();
					showState("ok", "● live");
					first = false;
				}
				if (lost > 0) {
					appendLines([{key: "", parts: [`[lost ${lost} bytes]`]}]);
				}
				appendLines(lines.map(format).filter((line) => line !== null));
			}
			showState("detail", "○ ended");
			return;
		} catch (err) {
			if (current !== source) {
				return;
			}
			if (err.status === 404 && source.workflow !== "") {
				showState("detail", "○ no runs since sonda-scand started");
			} else {
				showState("error", `● error: ${err.message}`);
			}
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

// markTab marks the tab of the current source.
function markTab() {
	for (const elem of tabsElem.querySelectorAll("button")) {
		const {jobId, workflow} = elem.dataset;
		const selected = jobId === current.jobId && workflow === current.workflow;
		elem.setAttribute("aria-current", String(selected));
	}
}

// select marks the tab of a source and follows the source. It passes a copy
// to follow, which stops the previous one by comparing the objects.
function select(source) {
	follow({...source});
	markTab();
}

// sourceTab returns the tab to select a source.
function sourceTab(text, title, source) {
	const elem = button(text, () => select(source));
	elem.title = title;
	elem.dataset.jobId = source.jobId;
	elem.dataset.workflow = source.workflow;
	return elem;
}

// jobTabText returns the text of the tab of a job.
function jobTabText(info) {
	const start = info.startTime === undefined ? "new job" : formatOptionalTime(info.startTime).slice(11);
	return `${info.workflow} · ${start}`;
}

// followJob follows a job, using the only job tab. The start time of the job
// is optional.
export function followJob(info) {
	const source = {jobId: info.jobId, workflow: ""};
	jobElem.replaceChildren(sourceTab(jobTabText(info), `Job ${info.jobId}`, source));
	select(source);
}

// showJournalJobs updates the text of the job tab, because a job may not have
// a start time when its tab opens.
export function showJournalJobs(jobs) {
	const tab = jobElem.firstElementChild;
	const info = jobs.find((info) => info.jobId === tab?.dataset.jobId);
	if (info !== undefined && tab.textContent !== jobTabText(info)) {
		tab.textContent = jobTabText(info);
	}
}

// showJournalWorkflows replaces the tabs of the workflows, unless they are
// the same.
export function showJournalWorkflows(names) {
	const old = Array.from(workflowsElem.children, (elem) => elem.dataset.workflow);
	if (old.join() === names.join()) {
		return;
	}
	workflowsElem.replaceChildren(...names.map((name) =>
		sourceTab(name, `All the runs of ${name}`, {jobId: "", workflow: name})));
	markTab();
}

linesElem.addEventListener("scroll", () => {
	const bottom = linesElem.scrollHeight - linesElem.clientHeight;
	following = linesElem.scrollTop >= bottom - 5;
});

// The height changes with the window and with the number of jobs.
new ResizeObserver(showLastLine).observe(linesElem);

rawElem.addEventListener("change", () => follow({...current}));
scandElem.append(sourceTab("sonda-scand", "The logs of sonda-scand", scandSource));
select(scandSource);
