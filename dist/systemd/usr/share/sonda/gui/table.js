// SPDX-License-Identifier: GPL-3.0-or-later

// Code that the sections use to show tables.

// tableRow returns a table row with a cell for each text.
export function tableRow(...texts) {
	const row = document.createElement("tr");
	for (const text of texts) {
		row.insertCell().textContent = text;
	}
	return row;
}

// replaceRows replaces the rows of tbody, unless they are the same. Thus,
// a refresh without changes does not lose, e.g., the selected text.
export function replaceRows(tbody, rows) {
	const same = tbody.rows.length === rows.length &&
		rows.every((row, idx) => row.isEqualNode(tbody.rows[idx]));
	if (!same) {
		tbody.replaceChildren(...rows);
	}
}
