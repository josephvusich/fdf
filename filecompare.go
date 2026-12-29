package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func areHardlinked(r1, r2 *fileRecord) bool {
	if os.SameFile(r1.FileInfo, r2.FileInfo) {
		r1.everMatchedContent = true
		r2.everMatchedContent = true
		return true
	}
	return false
}

// listNames returns the names in a directory. It is a variable so that tests
// can simulate a case-insensitive filesystem.
var listNames = func(dir string) ([]string, error) {
	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.Readdirnames(-1)
}

// sameDirEntry reports whether two records are one directory entry reached by
// two paths (e.g., through a symlinked parent or a bind mount), as opposed to
// two hardlinks. Deleting either record of such a pair deletes the file, so
// errors are reported as true.
func sameDirEntry(r1, r2 *fileRecord) bool {
	if r1.FilePath == r2.FilePath {
		return true
	}
	if !os.SameFile(r1.FileInfo, r2.FileInfo) {
		return false
	}

	dir1, dir2 := filepath.Dir(r1.FilePath), filepath.Dir(r2.FilePath)
	if dir1 != dir2 {
		st1, err := os.Stat(dir1)
		if err != nil {
			return true
		}
		st2, err := os.Stat(dir2)
		if err != nil {
			return true
		}
		if !os.SameFile(st1, st2) {
			return false
		}
	}

	name1, name2 := filepath.Base(r1.FilePath), filepath.Base(r2.FilePath)
	if name1 == name2 {
		return true
	}
	if !strings.EqualFold(name1, name2) {
		return false
	}

	// The names differ only by case, which is two entries on a case-sensitive
	// filesystem and one entry otherwise.
	names, err := listNames(dir1)
	if err != nil {
		return true
	}
	found1, found2 := false, false
	for _, n := range names {
		found1 = found1 || n == name1
		found2 = found2 || n == name2
	}
	return !found1 || !found2
}

func equalFiles(r1, r2 *fileRecord, o *options) bool {
	f1, err := o.OpenFile(r1.FilePath)
	if err != nil {
		return false
	}
	defer f1.Close()

	f2, err := o.OpenFile(r2.FilePath)
	if err != nil {
		return false
	}
	defer f2.Close()

	if equalReaders(f1, f2) {
		r1.everMatchedContent = true
		r2.everMatchedContent = true
		return true
	}
	return false
}

func equalReaders(f1, f2 io.Reader) bool {
	buf1 := make([]byte, 0xFFFFF)
	buf2 := make([]byte, 0xFFFFF)

	for {
		n1, err1 := f1.Read(buf1)
		n2, err2 := f2.Read(buf2)

		// io.Reader allows Read to return n > 0 alongside io.EOF. Neither
		// *os.File nor bufio.Reader (in the buffered path used here) emits
		// that pattern with the current reader chain, but compare the
		// trailing data anyway to stay correct under any future change.
		if err1 == io.EOF && err2 == io.EOF {
			return n1 == n2 && bytes.Equal(buf1[:n1], buf2[:n2])
		}

		if err1 != nil || err2 != nil {
			panic("unexpected read error")
		}

		if n1 != n2 {
			panic("unexpected read mismatch")
		}

		if !bytes.Equal(buf1[:n1], buf2[:n2]) {
			return false
		}
	}
}
