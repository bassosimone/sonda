//go:build unix

// SPDX-License-Identifier: GPL-3.0-or-later

package diskprom

import (
	"io/fs"
	"syscall"
)

// diskSize returns the allocated space, like du. On Linux, the unit of
// st_blocks is 512 bytes (see inode(7)). POSIX does not define the unit,
// but we assume that the other systems use the same.
func diskSize(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int64(st.Blocks) * 512
	}
	return info.Size()
}
