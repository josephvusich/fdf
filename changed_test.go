package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fileChanges are modifications by another process. All of them retain the size
// of the file, as a different size is easier to detect.
var fileChanges = map[string]func(assert *require.Assertions, path string){
	"saved as a new file": func(assert *require.Assertions, path string) {
		assert.NoError(os.WriteFile("editor.tmp", []byte("new!"), 0644))
		assert.NoError(os.Rename("editor.tmp", path))
	},
	"edited in place": func(assert *require.Assertions, path string) {
		assert.NoError(os.WriteFile(path, []byte("new!"), 0644))
		later := time.Now().Add(time.Second) // regardless of timestamp granularity
		assert.NoError(os.Chtimes(path, later, later))
	},
	"removed": func(assert *require.Assertions, path string) {
		assert.NoError(os.Remove(path))
	},
}

func readAll(assert *require.Assertions) map[string]string {
	contents := map[string]string{}
	assert.NoError(filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		contents[filepath.ToSlash(path)] = string(b)
		return err
	}))
	return contents
}

// If either file changes while the replacement is created, neither may be
// modified, as the contents of the other could be the only copy.
func TestReplace_FileChanged(t *testing.T) {
	defer func(link, clone, copy func(src, dst string) error) {
		linkFunc, cloneFunc, copyFunc = link, clone, copy
	}(linkFunc, cloneFunc, copyFunc)

	verbs := []struct {
		args       []string
		fn         *func(src, dst string) error
		create     func(src, dst string) error
		hardlinked bool
	}{
		{[]string{"--link"}, &linkFunc, os.Link, false},
		{[]string{"--clone"}, &cloneFunc, copyFile, false},
		{[]string{"--clone"}, &cloneFunc, copyFile, true},
		{[]string{"--copy"}, &copyFunc, copyFile, true},
		{[]string{"--copy", "--copy-unlinked"}, &copyFunc, copyFile, false},
	}

	for _, v := range verbs {
		for changeName, change := range fileChanges {
			for _, target := range []string{"a/1", "a/2"} {
				for _, before := range []bool{true, false} {
					when := "after"
					if before {
						when = "before"
					}
					t.Run(fmt.Sprintf("%v hardlinked=%t %s %s %s creation", v.args, v.hardlinked, target, changeName, when), func(t *testing.T) {
						assert := require.New(t)
						setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
							files, links := map[string]string{"a/1": "old!", "a/2": "old!"}, map[string]string(nil)
							if v.hardlinked {
								files, links = map[string]string{"a/1": "old!"}, map[string]string{"a/2": "a/1"}
							}
							scanFiles(assert, files, links, 0)
							fileAge{}.apply(assert, []string{"a/1", "a/2"})

							*v.fn = func(src, dst string) error {
								if before {
									change(assert, target)
								}
								err := v.create(src, dst)
								if !before {
									change(assert, target)
								}
								return err
							}

							s := newScanner()
							assert.NoError(s.Scan(s.options.ParseArgs(append(append([]string{"fdf"}, v.args...), "a"))...))

							// The state of the files just after they were changed
							expect := map[string]string{"a/1": "old!", "a/2": "old!"}
							switch {
							case changeName == "removed":
								delete(expect, target)
							case changeName == "edited in place" && v.hardlinked:
								expect = map[string]string{"a/1": "new!", "a/2": "new!"}
							default:
								expect[target] = "new!"
							}
							assert.Equal(expect, readAll(assert))
							assert.Equal(int64(1), s.summary.failures())
						})
					})
				}
			}
		}
	}
}

// Likewise for --delete, once both files were compared.
func TestRemoveDuplicate_FileChanged(t *testing.T) {
	for _, hardlinked := range []bool{false, true} {
		for changeName, change := range fileChanges {
			for _, target := range []string{"a/1", "a/2"} {
				t.Run(fmt.Sprintf("hardlinked=%t %s %s", hardlinked, target, changeName), func(t *testing.T) {
					assert := require.New(t)
					setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
						files, links := map[string]string{"a/1": "old!", "a/2": "old!"}, map[string]string(nil)
						if hardlinked {
							files, links = map[string]string{"a/1": "old!"}, map[string]string{"a/2": "a/1"}
						}
						scanFiles(assert, files, links, 0)
						kept, dup := statRecord(assert, "a/1"), statRecord(assert, "a/2")

						change(assert, target)
						expect := readAll(assert)
						assert.Error(removeDuplicate(dup, kept))
						assert.Equal(expect, readAll(assert))
					})
				})
			}
		}
	}
}
