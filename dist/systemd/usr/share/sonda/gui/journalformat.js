// SPDX-License-Identifier: GPL-3.0-or-later

// Formats the journal events and logs for humans, like `sondactl journal -o short`.
//
// This is a port of `internal/sondactl/journalfmt`: change them together.
// See its documentation for the rules and for the meaning of the styles.
//
// A formatted line is `{key, parts}`. A line replaces the previous one when they
// have the same nonempty key. Each part is a string or a `{style, text}`
// object, where style is a class of `style.css`.

const styled = (style, text) => ({style, text});

// parseTime returns the milliseconds since the epoch of an RFC 3339 time. The
// Date class would drop the digits after the milliseconds.
function parseTime(value) {
	const [, seconds, fraction, zone] = /^(.*T\d+:\d+:\d+)(\.\d+)?(.*)$/.exec(value);
	return Date.parse(seconds + zone) + Number(fraction ?? 0) * 1000;
}

// formatTime returns the time of day in an RFC 3339 time, with milliseconds.
export function formatTime(value) {
	const match = /T(\d+:\d+:\d+)(\.\d+)?/.exec(value);
	return match === null ? "" : match[1] + (match[2] ?? ".").slice(0, 4).padEnd(4, "0");
}

// formatValue returns simple strings verbatim, and other values as JSON.
export function formatValue(value) {
	const simple = typeof value === "string" && /^[^\s"\p{C}]+$/u.test(value);
	return simple ? value : JSON.stringify(value);
}

function formatDuration(ms) {
	return ms < 1000 ? `${ms.toFixed(1)} ms` : `${(ms / 1000).toFixed(1)} s`;
}

function formatElapsed(ev) {
	return styled("detail", `(${formatDuration(parseTime(ev.t) - parseTime(ev.t0))})`);
}

// hasError returns whether the event contains an error, possibly empty.
function hasError(ev) {
	return ev.err !== undefined && ev.err !== null;
}

function formatResult(ev) {
	return ev.err ? styled("error", ev.err) : styled("ok", "ok");
}

function formatHTTPResult(ev) {
	if (ev.err) {
		return formatResult(ev);
	}
	const code = ev.httpResponseStatusCode ?? 0;
	return styled(code >= 400 ? "warning" : "ok", String(code));
}

function formatALPN(ev) {
	return ev.tlsNegotiatedProtocol ? [", ", styled("data", ev.tlsNegotiatedProtocol)] : [];
}

function formatRecords(type, ev) {
	return [`  ${type} `, styled("data", (ev.dnsRecordsList ?? []).join(" "))];
}

// formatSpeed formats a speed in bit/s.
function formatSpeed(speed) {
	for (const [scale, prefix] of [[1e12, "T"], [1e9, "G"], [1e6, "M"], [1e3, "k"]]) {
		if (speed >= scale) {
			return `${(speed / scale).toFixed(1)} ${prefix}bit/s`;
		}
	}
	return `${speed.toFixed(0)} bit/s`;
}

// formatSample formats the progress and the average speed of a subtest since
// its measurementStart event. It returns null when it cannot.
function formatSample(ev, start) {
	if (start === undefined || !(ev.elapsed > 0)) {
		return null;
	}
	let count;
	switch (ev.subtest) {
	case "download":
		count = ev.totalBytesRecv - start.totalBytesRecv0;
		break;
	case "upload":
		count = ev.totalBytesSent - start.totalBytesSent0;
		break;
	default:
		return null;
	}
	const elapsed = ev.elapsed / 1e6; // from nanoseconds to milliseconds
	const total = parseTime(start.deadline) - parseTime(start.t0);
	const progress = total > 0 ? Math.min(100 * elapsed / total, 100) : 100;
	return [
		`  ${ev.subtest}: `,
		styled("detail", `${progress.toFixed(0).padStart(3)}%`),
		" ",
		styled("data", formatSpeed(count * 8 / (elapsed / 1000))),
	];
}

// formatPrologue formats the pipeline, the target, and the timeout.
function formatPrologue(ev) {
	const req = ev.request;
	const fields = [req.pipeline, req.addrPort];
	if (req.httpHost) {
		fields.push(`${req.httpScheme}://${req.httpHost}${req.urlPath}`);
	}
	if (req.dnsQueryName) {
		fields.push(req.dnsQueryType, req.dnsQueryName);
	}
	const parts = [styled("header", fields.join(" "))];
	if (ev.deadline && ev.t) {
		const timeout = parseTime(ev.deadline) - parseTime(ev.t);
		parts.push(" ", styled("detail", `(timeout ${formatDuration(timeout)})`));
	}
	return parts;
}

// formatLog formats a log record as the time, the level, the service, the
// message, and the other fields, in their order.
function formatLog({time, level, service, msg, ...others}) {
	const levelText = String(level).padEnd(5);
	const levelStyle = {DEBUG: "detail", WARN: "warning", ERROR: "error"}[level];
	const parts = [
		styled("detail", formatTime(time)),
		" ",
		levelStyle === undefined ? levelText : styled(levelStyle, levelText),
		" ",
		...(service ? [styled("service", service), ": "] : []),
		styled("header", msg),
	];
	for (const [key, value] of Object.entries(others)) {
		if (key === "err" && (value === null || value === "")) {
			continue;
		}
		// The logs contain durations as nanoseconds.
		const isDuration = (key === "duration" || key === "elapsed") && typeof value === "number";
		parts.push(
			" ",
			styled("detail", `${key}=`),
			styled(key === "err" ? "error" : "data",
				isDuration ? formatDuration(value / 1e6) : formatValue(value)),
		);
	}
	return parts;
}

// formatOther formats the warnings and the errors that we do not know, and
// returns null for the other events.
function formatOther(ev) {
	const style = {WARN: "warning", ERROR: "error"}[ev.level];
	if (style === undefined) {
		return null;
	}
	return ["  ", styled(style, `${ev.level} ${ev.msg}${hasError(ev) ? `: ${ev.err}` : ""}`)];
}

// JournalFormatter formats the lines of one journal, in order.
export class JournalFormatter {
	// #starts maps a span ID and a subtest to the measurementStart event.
	#starts = new Map();

	// format formats a line. It returns null when there is nothing to
	// show, or when the line is not a valid event.
	format(line) {
		try {
			const ev = JSON.parse(line);
			if (ev.time) { // only the logs have this field
				return {key: "", parts: formatLog(ev)};
			}
			const parts = this.#formatEvent(ev);
			const key = ev.msg === "gotIOSample" ? `${ev.spanId}/${ev.subtest}` : "";
			return parts === null ? null : {key, parts};
		} catch {
			return null;
		}
	}

	#formatEvent(ev) {
		const key = `${ev.spanId}/${ev.subtest}`;
		switch (ev.msg) {
		// 1. The ndt events.
		case "sondaNdtRunContext":
			return [styled("header", "ndt")];
		case "locateDone":
			if (hasError(ev)) {
				return ["  locate: ", formatResult(ev)];
			}
			return ["  locate: ", styled("data", `${ev.numServers} servers`), " ", formatElapsed(ev)];
		case "tcpDialDone":
			return [`  ${ev.subtest}: connect ${ev.remoteAddr}: `, formatResult(ev), " ", formatElapsed(ev)];
		case "wsUpgradeDone":
			return [`  ${ev.subtest}: websocket upgrade: `, formatResult(ev), " ", formatElapsed(ev)];
		case "measurementStart":
			this.#starts.set(key, ev);
			return null;
		case "gotConnectionInfo":
			return [`  ${ev.subtest}: server `, styled("data", ev.server), ", uuid ", styled("data", ev.uuid)];
		case "gotIOSample":
			return formatSample(ev, this.#starts.get(key));
		case "subtestDone":
			this.#starts.delete(key);
			return [`  ${ev.subtest}: `, hasError(ev) ? formatResult(ev) : styled("ok", "done")];

		// 2. The event that both ndt and ptnop emit. Only ndt has subtests.
		case "tlsHandshakeDone":
			if (ev.subtest) {
				return [
					`  ${ev.subtest}: tls handshake with ${ev.tlsServerName}: `,
					formatResult(ev), " ", formatElapsed(ev),
				];
			}
			return ["  tls handshake: ", formatResult(ev), ...formatALPN(ev), " ", formatElapsed(ev)];

		// 3. The ptnop events.
		case "sondaPtnopRunContext":
			return formatPrologue(ev);
		case "connectDone":
			return [`  connect ${ev.protocol} ${ev.remoteAddr}: `, formatResult(ev), " ", formatElapsed(ev)];
		case "dnsExchangeDone":
			return ["  dns exchange: ", formatResult(ev), " ", formatElapsed(ev)];
		case "stunExchangeDone":
			return ["  stun exchange: ", formatResult(ev), " ", formatElapsed(ev)];
		case "httpRoundTripDone":
			return ["  http round trip: ", formatHTTPResult(ev), " ", formatElapsed(ev)];
		case "httpBodyStreamDone":
			return ["  http body: ", formatResult(ev), " ", formatElapsed(ev)];
		case "sondaDnsRecordsA":
			return formatRecords("A", ev);
		case "sondaDnsRecordsAAAA":
			return formatRecords("AAAA", ev);
		case "sondaDnsRecordsCNAME":
			return formatRecords("CNAME", ev);
		case "stunBindingResult":
			return [
				"  stun reflexive address ",
				styled("data", `${ev.stunReflexiveAddr}:${ev.stunReflexivePort}`),
			];
		case "sondaFailure":
			return ["  ", styled("error", `FAIL ${ev.operation}: ${ev.err ?? ""}`)];

		// 4. Everything else.
		default:
			return formatOther(ev);
		}
	}
}
