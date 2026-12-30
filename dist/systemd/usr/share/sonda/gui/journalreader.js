// SPDX-License-Identifier: GPL-3.0-or-later

// Reads the lines of the journal (see `docs/design/control.md`).

import {getJournal} from "./api.js";

const newline = 10;

// concat returns the concatenation of two byte arrays.
function concat(a, b) {
	const out = new Uint8Array(a.length + b.length);
	out.set(a);
	out.set(b, a.length);
	return out;
}

// readJournal reads the journal of source (see `getJournal`) from the oldest
// event, and waits for new events. It ends when a job has no more events, and
// throws an Error when a request fails.
//
// It yields `{lines, lost}`, where lines contains the complete nonempty lines,
// possibly none, and lost is the number of bytes that the journal overwrote
// before we could read them.
export async function* readJournal(source) {
	const decoder = new TextDecoder();
	let offset = 0;
	let pending = new Uint8Array(0); // the bytes after the last newline
	let skipping = false; // whether to skip the bytes of a cut line
	for (;;) {
		// 1. Request the bytes at the offset.
		const {start, eof, data} = await getJournal(source, offset);

		// 2. Handle lost bytes. When the offset is zero, we skip the
		// cut line but we do not count: we never had those bytes.
		const lost = offset > 0 ? start - offset : 0;
		if (start > offset) {
			pending = new Uint8Array(0);
			skipping = true;
		}
		offset = start + data.length;

		// 3. Skip the cut line, if any.
		let bytes = concat(pending, data);
		if (skipping) {
			const index = bytes.indexOf(newline);
			skipping = index < 0;
			bytes = skipping ? new Uint8Array(0) : bytes.subarray(index + 1);
		}

		// 4. Return the complete lines. Each run starts with an empty line.
		const end = bytes.lastIndexOf(newline) + 1;
		pending = bytes.subarray(end);
		const text = decoder.decode(bytes.subarray(0, end));
		yield {lines: text.split("\n").filter((line) => line !== ""), lost};
		if (eof) {
			return;
		}
	}
}
