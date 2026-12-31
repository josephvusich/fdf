package main

import (
	"crypto/rand"
	"fmt"
	"io"
	"time"

	"github.com/minio/highwayhash"
)

const ChecksumBlockSize = 16

// 32 bytes of random hash key
var hashKey []byte

func init() {
	hashKey = make([]byte, 32)
	rand.Read(hashKey)

	h, err := highwayhash.New128(hashKey)
	if err != nil {
		panic(err)
	}

	if h.Size() != ChecksumBlockSize {
		panic("unexpected block size")
	}
}

// linkedChecksum is the checksum of a file that has several hardlinks.
type linkedChecksum struct {
	checksum checksum
	modTime  time.Time
}

// reuseChecksum reports whether r has a checksum. If another hardlink of the
// same file was already hashed, and the file was not modified between scanning
// the two, its checksum is used.
func (t *fileTable) reuseChecksum(r *fileRecord) bool {
	if r.HasChecksum {
		return true
	}
	if r.FailedChecksum != nil {
		return false
	}
	id, _, ok := identifyFile(r.FileInfo)
	if !ok {
		return false
	}
	known, ok := t.linkedChecksums[id]
	if !ok || known.checksum.size != r.Size() || !known.modTime.Equal(r.ModTime()) {
		return false
	}
	r.Checksum = known.checksum
	r.HasChecksum = true
	return true
}

func (t *fileTable) Checksum(r *fileRecord) error {
	if t.reuseChecksum(r) {
		return nil
	}

	if r.FailedChecksum != nil {
		return r.FailedChecksum
	}

	t.progress(r.RelPath, false)

	f, err := t.options.OpenFile(r.FilePath)
	if err != nil {
		r.FailedChecksum = err
		t.summary.set(r.entry, stateUnreadable)
		fmt.Printf("%s: %s\n", r.RelPath, err)
		return err
	}
	defer f.Close()

	b, err := hashFunc(f)
	if err != nil {
		r.FailedChecksum = err
		t.summary.set(r.entry, stateUnreadable)
		fmt.Printf("%s: %s\n", r.RelPath, err)
		return err
	}

	r.Checksum.size = r.Size()
	copy(r.Checksum.hash[:], b)
	r.HasChecksum = true
	if id, links, ok := identifyFile(r.FileInfo); ok && links > 1 {
		t.linkedChecksums[id] = linkedChecksum{r.Checksum, r.ModTime()}
	}
	return nil
}

// hashFunc is a variable so that tests can count the files that are hashed.
var hashFunc = hwhChecksum

func hwhChecksum(r io.Reader) ([]byte, error) {
	h, err := highwayhash.New128(hashKey)
	if err != nil {
		return nil, err
	}

	_, err = io.Copy(h, r)
	if err != nil {
		return nil, err
	}

	return h.Sum(nil), nil
}
