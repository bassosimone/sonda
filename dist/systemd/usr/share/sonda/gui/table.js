// SPDX-License-Identifier: GPL-3.0-or-later

// Code that the sections use to show tables.

// button returns a button that calls onClick.
export function button(text, onClick) {
	const elem = document.createElement("button");
	elem.type = "button";
	elem.textContent = text;
	elem.addEventListener("click", onClick);
	return elem;
}

// tableRow returns a table row with a cell for each argument, which is an
// array of texts and elements.
export function tableRow(...cells) {
	const row = document.createElement("tr");
	for (const cell of cells) {
		row.insertCell().append(...cell);
	}
	return row;
}

// replaceRows replaces the rows of tbody, unless they are the same. Thus,
// a refresh without changes does not lose, e.g., the selected text.
//
// The comparison ignores the event listeners: a button must do the same
// thing in equal rows.
export function replaceRows(tbody, rows) {
	const same = tbody.rows.length === rows.length &&
		rows.every((row, idx) => row.isEqualNode(tbody.rows[idx]));
	if (!same) {
		tbody.replaceChildren(...rows);
	}
}
