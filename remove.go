package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// removeDuplicate deletes dup, provided that kept still exists as a separate
// file once dup is out of the way.
//
// The duplicate is renamed before kept is checked, so if both paths turn out
// to name the same file, kept cannot be opened and the rename is undone.
// Callers must hold Mutex.Destructive so that a signal cannot end the process
// between the rename and the removal.
func removeDuplicate(dup, kept *fileRecord, hardlinked bool) error {
	aside, err := tempName(dup)
	if err != nil {
		return err
	}
	if err = os.Rename(dup.FilePath, aside); err != nil {
		return err
	}

	if err = checkKept(kept, aside, hardlinked); err == nil {
		if err = os.Remove(aside); err == nil {
			return nil
		}
	}

	if restoreErr := restore(aside, dup.FilePath); restoreErr != nil {
		return fmt.Errorf("%w; the file is now at %s: %s", err, aside, restoreErr)
	}
	return err
}

// checkKept returns an error unless kept is still a regular file and, if the
// match was a hardlink, still shares an inode with the file at aside.
func checkKept(kept *fileRecord, aside string, hardlinked bool) error {
	st, err := os.Lstat(kept.FilePath)
	if err != nil {
		return fmt.Errorf("not deleted, kept file is unavailable: %w", err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("not deleted, kept file is no longer a regular file: %s", kept.FilePath)
	}

	// Network filesystems may answer Lstat from a cache, but revalidate on
	// open. Matches that never read content may lack read permission.
	f, err := os.Open(kept.FilePath)
	if err == nil {
		f.Close()
	} else if !errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("not deleted, kept file is unavailable: %w", err)
	}

	if hardlinked {
		asideInfo, err := os.Lstat(aside)
		if err != nil {
			return err
		}
		if !os.SameFile(st, asideInfo) {
			return fmt.Errorf("not deleted, no longer a hardlink of the kept file: %s", kept.FilePath)
		}
	}
	return nil
}

// restore undoes the rename in removeDuplicate without overwriting a file
// that has since been created at the original path.
func restore(aside, original string) error {
	if _, err := os.Lstat(original); err == nil {
		return fmt.Errorf("%s: %w", original, fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(aside, original)
}
