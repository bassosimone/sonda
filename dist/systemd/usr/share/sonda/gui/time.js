// SPDX-License-Identifier: GPL-3.0-or-later

// Code that the sections use to show times.

// pad formats a number using at least two digits.
function pad(value) {
	return String(value).padStart(2, "0");
}

// formatTime formats a Date as `YYYY-MM-DD hh:mm:ss`, in local time. We do
// not use toLocaleString, whose format depends on the language.
export function formatTime(date) {
	const day = [date.getFullYear(), pad(date.getMonth() + 1), pad(date.getDate())];
	const time = [pad(date.getHours()), pad(date.getMinutes()), pad(date.getSeconds())];
	return `${day.join("-")} ${time.join(":")}`;
}

// formatOptionalTime formats an RFC 3339 time, which is undefined when
// there is none.
export function formatOptionalTime(value) {
	return value === undefined ? "-" : formatTime(new Date(value));
}
