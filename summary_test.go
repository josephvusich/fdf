package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var elapsedPattern = regexp.MustCompile(` \([0-9.]+[a-zµ0-9.]*s\)`)

// Compares the entire summary, apart from the elapsed time.
func TestSummary(t *testing.T) {
	cleanup := map[string]string{
		"foo/1": "same\n", "foo/2": "same\n", "foo/3": "same\n", "foo/only": "onlyfoo\n", "foo/empty": "", "foo/.hidden": "h\n",
		"foo/.DS_Store": "ignored", "fizz/1": "same\n", "fizz/2": "other\n",
	}
	dups := map[string]string{"a/1": "dup\n", "a/2": "dup\n", "a/3": "dup\n"}

	cases := []struct {
		name  string
		files map[string]string
		links map[string]string
		setup func(assert *require.Assertions)
		args  []string
		// Paths are relative to the working directory
		expect string
	}{
		{
			name:  "what would be left",
			files: cleanup,
			links: map[string]string{"foo/linked": "fizz/1"},
			setup: func(assert *require.Assertions) { assert.NoError(os.Symlink("only", "foo/sym")) },
			args:  []string{"-rd", "--dry-run", "--if-kept-dir", "fizz", "--protect-dir", "fizz", "foo", "fizz"},
			expect: `
Dry run, nothing was changed
foo: 8 entries
  4 would be deleted (20 B)
  4 would be retained
    1 unmatched (8 B)
    1 empty
    1 hidden (use --include-hidden)
    1 symlink
fizz: 2 entries
  2 would be retained
    2 protected (11 B)
Would free up to 15 B`,
		},
		{
			name:  "delete",
			files: cleanup,
			args:  []string{"-rd", "foo", "fizz"},
			expect: `
Finished
foo: 6 entries
  2 deleted (10 B)
  4 retained
    1 kept copy (5 B)
    1 unmatched (8 B)
    1 empty
    1 hidden (use --include-hidden)
fizz: 2 entries
  1 deleted (5 B)
  1 retained
    1 unmatched (6 B)
Freed up to 15 B`,
		},
		{
			name:  "no verb",
			files: cleanup,
			links: map[string]string{"foo/linked": "foo/1"},
			args:  []string{"-r", "foo", "fizz"},
			expect: `
Finished
foo: 7 entries
  3 matched (15 B)
  1 unmatched (8 B)
  1 already hardlinked (5 B)
  1 empty
  1 hidden (use --include-hidden)
fizz: 2 entries
  1 matched (5 B)
  1 unmatched (6 B)
Could free up to 15 B`,
		},
		{
			name:  "link",
			files: dups,
			links: map[string]string{"a/4": "a/1"},
			args:  []string{"--link", "a"},
			expect: `
Finished
a: 4 entries
  2 hardlinked (8 B)
  2 unchanged
    1 kept copy (4 B)
    1 already hardlinked (4 B)
Freed up to 8 B`,
		},
		{
			name:  "link, dry run",
			files: dups,
			args:  []string{"--link", "--dry-run", "a"},
			expect: `
Dry run, nothing was changed
a: 3 entries
  2 would be hardlinked (8 B)
  1 would be unchanged
    1 kept copy (4 B)
Would free up to 8 B`,
		},
		{
			name:  "copy",
			files: map[string]string{"a/1": "dup\n", "a/other": "dup\n"},
			links: map[string]string{"a/2": "a/1", "a/3": "a/1"},
			args:  []string{"--copy", "a"},
			expect: `
Finished
a: 4 entries
  2 copied (8 B)
  2 unchanged
    1 kept copy (4 B)
    1 not hardlinked (4 B)
Uses up to 8 B more`,
		},
		{
			name:  "copy, dry run",
			files: map[string]string{"a/1": "dup\n"},
			links: map[string]string{"a/2": "a/1"},
			args:  []string{"--copy", "--dry-run", "a"},
			expect: `
Dry run, nothing was changed
a: 2 entries
  1 would be copied (4 B)
  1 would be unchanged
    1 kept copy (4 B)
Would use up to 4 B more`,
		},
		{
			name:  "copy files that are not hardlinked",
			files: dups,
			args:  []string{"--copy", "--copy-unlinked", "a"},
			expect: `
Finished
a: 3 entries
  2 copied (8 B)
  1 unchanged
    1 kept copy (4 B)`,
		},
		{
			name:  "ignored hardlinks",
			files: map[string]string{"a/1": "dup\n"},
			links: map[string]string{"a/2": "a/1"},
			args:  []string{"--delete", "--ignore-hardlinks", "a"},
			expect: `
Finished
a: 2 entries
  2 retained
    1 kept copy (4 B)
    1 already hardlinked (4 B)`,
		},
		{
			name:  "deleting hardlinks frees nothing",
			files: map[string]string{"a/1": "dup\n"},
			links: map[string]string{"a/2": "a/1", "a/3": "a/1"},
			args:  []string{"--delete", "a"},
			expect: `
Finished
a: 3 entries
  2 deleted (8 B)
  1 retained
    1 kept copy (4 B)`,
		},
		{
			name:  "everything is protected",
			files: map[string]string{"a/1": "dup\n", "b/1": "dup\n"},
			args:  []string{"-rd", "--protect-dir", "a", "--protect-dir", "b"},
			expect: `
Finished
a: 1 entry
  1 retained
    1 protected (4 B)
b: 1 entry
  1 retained
    1 protected (4 B)`,
		},
		{
			name:  "neither may be deleted",
			files: map[string]string{"a/1": "dup\n", "b/1": "dup\n"},
			args:  []string{"-rd", "--protect-dir", "a", "--if-kept-dir", "b"},
			expect: `
Finished
a: 1 entry
  1 retained
    1 protected (4 B)
b: 1 entry
  1 retained
    1 duplicate, retained by --protect or --if-kept (4 B)`,
		},
		{
			name:  "not compared",
			files: map[string]string{"a/1": "abcd", "a/2": "ab", "a/3": "", "a/x.log": "abcd", "a/sub/1": "abcd", "a/sub2/1": "abcd"},
			setup: func(assert *require.Assertions) {
				assert.NoError(os.Symlink("1", "a/s1"))
				assert.NoError(os.Symlink("sub", "a/s2"))
			},
			args: []string{"-z", "3", "--exclude", "**/*.log", "a"},
			expect: `
Finished
a: 8 entries
  1 unmatched (4 B)
  1 empty
  1 too small to compare (2 B)
  2 symlinks
  1 excluded (4 B)
  2 folders not scanned (use --recursive)`,
		},
		{
			name:  "same folder twice, and nested",
			files: map[string]string{"a/1": "dup\n", "a/sub/2": "dup\n", "a/.hidden": "x"},
			args:  []string{"-r", "a/sub", "a", "a"},
			expect: `
Finished
a/sub: 1 entry
  1 matched (4 B)
a: 2 entries
  1 matched (4 B)
  1 hidden (use --include-hidden)
a: already counted above
Could free up to 4 B`,
		},
		{
			name:  "same file by another path",
			files: map[string]string{"a/1": "x"},
			setup: func(assert *require.Assertions) { assert.NoError(os.Symlink(".", "link")) },
			args:  []string{"--delete", "a/1", "link/a/1"},
			expect: `
Finished
a/1: 1 entry
  1 retained
    1 unmatched (1 B)
link/a/1: 1 entry
  1 retained
    1 same file by another path (1 B)`,
		},
		{
			name:   "nothing found",
			setup:  func(assert *require.Assertions) { assert.NoError(os.Mkdir("a", 0755)) },
			args:   []string{"-r", "a"},
			expect: "\nFinished\na: no entries",
		},
		{
			name:   "folder is a symlink",
			files:  map[string]string{"a/1": "x"},
			setup:  func(assert *require.Assertions) { assert.NoError(os.Symlink("a", "current")) },
			args:   []string{"-r", "current"},
			expect: "\nFinished\ncurrent: 1 entry\n  1 symlink",
		},
		{
			name:   "default folder",
			files:  map[string]string{"1": "x"},
			expect: "\nFinished\n.: 1 entry\n  1 unmatched (1 B)",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert := require.New(t)
			setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
				scanFiles(assert, c.files, c.links, 0)
				fileAge{}.apply(assert, sortedKeys(c.files, c.links))
				if c.setup != nil {
					c.setup(assert)
				}
				s := newScanner()
				err := s.Scan(s.options.ParseArgs(append([]string{"fdf"}, c.args...))...)
				assert.NoError(err)
				assert.Equal(c.expect, "\n"+elapsedPattern.ReplaceAllString(s.summary.Format(&s.options, false, nil), ""))
				assert.Equal(int64(0), s.summary.failures())
			})
		})
	}
}

func TestSummary_ManyFolders(t *testing.T) {
	for _, n := range []int{10, 11} {
		assert := require.New(t)
		setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
			files := map[string]string{}
			var dirs []string
			for i := 0; i < n; i++ {
				dirs = append(dirs, fmt.Sprintf("d%02d", i))
				files[dirs[i]+"/f"] = "dup\n"
			}
			_, s := scanFiles(assert, files, nil, 1, append([]string{"--delete", "--dry-run"}, dirs...)...)
			output := s.summary.Format(&s.options, false, nil)
			if n == 10 {
				assert.Equal(10, strings.Count(output, ": 1 entry\n"))
				return
			}
			assert.Equal(`Dry run, nothing was changed
11 folders: 11 entries
  10 would be deleted (40 B)
  1 would be retained
    1 kept copy (4 B)
Would free up to 40 B`, elapsedPattern.ReplaceAllString(output, ""))

			assert.NoError(os.WriteFile("file", []byte("x"), 0644))
			_, s = scanFiles(assert, nil, nil, 1, append(dirs, "file")...)
			assert.Contains(s.summary.Format(&s.options, false, nil), "\n12 paths: 12 entries\n")
		})
	}
}

func TestSummary_Failures(t *testing.T) {
	assert := require.New(t)
	defer func(orig func(src, dst string) error) { copyFunc = orig }(copyFunc)
	copyFunc = func(src, dst string) error { return errors.New("simulated") }

	setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
		scanFiles(assert, map[string]string{"a/1": "dup\n"}, map[string]string{"a/2": "a/1", "a/3": "a/1"}, 0)
		s := newScanner()
		assert.NoError(s.Scan(s.options.ParseArgs([]string{"fdf", "--copy", "a"})...))
		assert.Equal(int64(2), s.summary.failures())
		assert.Equal(`Finished
a: 3 entries
  3 unchanged
    1 kept copy (4 B)
    2 could not be copied (8 B)
2 entries failed, see the errors above`, elapsedPattern.ReplaceAllString(s.summary.Format(&s.options, false, nil), ""))
	})
}

func TestSummary_Unreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	assert := require.New(t)
	setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
		scanFiles(assert, map[string]string{"a/1": "dup\n", "a/2": "dup\n", "a/3": "dup\n", "a/locked/4": "dup\n"}, nil, 0)
		assert.NoError(os.Chmod("a/2", 0))
		assert.NoError(os.Chmod("a/locked", 0))
		defer os.Chmod("a/locked", 0755)

		s := newScanner()
		assert.NoError(s.Scan(s.options.ParseArgs([]string{"fdf", "-rd", "a"})...))
		assert.Equal(`Finished
a: 4 entries
  1 deleted (4 B)
  3 retained
    1 kept copy (4 B)
    2 could not be read (4 B)
Freed up to 4 B
2 entries failed, see the errors above`, elapsedPattern.ReplaceAllString(s.summary.Format(&s.options, false, nil), ""))
	})
}

func TestSummary_EndedEarly(t *testing.T) {
	assert := require.New(t)
	setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
		scanFiles(assert, map[string]string{"a/1": "x", "b/1": "x"}, nil, 0)
		s := newScanner()
		err := s.Scan(s.options.ParseArgs([]string{"fdf", "-r", "--if-kept-dir", "b", "a", "missing", "b"})...)
		assert.Error(err)
		format := func(interrupted bool, err error) string {
			return elapsedPattern.ReplaceAllString(s.summary.Format(&s.options, interrupted, err), "")
		}
		assert.Equal("Incomplete: "+err.Error()+"\na: 1 entry\n  1 not processed (1 B)", format(false, err))
		assert.Equal("Interrupted\na: 1 entry\n  1 not processed (1 B)\nmissing: no entries", format(true, nil))
	})
}

// The space that is freed must match the files that are left.
func TestSummary_Space(t *testing.T) {
	size := func(assert *require.Assertions) (size int64) {
		var seen []os.FileInfo
		assert.NoError(filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			for _, other := range seen {
				if os.SameFile(other, info) {
					return nil
				}
			}
			seen = append(seen, info)
			size += info.Size()
			return nil
		}))
		return size
	}

	files := map[string]string{"a/1": "data", "b/1": "data", "b/3": "data", "b/x": "other"}
	links := map[string]string{"a/2": "a/1", "a/3": "a/1", "b/2": "b/1"}
	for _, args := range [][]string{
		{"-rd", "a", "b"}, {"-rd", "b", "a"}, {"-rl", "a", "b"}, {"-rl", "b", "a"}, {"-rc", "a", "b"}, {"-rc", "--copy-unlinked", "b", "a"},
		{"-rd", "--if-kept-dir", "b", "a", "b"}, {"-rl", "--protect-dir", "b", "a", "b"}, {"-rd", "-h", "a", "b"}, {"-rl", "-h", "a", "b"},
	} {
		for _, ages := range []fileAge{{}, {"b/3": 1}, {"a/1": 1, "a/2": 1, "a/3": 1, "b/3": 2}} {
			t.Run(fmt.Sprint(args, ages), func(t *testing.T) {
				assert := require.New(t)
				setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
					scanFiles(assert, files, links, 0)
					ages.apply(assert, sortedKeys(files, links))
					before := size(assert)

					_, s := scanFiles(assert, nil, nil, 1, append([]string{"--dry-run"}, args...)...)
					predicted := s.summary.space.freed
					assert.Equal(before, size(assert))

					_, s = scanFiles(assert, nil, nil, 1, args...)
					assert.Equal(before-size(assert), s.summary.space.freed)
					assert.Equal(s.summary.space.freed, predicted, "dry run")
				})
			})
		}
	}
}

func TestFormatElapsed(t *testing.T) {
	for d, expect := range map[time.Duration]string{
		1234 * time.Nanosecond:                   "1µs",
		4842555 * time.Nanosecond:                "5ms",
		1234567 * time.Microsecond:               "1.2s",
		3*time.Minute + 4567890*time.Microsecond: "3m5s",
	} {
		require.Equal(t, expect, formatElapsed(d))
	}
}

// Files that are matched without comparing contents may differ in size.
func TestSummary_SpaceDifferentSizes(t *testing.T) {
	cases := []struct {
		args       []string
		kept, dup  int
		expectLine string
	}{
		{[]string{"--copy", "--copy-unlinked"}, 10, 1000, "\nFreed up to 990 B"},
		{[]string{"--copy", "--copy-unlinked"}, 1000, 10, "\nUses up to 990 B more"},
		{[]string{"--copy", "--copy-unlinked"}, 10, 10, ""},
		{[]string{"--link"}, 10, 1000, "\nFreed up to 1000 B"},
		{[]string{"--link"}, 1000, 10, "\nFreed up to 10 B"},
		{[]string{"--delete"}, 10, 1000, "\nFreed up to 1000 B"},
		{[]string{"--delete"}, 1000, 10, "\nFreed up to 10 B"},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.args, c.kept, c.dup), func(t *testing.T) {
			assert := require.New(t)
			setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
				files := map[string]string{"a/f": strings.Repeat("k", c.kept), "b/f": strings.Repeat("d", c.dup)}
				scanFiles(assert, files, nil, 0)
				fileAge{"a/f": 1}.apply(assert, sortedKeys(files))

				args := append(append([]string{}, c.args...), "-m", "name", "--ignore-content", "a", "b")
				_, s := scanFiles(assert, nil, nil, 1, args...)

				// Disk usage, given that hardlinks share their contents
				used := int64(c.kept)
				if c.args[0] == "--copy" {
					used *= 2
				}
				assert.Equal(int64(c.kept+c.dup)-used, s.summary.space.freed)

				output := s.summary.Format(&s.options, false, nil)
				if c.expectLine == "" {
					assert.NotContains(output, "up to")
				} else {
					assert.Contains(output, c.expectLine)
				}
			})
		})
	}
}
