package main

// fileID identifies the contents of a file, regardless of which hardlink is used.
type fileID struct {
	device, inode uint64
}

// inode tracks the number of hardlinks that remain. Its space is only freed once
// there are none.
type inode struct {
	links uint64
	size  int64
}

// spaceTracker calculates the space that is freed by a series of operations.
// Data that is shared by other means (e.g., existing clones) is not detected.
type spaceTracker struct {
	inodes map[fileID]*inode

	// Negative if additional space is used
	freed int64
}

func (t *spaceTracker) inodeOf(r *fileRecord) *inode {
	if r.inode != nil {
		return r.inode
	}
	id, links, ok := identifyFile(r.FileInfo)
	if !ok {
		r.inode = &inode{links: 1, size: r.Size()}
		return r.inode
	}
	if r.inode, ok = t.inodes[id]; !ok {
		r.inode = &inode{links: links, size: r.Size()}
		if t.inodes == nil {
			t.inodes = map[fileID]*inode{}
		}
		t.inodes[id] = r.inode
	}
	return r.inode
}

// apply records an operation that replaced or removed dup. In the absence of a
// verb, it is treated as if dup were removed.
func (t *spaceTracker) apply(v verb, dup, kept *fileRecord, hardlinked bool) {
	keptInode := t.inodeOf(kept)
	if _, _, ok := identifyFile(dup.FileInfo); !ok && hardlinked && dup.inode == nil {
		// Hardlinks are not counted on this platform
		dup.inode = keptInode
		keptInode.links++
	}

	old := t.inodeOf(dup)
	if old.links > 0 {
		old.links--
		if old.links == 0 {
			t.freed += old.size
		}
	}

	switch v {
	case VerbMakeLinks:
		keptInode.links++
		dup.inode = keptInode
	case VerbClone:
		dup.inode = &inode{links: 1}
	case VerbSplitLinks:
		// dup now has the size of kept, which may differ if contents are ignored
		dup.inode = &inode{links: 1, size: kept.Size()}
		t.freed -= kept.Size()
	}
}
