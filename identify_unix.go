//go:build unix

package main

import (
	"os"
	"syscall"
)

// identifyFile returns the identity of a file and its number of hardlinks. ok is
// false if they are not available.
func identifyFile(info os.FileInfo) (id fileID, links uint64, ok bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, 0, false
	}
	return fileID{device: uint64(st.Dev), inode: uint64(st.Ino)}, uint64(st.Nlink), true
}
