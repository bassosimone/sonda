// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import "time"

// String constants used by ndt7.
const (
	// Subprotocol is the WebSocket subprotocol used by ndt7.
	Subprotocol = "net.measurementlab.ndt.v7"

	// DownloadPath is the path to use in the URL to start the ndt7 download.
	DownloadPath = "/ndt/v7/download"

	// UploadPath is the path to use in the URL to start the ndt7 upload.
	UploadPath = "/ndt/v7/upload"
)

// Minimum and maximum message sizes.
const (
	// MinScaledMessageSize is the minimum scaled message size.
	MinScaledMessageSize = 1 << 10

	// MaxScaledMessageSize is the maximum scaled message size.
	MaxScaledMessageSize = 1 << 20

	// MaxTextMessageSize is the maximum text message size.
	MaxTextMessageSize = 1 << 19
)

// Durations and timeouts.
const (
	// SubtestDuration is the duration of a ndt7 subtest.
	SubtestDuration = 10 * time.Second

	// DialTimeout is the dial timeout for ndt7.
	DialTimeout = 10 * time.Second

	// CloseTimeout is the close timeout for ndt7.
	CloseTimeout = 3 * time.Second

	// AcceptTimeout is the timeout for sending the upgrade response.
	AcceptTimeout = 5 * time.Second
)
