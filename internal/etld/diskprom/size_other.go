//go:build !unix

// SPDX-License-Identifier: GPL-3.0-or-later

package diskprom

import "io/fs"

// diskSize returns the file size, since we do not know the allocated space.
func diskSize(info fs.FileInfo) int64 {
	return info.Size()
}
