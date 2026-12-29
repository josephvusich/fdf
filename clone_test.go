// +build !no_clone

package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScanner_Clone(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		scanner.options.clone = true
		scanner.options.Recursive = true
		scanner.options.MatchMode = matchContent

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(7), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(33), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(15), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(40), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(15), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(40), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		validate(l)
	})
}
