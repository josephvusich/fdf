//go:build !unix

package main

import "os"

// identifyFile is not supported on this platform.
func identifyFile(info os.FileInfo) (id fileID, links uint64, ok bool) {
	return fileID{}, 0, false
}
