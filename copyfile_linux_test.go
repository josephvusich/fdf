package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSendAll(t *testing.T) {
	type result struct {
		n   int64
		err error
	}
	cases := []struct {
		name      string
		size      int64
		results   []result
		expect    []int64 // requested counts
		expectErr error
	}{
		{"empty", 0, nil, nil, nil},
		{"one call", 10, []result{{10, nil}}, []int64{10}, nil},
		{"short transfers", 10, []result{{4, nil}, {5, nil}, {1, nil}}, []int64{10, 6, 1}, nil},
		{"larger than one call", 2*maxSend + 1, []result{{maxSend, nil}, {maxSend, nil}, {1, nil}}, []int64{maxSend, maxSend, 1}, nil},
		{"interrupted", 10, []result{{0, syscall.EINTR}, {4, nil}, {0, syscall.EINTR}, {6, nil}}, []int64{10, 10, 6, 6}, nil},
		{"source ends early", 10, []result{{4, nil}, {0, nil}}, []int64{10, 6}, io.ErrUnexpectedEOF},
		{"disk full", 10, []result{{4, nil}, {0, syscall.ENOSPC}}, []int64{10, 6}, syscall.ENOSPC},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var counts []int64
			err := sendAll(c.size, func(count int64) (int64, error) {
				counts = append(counts, count)
				r := c.results[len(counts)-1]
				return r.n, r.err
			})
			require.ErrorIs(t, err, c.expectErr)
			require.Equal(t, c.expect, counts)
		})
	}
}

func TestCopyFile(t *testing.T) {
	assert := require.New(t)
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	for _, size := range []int{0, 1, 3<<20 + 7} {
		data := bytes.Repeat([]byte("fdf!"), size/4+1)[:size]
		assert.NoError(os.WriteFile(src, data, 0644))
		assert.NoError(copyFile(src, dst))
		copied, err := os.ReadFile(dst)
		assert.NoError(err)
		assert.True(bytes.Equal(data, copied), "%d bytes", size)
	}
}
