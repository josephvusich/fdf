package main

import (
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fileAge is the age of a test file in hours. Files without one are equally old.
type fileAge map[string]int

func (ages fileAge) apply(assert *require.Assertions, paths []string) {
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, path := range paths {
		t := base.Add(-time.Duration(ages[path]) * time.Hour)
		assert.NoError(os.Chtimes(path, t, t))
	}
}

func sortedKeys(maps ...map[string]string) (keys []string) {
	for _, m := range maps {
		for k := range m {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// inodeGroups returns sets of paths that are hardlinks of each other, in order.
func inodeGroups(assert *require.Assertions, paths []string) (groups [][]string) {
	var infos []os.FileInfo
next:
	for _, path := range paths {
		st, err := os.Stat(path)
		assert.NoError(err)
		for i := range infos {
			if os.SameFile(infos[i], st) {
				groups[i] = append(groups[i], path)
				continue next
			}
		}
		infos = append(infos, st)
		groups = append(groups, []string{path})
	}
	return groups
}

// A single run of --link must leave one file for each set of duplicates, no
// matter which of them is kept.
func TestScanner_LinkAll(t *testing.T) {
	five := map[string]string{"a/1": "x", "a/2": "x", "a/3": "x", "a/4": "x", "a/5": "x"}
	all := [][]string{{"a/1", "a/2", "a/3", "a/4", "a/5"}}
	cases := []struct {
		name   string
		files  map[string]string
		links  map[string]string
		ages   fileAge
		args   []string
		expect [][]string
	}{
		{name: "equal timestamps", files: five, expect: all},
		{name: "oldest last", files: five, ages: fileAge{"a/5": 1}, expect: all},
		{name: "each older than the previous", files: five, ages: fileAge{"a/2": 1, "a/3": 2, "a/4": 3, "a/5": 4}, expect: all},
		{name: "newest last", files: five, ages: fileAge{"a/1": 4, "a/2": 3, "a/3": 2, "a/4": 1}, args: []string{"--timestamps", "prefer-newer"}, expect: all},
		{name: "timestamps ignored", files: five, args: []string{"--timestamps", "ignore"}, expect: all},
		{
			name:   "existing hardlinks of a replaced file",
			files:  map[string]string{"a/1": "x", "a/4": "x", "a/5": "x"},
			links:  map[string]string{"a/2": "a/1", "a/3": "a/1"},
			ages:   fileAge{"a/4": 1, "a/5": 2},
			expect: all,
		},
		{
			name:   "ignored hardlinks of a replaced file",
			files:  map[string]string{"a/1": "x", "a/4": "x", "a/5": "x"},
			links:  map[string]string{"a/2": "a/1", "a/3": "a/1"},
			ages:   fileAge{"a/4": 1, "a/5": 2},
			args:   []string{"--ignore-hardlinks"},
			expect: all,
		},
		{
			name:   "protected file last",
			files:  map[string]string{"a/1": "x", "a/2": "x", "a/3": "x", "b/1": "x"},
			args:   []string{"--protect-dir", "b", "."},
			expect: [][]string{{"a/1", "a/2", "a/3", "b/1"}},
		},
		{
			name:   "several sets",
			files:  map[string]string{"a/1": "x", "a/2": "y", "a/3": "x", "a/4": "y", "a/5": "x", "a/6": "y", "a/7": "z"},
			ages:   fileAge{"a/5": 1, "a/6": 1},
			expect: [][]string{{"a/1", "a/3", "a/5"}, {"a/2", "a/4", "a/6"}, {"a/7"}},
		},
		{
			name:   "folder listed twice",
			files:  map[string]string{"a/1": "x", "a/2": "x", "b/1": "x"},
			ages:   fileAge{"b/1": 1},
			args:   []string{"a", "a", "b"},
			expect: [][]string{{"a/1", "a/2", "b/1"}},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert := require.New(t)
			setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
				scanFiles(assert, c.files, c.links, 0)
				paths := sortedKeys(c.files, c.links)
				c.ages.apply(assert, paths)
				before := inodeGroups(assert, paths)

				args := append([]string{"--link"}, c.args...)
				scanFiles(assert, nil, nil, 1, append([]string{"--dry-run"}, args...)...)
				assert.Equal(before, inodeGroups(assert, paths), "dry run")

				scanFiles(assert, nil, nil, 1, args...)
				assert.Equal(c.expect, inodeGroups(assert, paths))

				_, s := scanFiles(assert, nil, nil, 1, args...)
				assert.Equal(uint64(0), totalsOf(s).Processed.count, "second run")

				for _, path := range paths {
					b, err := os.ReadFile(path)
					assert.NoError(err)
					expect, ok := c.files[path]
					if !ok {
						expect = c.files[c.links[path]]
					}
					assert.Equal(expect, string(b), path)
				}
			})
		})
	}
}

// Among files that are equally old, the first is kept.
func TestScanner_DeleteEqualTimestamps(t *testing.T) {
	for _, mode := range []string{TimestampOlder, TimestampNewer, TimestampIgnore} {
		assert := require.New(t)
		setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
			files := map[string]string{"a/1": "x", "a/2": "x", "b/1": "x"}
			scanFiles(assert, files, nil, 0)
			fileAge{}.apply(assert, sortedKeys(files))
			remaining, _ := scanFiles(assert, nil, nil, 1, "--delete", "--timestamps", mode)
			assert.Equal([]string{"a/1"}, remaining, mode)
		})
	}
}

// A file that another process modifies after it was linked is left alone.
func TestDependent_CheckUnchanged(t *testing.T) {
	assert := require.New(t)
	setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
		change := map[string]func(){
			"replaced": func() {
				assert.NoError(os.WriteFile("tmp", []byte("data"), 0644))
				assert.NoError(os.Rename("tmp", "f"))
			},
			"modified": func() { assert.NoError(os.WriteFile("f", []byte("longer"), 0644)) },
			"touched":  func() { assert.NoError(os.Chtimes("f", time.Now(), time.Now().Add(time.Hour))) },
			"removed":  func() { assert.NoError(os.Remove("f")) },
		}
		for name, f := range change {
			assert.NoError(os.WriteFile("f", []byte("data"), 0644))
			kept := &fileRecord{}
			kept.addDependent(statRecord(assert, "f"), false)
			assert.Len(kept.dependents, 1)
			assert.NoError(kept.dependents[0].checkUnchanged())
			f()
			assert.Error(kept.dependents[0].checkUnchanged(), name)
		}
	})
}

func TestRootsOverlap(t *testing.T) {
	for _, c := range []struct {
		dirs   []string
		expect bool
	}{
		{[]string{"/x/a"}, false},
		{[]string{"/x/a", "/x/b"}, false},
		{[]string{"/x/a", "/x/ab"}, false},
		{[]string{"/x/a", "/x/./a/"}, true},
		{[]string{"/x/a", "/x/b", "/x/a/y/z"}, true},
		{[]string{"/x/a/y/z", "/x/a"}, true},
		{[]string{"/", "/x"}, true},
	} {
		require.Equal(t, c.expect, rootsOverlap(c.dirs), fmt.Sprint(c.dirs))
	}
}

// Protected files must not be replaced, even by a hardlink of the same contents.
func TestScanner_LinkProtected(t *testing.T) {
	files := map[string]string{"a/1": "x", "b/1": "x", "b/2": "x"}
	links := map[string]string{"a/2": "a/1", "a/3": "b/1"}
	for _, args := range [][]string{{"--link"}, {"--link", "--ignore-hardlinks"}} {
		for _, roots := range [][]string{{"a", "b"}, {"b", "a"}} {
			t.Run(fmt.Sprint(args, roots), func(t *testing.T) {
				assert := require.New(t)
				setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
					scanFiles(assert, files, links, 0)
					fileAge{"b/2": 1}.apply(assert, sortedKeys(files, links))
					before := []*fileRecord{statRecord(assert, "b/1"), statRecord(assert, "b/2")}

					for run := 1; run <= 3; run++ {
						_, s := scanFiles(assert, nil, nil, 1, append(append([]string{"--protect-dir", "b"}, args...), roots...)...)
						for _, r := range before {
							assert.True(os.SameFile(r.FileInfo, statRecord(assert, r.FilePath).FileInfo), "%s, run %d", r.FilePath, run)
						}
						if run > 1 {
							assert.Equal(uint64(0), totalsOf(s).Processed.count, "run %d", run)
						}
					}
					assert.Len(inodeGroups(assert, sortedKeys(files, links)), 2)
				})
			})
		}
	}
}
