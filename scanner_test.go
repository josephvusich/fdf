package main

import (
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/josephvusich/go-matchers"
	"github.com/josephvusich/go-matchers/glob"
	"github.com/mattn/go-zglob"
	"github.com/stretchr/testify/require"
)

func TestScanner_SelectAndSwap(t *testing.T) {
	assert := require.New(t)

	s := newScanner()
	s.options.Protect = matchers.RuleSet{}
	m, err := glob.NewMatcher("/foo_001")
	assert.NoError(err)
	m2, err := glob.NewMatcher("/foo")
	assert.NoError(err)
	s.options.Protect.Add(m, true)
	s.options.MustKeep.Add(m2, true)

	current := newFileRecord("/foo", nil, "foo", "")
	match := newFileRecord("/foo_001", nil, "foo_001", "")

	swapMatch, err := s.selectAndSwap(current, match, matchCopyName)
	assert.ErrorIs(err, fileIsSkipped)

	s.options.MustKeep = matchers.RuleSet{DefaultInclude: true}
	current.satisfiesKept = nil
	match.satisfiesKept = nil

	swapMatch, err = s.selectAndSwap(current, match, matchCopyName)
	assert.NoError(err)
	assert.False(swapMatch)

	s.options.Protect = matchers.RuleSet{}
	current.protect = nil
	match.protect = nil

	swapMatch, err = s.selectAndSwap(current, match, matchContent)
	assert.NoError(err)
	assert.True(swapMatch)

	current.protect = nil
	current.satisfiesKept = nil
	match.protect = nil
	match.satisfiesKept = nil
	s.options.MustKeep.Add(m, true)

	swapMatch, err = s.selectAndSwap(current, match, matchContent)
	assert.NoError(err)
	assert.False(swapMatch)
}

func TestScanner_SelectAndSwapMustKeep(t *testing.T) {
	assert := require.New(t)

	s := newScanner()
	s.options.Protect = matchers.RuleSet{}
	m, err := glob.NewMatcher("/foo_001")
	assert.NoError(err)
	s.options.Protect.Add(m, true)

	current := newFileRecord("/foo", nil, "foo", "")
	match := newFileRecord("/foo_001", nil, "foo_001", "")

	swapMatch, err := s.selectAndSwap(current, match, matchCopyName)
	assert.NoError(err)
	assert.False(swapMatch)

	s.options.Protect = matchers.RuleSet{}
	current.protect = nil
	match.protect = nil

	swapMatch, err = s.selectAndSwap(current, match, matchContent)
	assert.NoError(err)
	assert.True(swapMatch)
}

func TestScanner_NoVerb(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		scanner.options.MatchMode = matchContent
		scanner.options.Recursive = true
		scanner.options.minSize = 1

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(16), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(4), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(25), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(12), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(48), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(0), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(0), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(6), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		validate(l)
	})
}

func TestScanner_LinkUnlink(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		// Phase 1: Hardlink
		scanner := newScanner()
		scanner.options.makeLinks = true
		scanner.options.Recursive = true
		scanner.options.MatchMode = matchContent

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(7), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(33), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(15), totalsOf(scanner).Links.count)
		assert.Equal(uint64(40), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(15), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(40), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		validate(l)

		// Validate hardlink behavior
		func() {
			f, err := os.OpenFile(filepath.Join(l.dirs[0], "bar"), os.O_WRONLY, 0666)
			assert.NoError(err)
			defer f.Close()
			_, err = f.Seek(0, io.SeekStart)
			assert.NoError(err)
			assert.NoError(f.Truncate(0))
			_, err = f.WriteString("hello world")
			assert.NoError(err)
			l.content["bar"] = "hello world"
			l.content["bar2"] = "hello world"
			l.content["bar3"] = "hello world"
		}()
		validate(l)

		// Phase 2: Copy
		scanner = newScanner()
		scanner.options.splitLinks = true
		scanner.options.Recursive = true
		scanner.options.MatchMode = matchContent

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(115), totalsOf(scanner).Files.size)
		assert.Equal(uint64(7), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(40), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(15), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(75), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(15), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(75), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		validate(l)

		// Validate hardlink split
		for i := 0; i < len(l.dirs); i++ {
			func(i int) {
				f, err := os.OpenFile(filepath.Join(l.dirs[i], "bar"), os.O_WRONLY, 0666)
				assert.NoError(err)
				defer f.Close()
				_, err = f.Seek(0, io.SeekStart)
				assert.NoError(err)
				assert.NoError(f.Truncate(0))
				_, err = f.WriteString("goodbye world")
				assert.NoError(err)
			}(i)
		}
		l.content["bar"] = "goodbye world"
		validate(l)
	})
}

func TestScanner_Timestamps(t *testing.T) {
	assert := require.New(t)

	now := time.Now()
	newTs := now.Add(time.Hour)
	oldTs := now.Add(-time.Hour)

	testTimestamps := func(aTime, bTime time.Time, mode string, expectA bool) {
		l := &testLayout{
			dirs: []string{
				"./d",
			},
			content: map[string]string{
				"a": "foobar",
				"b": "foobar",
			},
			diffContent: nil,
			diffSize:    nil,
		}

		setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
			scanner := newScanner()
			assert.Empty(scanner.options.ParseArgs([]string{`fdf`, `-rdv`, `--timestamps`, mode}))

			assert.NoError(os.Chtimes("d/a", aTime, aTime))
			assert.NoError(os.Chtimes("d/b", bTime, bTime))

			assert.NoError(scanner.Scan())
			l.contentOverride = true
			l.content = map[string]string{}
			if expectA {
				l.content["d/a"] = "foobar"
			} else {
				l.content["d/b"] = "foobar"
			}
			validate(l)
		})
	}

	testTimestamps(newTs, oldTs, "prefer-newer", true)
	testTimestamps(newTs, oldTs, "prefer-older", false)
	testTimestamps(oldTs, newTs, "prefer-newer", false)
	testTimestamps(oldTs, newTs, "prefer-older", true)
}

func TestScanner_Delete(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		scanner.options.deleteDupes = true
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
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(15), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(40), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.contentOverride = true
		l.content = map[string]string{
			"a/bar":         "bar\n",
			"a/diffContent": "fizz\n",
			"a/diffSize":    "foobar\n",
			"a/empty":       "",
			"a/foo":         "foo\n",
			"b/diffContent": "buzz\n",
			"b/diffSize":    "foobar2\n",
		}
		validate(l)
	})
}

func TestScanner_DeleteProtect(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		assert.Empty(scanner.options.ParseArgs([]string{`fdf`, `-rd`, `--protect`, `./b/**/*`, `-m`, `content`, `-z`, `0`, `--timestamps=ignore`}))
		assert.True(scanner.options.deleteDupes)
		assert.True(scanner.options.Recursive)
		assert.Equal(matchContent, scanner.options.MatchMode)

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(13), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(49), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(9), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(24), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.contentOverride = true
		l.content = map[string]string{
			"a/diffContent": "fizz\n",
			"a/diffSize":    "foobar\n",
			"b/bar":         "bar\n",
			"b/bar2":        "bar\n",
			"b/bar3":        "bar\n",
			"b/empty":       "",
			"b/empty2":      "",
			"b/empty3":      "",
			"b/foo":         "foo\n",
			"b/foo2":        "foo\n",
			"b/foo3":        "foo\n",
			"b/diffContent": "buzz\n",
			"b/diffSize":    "foobar2\n",
		}
		validate(l)
	})
}

func TestScanner_NameSize(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		// Phase 1: Hardlink
		scanner := newScanner()
		scanner.options.MatchMode = matchName | matchSize
		scanner.options.makeLinks = true
		scanner.options.Recursive = true

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(12), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(44), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(10), totalsOf(scanner).Links.count)
		assert.Equal(uint64(29), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(10), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(29), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.diffContent[1] = l.diffContent[0]
		validate(l)
	})
}

func TestScanner_NameContent(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		// Phase 1: Hardlink
		scanner := newScanner()
		scanner.options.MatchMode = matchName | matchContent
		scanner.options.makeLinks = true
		scanner.options.Recursive = true

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(13), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(49), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(9), totalsOf(scanner).Links.count)
		assert.Equal(uint64(24), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(9), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(24), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		validate(l)
	})
}

func TestScanner_CopyNameContent(t *testing.T) {
	assert := require.New(t)

	l := &testLayout{
		dirs: []string{
			"./a",
			"./b",
		},
		content: map[string]string{
			"bar":         "bar\n",
			"Copy of bar": "bar\n",
			"bar (1)":     "bar\n",
			"bar-01":      "bar\n",
			"foo":         "bar\n",
			"bar.foo":     "bar\n",
		},
		diffContent: []string{
			"fizz\n",
			"buzz\n",
		},
		diffSize: []string{
			"foobar\n",
			"foobar2\n",
		},
	}

	setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		scanner.options.MatchMode = matchCopyName | matchContent
		scanner.options.makeLinks = true
		scanner.options.Recursive = true

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(16), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(7), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(37), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(9), totalsOf(scanner).Links.count)
		assert.Equal(uint64(36), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(9), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(36), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		validate(l)
	})
}

func TestScanner_NameSuffix(t *testing.T) {
	assert := require.New(t)

	l := &testLayout{
		dirs: []string{
			"./a",
			"./b",
		},
		content: map[string]string{
			"bar":         "bar\n",
			"Copy of bar": "bar\n",
			"bar (1)":     "bar\n",
			"bar-01":      "bar\n",
			"foo":         "bar\n",
			"bar.foo":     "bar\n",
		},
		diffContent: []string{
			"fizz\n",
			"buzz\n",
		},
		diffSize: []string{
			"foobar\n",
			"foobar2\n",
		},
	}

	setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		scanner.options.MatchMode = matchNameSuffix | matchContent
		scanner.options.deleteDupes = true
		scanner.options.Recursive = true

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(16), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(8), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(41), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(8), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(32), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.contentOverride = true
		l.content = map[string]string{
			"a/bar":         "bar\n",
			"a/bar (1)":     "bar\n",
			"a/bar.foo":     "bar\n",
			"a/bar-01":      "bar\n",
			"a/diffContent": "fizz\n",
			"a/diffSize":    "foobar\n",
			"b/diffContent": "buzz\n",
			"b/diffSize":    "foobar2\n",
		}
		validate(l)
	})
}

func TestScanner_NameOnly(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		// Phase 1: Hardlink
		scanner := newScanner()
		scanner.options.MatchMode = matchName
		scanner.options.makeLinks = true
		scanner.options.Recursive = true

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(11), totalsOf(scanner).Unique.count)
		// this might change by one if the other file is found first
		assert.Equal(uint64(36), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(11), totalsOf(scanner).Links.count)
		assert.Equal(uint64(37), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(11), totalsOf(scanner).Processed.count)
		// this will be one larger than Unique size because b/diffSize becomes smaller
		assert.Equal(uint64(37), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.diffContent[1] = l.diffContent[0]
		l.diffSize[1] = l.diffSize[0]
		validate(l)
	})
}

func TestScanner_SizeOnly(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		// Phase 1: Hardlink
		scanner := newScanner()
		scanner.options.MatchMode = matchSize
		scanner.options.makeLinks = true
		scanner.options.Recursive = true

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(22), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(5), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(24), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(17), totalsOf(scanner).Links.count)
		assert.Equal(uint64(49), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(17), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(49), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.content["foo"] = l.content["bar"]
		l.content["foo2"] = l.content["bar"]
		l.content["foo3"] = l.content["bar"]
		l.diffContent[1] = l.diffContent[0]
		validate(l)
	})
}

func TestScanner_SkipHeader(t *testing.T) {
	assert := require.New(t)
	setupTest(assert, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		scanner.options.MatchMode = matchContent
		scanner.options.makeLinks = true
		scanner.options.Recursive = true
		scanner.options.SkipHeader = 3

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(16), totalsOf(scanner).Files.count)
		assert.Equal(uint64(73), totalsOf(scanner).Files.size)
		assert.Equal(uint64(4), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(24), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(12), totalsOf(scanner).Links.count)
		assert.Equal(uint64(49), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(12), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(49), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(6), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.content["foo"] = l.content["bar"]
		l.content["foo2"] = l.content["bar"]
		l.content["foo3"] = l.content["bar"]
		l.diffContent[1] = l.diffContent[0]
		validate(l)
	})
}

func TestScanner_Parent(t *testing.T) {
	assert := require.New(t)
	l := &testLayout{
		dirs: []string{
			"./foo/a",
			"./foo/b",
			"./bar/a",
			"./bar/b",
		},
		content: map[string]string{
			"fizz1": "fizz",
			"fizz2": "fizz",
			"buzz":  "buzz",
		},
		diffContent: nil,
		diffSize:    nil,
	}
	setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		assert.Empty(scanner.options.ParseArgs([]string{`fdf`, `-rd`, `-m`, `content+parent`, `-z`, `0`, `--timestamps=ignore`}))
		assert.True(scanner.options.deleteDupes)
		assert.True(scanner.options.Recursive)
		assert.Equal(matchContent|matchParent, scanner.options.MatchMode)

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(12), totalsOf(scanner).Files.count)
		assert.Equal(uint64(48), totalsOf(scanner).Files.size)
		assert.Equal(uint64(4), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(16), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(8), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(32), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.contentOverride = true
		l.content = map[string]string{
			"bar/a/fizz1": "fizz",
			"bar/a/buzz":  "buzz",
			"bar/b/fizz1": "fizz",
			"bar/b/buzz":  "buzz",
		}
		validate(l)
	})
}

func TestScanner_Path(t *testing.T) {
	assert := require.New(t)
	l := &testLayout{
		dirs: []string{
			"./foo/a",
			"./foo/b",
			"./bar/a",
			"./bar/b",
		},
		content: map[string]string{
			"fizz1": "fizz",
			"fizz2": "fizz",
			"buzz":  "buzz",
		},
		diffContent: nil,
		diffSize:    nil,
	}
	setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		assert.Empty(scanner.options.ParseArgs([]string{`fdf`, `-rd`, `-m`, `path+content`, `-z`, `0`, `--timestamps=ignore`}))
		assert.True(scanner.options.deleteDupes)
		assert.True(scanner.options.Recursive)
		assert.Equal(matchContent|matchParent|matchPathSuffix, scanner.options.MatchMode)

		assert.NoError(scanner.Scan())
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(12), totalsOf(scanner).Files.count)
		assert.Equal(uint64(48), totalsOf(scanner).Files.size)
		assert.Equal(uint64(8), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(32), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(4), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(16), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.contentOverride = true
		l.content = map[string]string{
			"foo/a/fizz1": "fizz",
			"foo/a/buzz":  "buzz",
			"foo/b/fizz1": "fizz",
			"foo/b/buzz":  "buzz",
			"bar/a/fizz1": "fizz",
			"bar/a/buzz":  "buzz",
			"bar/b/fizz1": "fizz",
			"bar/b/buzz":  "buzz",
		}
		validate(l)
	})
}

func TestScanner_PathSuffix(t *testing.T) {
	assert := require.New(t)
	l := &testLayout{
		dirs: []string{
			"./foo/a",
			"./foo/b",
			"./bar/a",
			"./bar/b",
		},
		content: map[string]string{
			"fizz1": "fizz",
			"fizz2": "fizz",
			"buzz":  "buzz",
		},
		diffContent: nil,
		diffSize:    nil,
	}
	setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
		scanner := newScanner()
		assert.Empty(scanner.options.ParseArgs([]string{`fdf`, `-rd`, `-m`, `relpath+content`, `-z`, `0`, `--timestamps=ignore`}))
		assert.True(scanner.options.deleteDupes)
		assert.True(scanner.options.Recursive)
		assert.Equal(matchContent|matchParent|matchPathSuffix, scanner.options.MatchMode)

		assert.NoError(scanner.Scan("./foo", "./bar"))
		fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
		assert.Equal(uint64(12), totalsOf(scanner).Files.count)
		assert.Equal(uint64(48), totalsOf(scanner).Files.size)
		assert.Equal(uint64(4), totalsOf(scanner).Unique.count)
		assert.Equal(uint64(16), totalsOf(scanner).Unique.size)
		assert.Equal(uint64(0), totalsOf(scanner).Links.count)
		assert.Equal(uint64(0), totalsOf(scanner).Links.size)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.count)
		assert.Equal(uint64(0), totalsOf(scanner).Cloned.size)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		assert.Equal(uint64(0), totalsOf(scanner).Dupes.size)
		assert.Equal(uint64(8), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(32), totalsOf(scanner).Processed.size)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.count)
		assert.Equal(uint64(0), totalsOf(scanner).Skipped.size)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.size)
		l.contentOverride = true
		l.content = map[string]string{
			"foo/a/fizz1": "fizz",
			"foo/a/buzz":  "buzz",
			"foo/b/fizz1": "fizz",
			"foo/b/buzz":  "buzz",
		}
		validate(l)
	})
}

type testLayout struct {
	dirs []string

	// Duplicated per dirList[n]
	content map[string]string

	// Used for certain cases, such as delete, that need to override the default layout
	// If this is set, content keys are relative paths and all other fields are ignored
	contentOverride bool

	// dirList[n]/different == different[n]
	diffContent []string

	// dirList[n]/diffsize == diffsize[n]
	diffSize []string
}

func setupTest(assert *require.Assertions, f func(l *testLayout, validate func(*testLayout))) {
	l := &testLayout{
		dirs: []string{
			"./a",
			"./b",
		},
		content: map[string]string{
			"bar":    "bar\n",
			"bar2":   "bar\n",
			"bar3":   "bar\n",
			"foo":    "foo\n",
			"foo2":   "foo\n",
			"foo3":   "foo\n",
			"empty":  "",
			"empty2": "",
			"empty3": "",
		},
		diffContent: []string{
			"fizz\n",
			"buzz\n",
		},
		diffSize: []string{
			"foobar\n",
			"foobar2\n",
		},
	}
	setupTestLayout(assert, l, f)
}

func setupTestLayout(assert *require.Assertions, l *testLayout, f func(l *testLayout, validate func(*testLayout))) {
	dir, err := ioutil.TempDir("", "fdftest")
	assert.NoError(err)
	defer os.RemoveAll(dir)
	previous, err := os.Getwd()
	assert.NoError(err)
	assert.NoError(os.Chdir(dir))
	defer os.Chdir(previous)

	for i, d := range l.dirs {
		assert.NoError(os.MkdirAll(d, 0777))
		for f, c := range l.content {
			assert.NoError(ioutil.WriteFile(filepath.Join(d, fmt.Sprintf("%s", f)), []byte(c), 0666))
		}
		if len(l.diffContent) != 0 {
			assert.NoError(ioutil.WriteFile(filepath.Join(d, "diffContent"), []byte(l.diffContent[i]), 0666))
		}
		if len(l.diffSize) != 0 {
			assert.NoError(ioutil.WriteFile(filepath.Join(d, "diffSize"), []byte(l.diffSize[i]), 0666))
		}
	}

	f(l, func(l *testLayout) {
		glob, err := zglob.Glob("./**/*")
		var g []string
		for _, x := range glob {
			st, err := os.Stat(x)
			assert.NoError(err)
			if !st.IsDir() {
				g = append(g, x)
			}
		}
		assert.NoError(err)

		if l.contentOverride {
			assert.Len(g, len(l.content), "wrong number of files")

			for f, c := range l.content {
				b, err := ioutil.ReadFile(f)
				assert.NoError(err)
				assert.Equalf(c, string(b), "%s", f)
			}
		} else {
			assert.Len(g, (len(l.dirs)*len(l.content))+len(l.diffContent)+len(l.diffSize))

			for i, d := range l.dirs {
				for f, c := range l.content {
					b, err := ioutil.ReadFile(filepath.Join(d, f))
					assert.NoError(err)
					assert.Equalf(c, string(b), "%s", f)
				}
				if len(l.diffContent) != 0 {
					b, err := ioutil.ReadFile(filepath.Join(d, "diffContent"))
					assert.NoError(err)
					assert.Equal(l.diffContent[i], string(b))
				}
				if len(l.diffSize) != 0 {
					b, err := ioutil.ReadFile(filepath.Join(d, "diffSize"))
					assert.NoError(err)
					assert.Equal(l.diffSize[i], string(b))
				}
			}
		}
	})
}

func TestScanner_Symlinks(t *testing.T) {
	t.Run("file symlinks are ignored", func(t *testing.T) {
		assert := require.New(t)
		l := &testLayout{
			dirs: []string{"./a"},
			content: map[string]string{
				"foo": "foo\n",
			},
		}
		setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
			target, err := filepath.Abs(filepath.Join(".", "a", "foo"))
			assert.NoError(err)
			assert.NoError(os.Symlink(target, filepath.Join(".", "a", "link")))

			scanner := newScanner()
			scanner.options.MatchMode = matchContent
			scanner.options.Recursive = true

			assert.NoError(scanner.Scan())
			assert.Equal(uint64(1), totalsOf(scanner).Files.count)
			assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		})
	})

	t.Run("directory symlinks are not traversed", func(t *testing.T) {
		assert := require.New(t)
		l := &testLayout{
			dirs: []string{"./a"},
			content: map[string]string{
				"foo": "foo\n",
			},
		}
		setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
			target, err := filepath.Abs(filepath.Join(".", "a"))
			assert.NoError(err)
			assert.NoError(os.Symlink(target, filepath.Join(".", "b")))

			scanner := newScanner()
			scanner.options.MatchMode = matchContent
			scanner.options.Recursive = true

			assert.NoError(scanner.Scan())
			assert.Equal(uint64(1), totalsOf(scanner).Files.count)
			assert.Equal(uint64(0), totalsOf(scanner).Dupes.count)
		})
	})

	t.Run("delete ignores symlinks", func(t *testing.T) {
		assert := require.New(t)
		l := &testLayout{
			dirs: []string{"./a", "./b"},
			content: map[string]string{
				"foo": "foo\n",
			},
		}
		setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
			target, err := filepath.Abs(filepath.Join(".", "a", "foo"))
			assert.NoError(err)
			linkPath := filepath.Join(".", "a", "link")
			assert.NoError(os.Symlink(target, linkPath))

			scanner := newScanner()
			scanner.options.deleteDupes = true
			scanner.options.MatchMode = matchContent
			scanner.options.Recursive = true

			assert.NoError(scanner.Scan())
			assert.Equal(uint64(2), totalsOf(scanner).Files.count)
			assert.Equal(uint64(1), totalsOf(scanner).Processed.count)

			// Symlink still exists
			linfo, err := os.Lstat(linkPath)
			assert.NoError(err)
			assert.NotZero(linfo.Mode() & os.ModeSymlink)
		})
	})

	t.Run("hardlink ignores symlinks", func(t *testing.T) {
		assert := require.New(t)
		l := &testLayout{
			dirs: []string{"./a", "./b"},
			content: map[string]string{
				"foo": "foo\n",
			},
		}
		setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
			target, err := filepath.Abs(filepath.Join(".", "a", "foo"))
			assert.NoError(err)
			linkPath := filepath.Join(".", "a", "link")
			assert.NoError(os.Symlink(target, linkPath))

			scanner := newScanner()
			scanner.options.makeLinks = true
			scanner.options.MatchMode = matchContent
			scanner.options.Recursive = true

			assert.NoError(scanner.Scan())
			assert.Equal(uint64(2), totalsOf(scanner).Files.count)
			assert.Equal(uint64(1), totalsOf(scanner).Processed.count)

			// Symlink still exists and is still a symlink
			linfo, err := os.Lstat(linkPath)
			assert.NoError(err)
			assert.NotZero(linfo.Mode() & os.ModeSymlink)

			// Real files are now hardlinked
			aInfo, err := os.Stat(filepath.Join(".", "a", "foo"))
			assert.NoError(err)
			bInfo, err := os.Stat(filepath.Join(".", "b", "foo"))
			assert.NoError(err)
			assert.True(os.SameFile(aInfo, bInfo))
		})
	})
}

func TestScanner_Hidden(t *testing.T) {
	assert := require.New(t)
	l := &testLayout{
		dirs: []string{
			"./a/.foo",
			"./a/bar",
		},
		content: map[string]string{
			"x": "dup\n",
		},
	}
	setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
		cases := []struct {
			name          string
			includeHidden bool
			dsStore       bool
			dirs          []string
			files, dupes  uint64
			hidden        uint64
		}{
			{"default skips hidden dir", false, false, []string{"./a"}, 1, 0, 1},
			{"--include-hidden scans hidden dir", true, false, []string{"./a"}, 2, 2, 0},
			{"explicit hidden root always scanned", false, false, []string{"./a/.foo", "./a/bar"}, 2, 2, 0},
			{"silentSkip names not counted as hidden", false, true, []string{"./a"}, 1, 0, 1},
			{"--include-hidden still skips silentSkip names", true, true, []string{"./a"}, 2, 2, 0},
		}

		for _, c := range cases {
			if c.dsStore {
				assert.NoError(ioutil.WriteFile(filepath.Join("a", "bar", ".DS_Store"), []byte("dup\n"), 0666))
			} else {
				assert.NoError(os.RemoveAll(filepath.Join("a", "bar", ".DS_Store")))
			}

			scanner := newScanner()
			scanner.options.MatchMode = matchContent
			scanner.options.Recursive = true
			scanner.options.IncludeHidden = c.includeHidden
			scanner.options.minSize = 1

			assert.NoError(scanner.Scan(c.dirs...))
			fmt.Println(scanner.summary.Format(&scanner.options, false, nil))
			assert.Equal(c.files, totalsOf(scanner).Files.count, c.name)
			assert.Equal(c.dupes, totalsOf(scanner).Dupes.count, c.name)
			assert.Equal(c.hidden, totalsOf(scanner).Hidden.count, c.name)
			assert.Equal(uint64(0), totalsOf(scanner).Errors.count, c.name)
		}

		assert.NoError(os.RemoveAll(filepath.Join("a", "bar", ".DS_Store")))
		l.contentOverride = true
		l.content = map[string]string{
			"a/.foo/x": "dup\n",
			"a/bar/x":  "dup\n",
		}
		validate(l)
	})
}

// Files that differ, but not in any byte that would be compared.
func TestScanner_SkipWindow(t *testing.T) {
	cases := []struct {
		name            string
		a, b            string
		header, footer  int64
		expectProcessed uint64
	}{
		{"header only, at the limit", "AAAAA", "BBBBB", 5, 0, 0},
		{"footer only, at the limit", "AAAAA", "BBBBB", 0, 5, 0},
		{"footer larger than the file", "AAAAA", "BBBBB", 0, 100, 0},
		{"header and footer, at the limit", "AAAAABBBBB", "CCCCCDDDDD", 5, 5, 0},
		{"header and footer, overlapping", "AAAAABBB", "CCCCCDDD", 5, 5, 0},
		{"one byte left, equal", "AAAAAxBBBBB", "CCCCCxDDDDD", 5, 5, 1},
		{"one byte left, different", "AAAAAxBBBBB", "CCCCCyDDDDD", 5, 5, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert := require.New(t)
			setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
				assert.NoError(os.WriteFile("a", []byte(c.a), 0644))
				assert.NoError(os.WriteFile("b", []byte(c.b), 0644))

				scanner := newScanner()
				assert.NoError(scanner.Scan(scanner.options.ParseArgs([]string{"fdf", "--delete",
					"--skip-header", fmt.Sprint(c.header), "--skip-footer", fmt.Sprint(c.footer)})...))
				assert.Equal(c.expectProcessed, totalsOf(scanner).Processed.count)
				assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
				assert.Len(dirNames(assert, "."), 2-int(c.expectProcessed))
			})
		})
	}
}

func TestScanner_IncompleteCopy(t *testing.T) {
	assert := require.New(t)
	defer func(orig func(src, dst string) error) { copyFunc = orig }(copyFunc)
	copyFunc = func(src, dst string) error { return os.WriteFile(dst, []byte("da"), 0644) }

	setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
		assert.NoError(os.WriteFile("a", []byte("data"), 0644))
		assert.NoError(os.Link("a", "b"))

		scanner := newScanner()
		assert.NoError(scanner.Scan(scanner.options.ParseArgs([]string{"fdf", "--copy"})...))
		assert.Equal(uint64(0), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(1), totalsOf(scanner).Errors.count)
		assert.Equal([]string{"a", "b"}, dirNames(assert, "."))
		for _, name := range []string{"a", "b"} {
			b, err := os.ReadFile(name)
			assert.NoError(err)
			assert.Equal("data", string(b))
		}
	})
}

// scanFiles writes files, runs fdf on them, and returns the paths that remain.
func scanFiles(assert *require.Assertions, files map[string]string, links map[string]string, runs int, args ...string) (remaining []string, last *scanner) {
	for path, content := range files {
		assert.NoError(os.MkdirAll(filepath.Dir(path), 0755))
		assert.NoError(os.WriteFile(path, []byte(content), 0644))
	}
	for path, target := range links {
		assert.NoError(os.MkdirAll(filepath.Dir(path), 0755))
		assert.NoError(os.Link(target, path))
	}
	for i := 0; i < runs; i++ {
		last = newScanner()
		assert.NoError(last.Scan(last.options.ParseArgs(append([]string{"fdf", "-r"}, args...))...))
		assert.Equal(uint64(0), totalsOf(last).Errors.count)
	}
	assert.NoError(filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			remaining = append(remaining, filepath.ToSlash(path))
		}
		return err
	}))
	return remaining, last
}

// Every root order must give the same result with --if-kept.
func TestScanner_IfKept(t *testing.T) {
	threeCopies := map[string]string{"foo/1": "x", "foo/2": "x", "foo/sub/3": "x", "zfizz/a/1": "x", "foo/only": "y", "zfizz/other": "z"}
	keepZ := []string{"--if-kept-dir", "zfizz"}
	cases := []struct {
		name      string
		files     map[string]string
		links     map[string]string
		args      []string
		remaining []string
		unmatched []string
	}{
		{
			name:      "several copies",
			files:     threeCopies,
			args:      keepZ,
			remaining: []string{"foo/only", "zfizz/a/1", "zfizz/other"},
			unmatched: []string{"foo/only", "zfizz/other"},
		},
		{
			name:      "copies in the same folder only",
			files:     map[string]string{"foo/1": "x", "foo/2": "x", "zfizz/a": "z"},
			args:      keepZ,
			remaining: []string{"foo/1", "foo/2", "zfizz/a"},
			unmatched: []string{"foo/1", "foo/2", "zfizz/a"},
		},
		{
			name:      "glob",
			files:     threeCopies,
			args:      []string{"--if-kept", "zfizz/a/*"},
			remaining: []string{"foo/only", "zfizz/a/1", "zfizz/other"},
			unmatched: []string{"foo/only", "zfizz/other"},
		},
		{
			name:      "if-not-kept-dir",
			files:     threeCopies,
			args:      []string{"--if-not-kept-dir", "foo"},
			remaining: []string{"foo/only", "zfizz/a/1", "zfizz/other"},
			unmatched: []string{"foo/only", "zfizz/other"},
		},
		{
			name:      "name and content",
			files:     threeCopies,
			args:      append([]string{"-m", "name+content"}, keepZ...),
			remaining: []string{"foo/2", "foo/only", "foo/sub/3", "zfizz/a/1", "zfizz/other"},
			unmatched: []string{"foo/2", "foo/only", "foo/sub/3", "zfizz/other"},
		},
		{
			name:      "hardlinks in the same folder",
			files:     map[string]string{"foo/1": "x", "zfizz/a": "z"},
			links:     map[string]string{"foo/2": "foo/1"},
			args:      keepZ,
			remaining: []string{"foo/1", "foo/2", "zfizz/a"},
			unmatched: []string{"foo/1", "foo/2", "zfizz/a"},
		},
		{
			name:      "hardlink of the kept file",
			files:     map[string]string{"foo/1": "x"},
			links:     map[string]string{"foo/2": "foo/1", "zfizz/a": "foo/1"},
			args:      keepZ,
			remaining: []string{"zfizz/a"},
		},
		{
			name:      "copies in the kept folder",
			files:     map[string]string{"foo/1": "x", "zfizz/a": "x", "zfizz/b": "x"},
			args:      keepZ,
			remaining: []string{"zfizz/a"},
		},
		{
			name:      "with --protect-dir on the kept folder",
			files:     map[string]string{"foo/1": "x", "foo/2": "x", "zfizz/a": "x", "zfizz/b": "x"},
			args:      append([]string{"--protect-dir", "zfizz"}, keepZ...),
			remaining: []string{"zfizz/a", "zfizz/b"},
		},
		{
			name:      "with --protect-dir on the other folder",
			files:     map[string]string{"foo/1": "x", "foo/2": "x", "zfizz/a": "x"},
			args:      append([]string{"--protect-dir", "foo"}, keepZ...),
			remaining: []string{"foo/1", "foo/2", "zfizz/a"},
		},
	}

	for _, c := range cases {
		for _, roots := range [][]string{{"foo", "zfizz"}, {"zfizz", "foo"}, {"."}, {"foo", "foo", "zfizz"}} {
			t.Run(fmt.Sprint(c.name, roots), func(t *testing.T) {
				assert := require.New(t)
				setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
					args := append(append([]string{"--timestamps", "ignore"}, c.args...), roots...)
					_, s := scanFiles(assert, c.files, c.links, 1, args...)
					var unmatched []string
					for _, r := range s.table.db.allRecords() {
						if !r.everMatchedContent {
							unmatched = append(unmatched, filepath.ToSlash(r.RelPath))
						}
					}
					if c.name != "with --protect-dir on the kept folder" { // protected files are not matched with each other
						assert.Equal(c.unmatched, unmatched)
					}

					remaining, _ := scanFiles(assert, nil, nil, 1, append([]string{"--delete"}, args...)...)
					assert.Equal(c.remaining, remaining)

					remaining, s = scanFiles(assert, nil, nil, 1, append([]string{"--delete"}, args...)...)
					assert.Equal(c.remaining, remaining, "second run")
					assert.Equal(uint64(0), totalsOf(s).Processed.count, "second run")
				})
			})
		}
	}
}

func TestScanner_IfKeptLink(t *testing.T) {
	for _, roots := range [][]string{{"foo", "zfizz"}, {"zfizz", "foo"}} {
		t.Run(fmt.Sprint(roots), func(t *testing.T) {
			assert := require.New(t)
			setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
				files := map[string]string{"foo/1": "x", "foo/2": "x", "foo/3": "x", "foo/a": "y", "foo/b": "y", "zfizz/1": "x"}
				args := append([]string{"--link", "--if-kept-dir", "zfizz"}, roots...)
				_, s := scanFiles(assert, files, nil, 1, args...)
				assert.Equal(uint64(3), totalsOf(s).Processed.count)

				same := func(a, b string) bool {
					sa, err := os.Stat(a)
					assert.NoError(err)
					sb, err := os.Stat(b)
					assert.NoError(err)
					return os.SameFile(sa, sb)
				}
				for _, f := range []string{"foo/1", "foo/2", "foo/3"} {
					assert.True(same(f, "zfizz/1"), f)
				}
				assert.False(same("foo/a", "foo/b"), "neither may be kept")

				_, s = scanFiles(assert, nil, nil, 1, args...)
				assert.Equal(uint64(0), totalsOf(s).Processed.count, "second run")

				// --copy undoes it, again leaving pairs without a kept file alone
				args[0] = "--copy"
				_, s = scanFiles(assert, nil, map[string]string{"foo/c": "foo/a"}, 1, args...)
				assert.Equal(uint64(3), totalsOf(s).Processed.count)
				for _, f := range []string{"foo/1", "foo/2", "foo/3"} {
					assert.False(same(f, "zfizz/1"), f)
				}
				assert.True(same("foo/a", "foo/c"), "neither may be kept")
			})
		})
	}
}

func TestScanner_IfKeptTotals(t *testing.T) {
	assert := require.New(t)
	setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
		files := map[string]string{"foo/1": "x", "foo/2": "x", "foo/.hidden": "x", "foo/empty": "", "foo/only": "yy", "zfizz/1": "x"}
		_, s := scanFiles(assert, files, nil, 1, "--if-kept-dir", "zfizz", "foo", "zfizz")
		assert.Equal(testTotal{4, 5}, totalsOf(s).Files)
		assert.Equal(testTotal{1, 2}, totalsOf(s).Unique)
		assert.Equal(testTotal{3, 3}, totalsOf(s).Dupes)
		assert.Equal(testTotal{1, 0}, totalsOf(s).Skipped)
		assert.Equal(uint64(1), totalsOf(s).Hidden.count)
	})
}

// Protected files must not match each other, and only as many of them may be
// hashed as required to match the unprotected files.
func TestScanner_ProtectedHashing(t *testing.T) {
	protected := []string{"a/1", "a/2", "a/3", "a/4", "a/5", "a/6", "a/7", "a/8"}
	identical := map[string]string{}
	for _, path := range protected {
		identical[path] = "x"
		identical["b"+path[1:]] = "x"
	}

	cases := []struct {
		name      string
		files     map[string]string
		remaining []string
		hashed    int
		matches   int
	}{
		{
			name:      "identical protected files",
			files:     identical,
			remaining: protected,
			hashed:    1,
			matches:   8,
		},
		{
			name:      "differing protected files",
			files:     map[string]string{"a/1": "x", "a/2": "y", "a/3": "z", "b/1": "x", "b/2": "y", "b/3": "z"},
			remaining: []string{"a/1", "a/2", "a/3"},
			hashed:    3,
			matches:   3,
		},
		{
			name:      "no unprotected copy",
			files:     map[string]string{"a/1": "x", "a/2": "x", "b/1": "y"},
			remaining: []string{"a/1", "a/2", "b/1"},
			hashed:    2,
			matches:   0,
		},
	}
	for _, c := range cases {
		for _, roots := range [][]string{{"a", "b"}, {"b", "a"}} {
			t.Run(fmt.Sprint(c.name, roots), func(t *testing.T) {
				assert := require.New(t)
				setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
					args := append([]string{"--delete", "--protect-dir", "a"}, roots...)
					remaining, s := scanFiles(assert, c.files, nil, 1, args...)
					assert.Equal(c.remaining, remaining)
					assert.Len(s.table.pairs, c.matches)

					hashed := 0
					for _, r := range s.table.db.allRecords() {
						if r.HasChecksum && r.Protect(&s.options.Protect) {
							hashed++
						}
					}
					assert.Equal(c.hashed, hashed)
				})
			})
		}
	}
}

// countHashed counts the files that are hashed until the test ends. The test is
// skipped if hardlinks cannot be identified on this platform.
func countHashed(t *testing.T) *int {
	st, err := os.Stat(".")
	require.NoError(t, err)
	if _, _, ok := identifyFile(st); !ok {
		t.Skip("hardlinks cannot be identified on this platform")
	}

	hashed := 0
	orig := hashFunc
	t.Cleanup(func() { hashFunc = orig })
	hashFunc = func(r io.Reader) ([]byte, error) {
		hashed++
		return orig(r)
	}
	return &hashed
}

// Hardlinks of the same file must only be hashed once, even if they are not
// permitted to match each other.
func TestScanner_HardlinkHashing(t *testing.T) {
	cases := []struct {
		name      string
		files     map[string]string
		links     map[string]string
		args      []string
		remaining []string
		hashed    int
	}{
		{
			name:      "all protected",
			files:     map[string]string{"m/c": "y", "p/1": "x"},
			links:     map[string]string{"p/2": "p/1", "p/3": "p/1", "p/4": "p/1"},
			args:      []string{"--protect-dir", "p", "m", "p"},
			remaining: []string{"m/c", "p/1", "p/2", "p/3", "p/4"},
			hashed:    2,
		},
		{
			name:      "none may be kept",
			files:     map[string]string{"k/c": "y", "m/a": "x"},
			links:     map[string]string{"m/b": "m/a"},
			args:      []string{"--if-kept-dir", "k", "m", "k"},
			remaining: []string{"k/c", "m/a", "m/b"},
			hashed:    2,
		},
		{
			name:      "different names",
			files:     map[string]string{"m/a": "x", "q/a": "y", "q/b": "y"},
			links:     map[string]string{"m/b": "m/a"},
			args:      []string{"-m", "name+content", "m", "q"},
			remaining: []string{"m/a", "m/b", "q/a", "q/b"},
			hashed:    3,
		},
		{
			name:      "kept file replaced by a protected hardlink",
			files:     map[string]string{"m/a": "x", "m/c": "y", "q/d": "z"},
			links:     map[string]string{"p/b": "m/a"},
			args:      []string{"--protect-dir", "p", "m", "p", "q"},
			remaining: []string{"m/c", "p/b", "q/d"},
			hashed:    3,
		},
		{
			name:      "previous hardlink deleted",
			files:     map[string]string{"m/a": "x", "p/1": "x"},
			links:     map[string]string{"m/b": "m/a"},
			args:      []string{"--protect-dir", "p", "p", "m"},
			remaining: []string{"p/1"},
			hashed:    2,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert := require.New(t)
			hashed := countHashed(t)
			setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
				remaining, _ := scanFiles(assert, c.files, c.links, 1, append([]string{"--delete"}, c.args...)...)
				assert.Equal(c.remaining, remaining)
				assert.Equal(c.hashed, *hashed)
			})
		})
	}
}
