package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func statRecord(assert *require.Assertions, path string) *fileRecord {
	st, err := os.Stat(path)
	assert.NoError(err)
	return newFileRecord(path, st, path, "")
}

func dirNames(assert *require.Assertions, dir string) (names []string) {
	entries, err := os.ReadDir(dir)
	assert.NoError(err)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestRemoveDuplicate(t *testing.T) {
	cases := []struct {
		name       string
		hardlinked bool
		// change runs after both files were scanned, before the removal
		change func(assert *require.Assertions, dup, kept string)
		// keptPath overrides the path of the kept record
		keptPath  func(dir string) string
		expectErr string
		expect    []string
	}{
		{
			name:   "copy",
			expect: []string{"kept"},
		},
		{
			name:       "hardlink",
			hardlinked: true,
			expect:     []string{"kept"},
		},
		{
			name: "kept file removed since the scan",
			change: func(assert *require.Assertions, dup, kept string) {
				assert.NoError(os.Remove(kept))
			},
			expectErr: "kept file is unavailable",
			expect:    []string{"dup"},
		},
		{
			name:       "hardlinked kept file replaced since the scan",
			hardlinked: true,
			change: func(assert *require.Assertions, dup, kept string) {
				assert.NoError(os.Remove(kept))
				assert.NoError(os.WriteFile(kept, []byte("other"), 0644))
			},
			expectErr: "no longer a hardlink",
			expect:    []string{"dup", "kept"},
		},
		{
			name: "kept file replaced by a symlink to the duplicate",
			change: func(assert *require.Assertions, dup, kept string) {
				assert.NoError(os.Remove(kept))
				assert.NoError(os.Symlink(dup, kept))
			},
			expectErr: "no longer a regular file",
			expect:    []string{"dup", "kept"},
		},
		{
			name:       "kept path is the duplicate itself",
			hardlinked: true,
			keptPath: func(dir string) string {
				return filepath.Join(dir, "sub", "alias", "dup")
			},
			expectErr: "kept file is unavailable",
			expect:    []string{"dup", "kept"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert := require.New(t)
			base := t.TempDir()
			dir := filepath.Join(base, "d")
			assert.NoError(os.MkdirAll(filepath.Join(dir), 0755))
			assert.NoError(os.Mkdir(filepath.Join(base, "sub"), 0755))
			assert.NoError(os.Symlink(dir, filepath.Join(base, "sub", "alias")))

			dup, kept := filepath.Join(dir, "dup"), filepath.Join(dir, "kept")
			assert.NoError(os.WriteFile(dup, []byte("data"), 0644))
			if c.hardlinked {
				assert.NoError(os.Link(dup, kept))
			} else {
				assert.NoError(os.WriteFile(kept, []byte("data"), 0644))
			}

			dupRecord, keptRecord := statRecord(assert, dup), statRecord(assert, kept)
			if c.keptPath != nil {
				keptRecord = statRecord(assert, c.keptPath(base))
			}
			if c.change != nil {
				c.change(assert, dup, kept)
			}

			err := removeDuplicate(dupRecord, keptRecord, c.hardlinked)
			if c.expectErr == "" {
				assert.NoError(err)
			} else {
				assert.Error(err)
				assert.Contains(err.Error(), c.expectErr)
				b, err := os.ReadFile(dup)
				assert.NoError(err)
				assert.Equal("data", string(b))
			}
			assert.Equal(c.expect, dirNames(assert, dir))
		})
	}
}

func TestRestore_DoesNotOverwrite(t *testing.T) {
	assert := require.New(t)
	dir := t.TempDir()
	aside, original := filepath.Join(dir, "aside"), filepath.Join(dir, "original")
	assert.NoError(os.WriteFile(aside, []byte("old"), 0644))
	assert.NoError(os.WriteFile(original, []byte("new"), 0644))

	assert.ErrorIs(restore(aside, original), os.ErrExist)
	assert.Equal([]string{"aside", "original"}, dirNames(assert, dir))
	b, err := os.ReadFile(original)
	assert.NoError(err)
	assert.Equal("new", string(b))
}

func TestSameDirEntry(t *testing.T) {
	assert := require.New(t)
	base := t.TempDir()
	write := func(parts ...string) string {
		p := filepath.Join(append([]string{base}, parts...)...)
		assert.NoError(os.MkdirAll(filepath.Dir(p), 0755))
		assert.NoError(os.WriteFile(p, []byte("data"), 0644))
		return p
	}

	f := write("real", "f")
	copied := write("real", "copied")
	link := filepath.Join(base, "real", "link")
	assert.NoError(os.Link(f, link))
	elsewhere := filepath.Join(base, "other", "f")
	assert.NoError(os.Mkdir(filepath.Dir(elsewhere), 0755))
	assert.NoError(os.Link(f, elsewhere))
	assert.NoError(os.Symlink(filepath.Join(base, "real"), filepath.Join(base, "alias")))

	same := func(a, b string) bool { return sameDirEntry(statRecord(assert, a), statRecord(assert, b)) }
	assert.True(same(f, f))
	assert.True(same(f, filepath.Join(base, "alias", "f")), "one entry through a symlinked parent")
	assert.False(same(f, copied))
	assert.False(same(f, link), "hardlink in the same directory")
	assert.False(same(f, elsewhere), "hardlink with the same name in another directory")
	assert.False(same(link, filepath.Join(base, "alias", "f")), "hardlink through a symlinked parent")
}

func TestSameDirEntry_CaseOnlyDifference(t *testing.T) {
	assert := require.New(t)
	dir := t.TempDir()
	lower := filepath.Join(dir, "name")
	assert.NoError(os.WriteFile(lower, []byte("data"), 0644))
	r1 := statRecord(assert, lower)
	r2 := newFileRecord(filepath.Join(dir, "NAME"), r1.FileInfo, "NAME", "")

	defer func(orig func(string) ([]string, error)) { listNames = orig }(listNames)

	listNames = func(string) ([]string, error) { return []string{"name"}, nil }
	assert.True(sameDirEntry(r1, r2), "one entry on a case-insensitive filesystem")

	listNames = func(string) ([]string, error) { return []string{"name", "NAME"}, nil }
	assert.False(sameDirEntry(r1, r2), "two hardlinks on a case-sensitive filesystem")

	listNames = func(string) ([]string, error) { return nil, os.ErrPermission }
	assert.True(sameDirEntry(r1, r2), "unknown")
}

// Every case scans the only copy of "f" through two roots with --delete.
func TestScanner_AliasedRoots(t *testing.T) {
	cases := []struct {
		name         string
		dirs         []string
		nonRecursive bool
		args         []string
		expectErr    bool
	}{
		{name: "symlinked parent", dirs: []string{"real", "link/real"}, expectErr: true},
		{name: "symlinked parent, listed first", dirs: []string{"link/real", "real"}, expectErr: true},
		{name: "symlinked parent, protected", dirs: []string{"link/real", "real"}, args: []string{"--protect", "real/**/*"}, expectErr: true},
		{name: "symlinked parent, not recursive", dirs: []string{"real/sub", "link/real/sub"}, nonRecursive: true, expectErr: true},
		{name: "nested through a symlink", dirs: []string{"real", "link/real/sub"}, expectErr: true},
		{name: "nested file through a symlink", dirs: []string{"real", "link/real/sub/f"}, expectErr: true},
		{name: "nested file through a symlink, not recursive", dirs: []string{"real/sub", "link/real/sub/f"}, nonRecursive: true, expectErr: true},
		{name: "nested through a symlink, not recursive", dirs: []string{"real", "link/real/sub"}, nonRecursive: true},
		{name: "files", dirs: []string{"real/sub/f", "link/real/sub/f"}},
		{name: "repeated", dirs: []string{"real", "real", "./real/"}},
		{name: "nested", dirs: []string{"real", "real/sub"}},
		{name: "nested, listed first", dirs: []string{"real/sub", "real"}},
		{name: "repeated through one symlink", dirs: []string{"link/real", "link/real/sub"}},
		{name: "root is a symlink", dirs: []string{"real", "current"}},
		{name: "missing root", dirs: []string{"real", "missing"}, expectErr: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert := require.New(t)
			l := &testLayout{dirs: []string{"./real/sub"}, content: map[string]string{"f": "only copy\n"}}
			setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
				assert.NoError(os.Symlink(".", "link"))
				assert.NoError(os.Symlink("real", "current"))

				scanner := newScanner()
				args := append([]string{"fdf", "--delete"}, c.args...)
				if !c.nonRecursive {
					args = append(args, "-r")
				}
				err := scanner.Scan(scanner.options.ParseArgs(append(args, c.dirs...))...)
				if c.expectErr {
					assert.Error(err)
				} else {
					assert.NoError(err)
				}

				assert.Equal(uint64(0), totalsOf(scanner).Processed.count)
				assert.Equal(uint64(0), totalsOf(scanner).Links.count)
				assert.Equal([]string{"f"}, dirNames(assert, "real/sub"))
			})
		})
	}
}

func TestScanner_DeleteHardlinks(t *testing.T) {
	assert := require.New(t)
	l := &testLayout{dirs: []string{"./a", "./b"}, content: map[string]string{}}
	setupTestLayout(assert, l, func(l *testLayout, validate func(*testLayout)) {
		assert.NoError(os.WriteFile("a/f", []byte("data"), 0644))
		assert.NoError(os.Link("a/f", "a/g"))
		assert.NoError(os.Link("a/f", "b/f"))

		scanner := newScanner()
		assert.NoError(scanner.Scan(scanner.options.ParseArgs([]string{"fdf", "-rd", "a", "b"})...))
		assert.Equal(uint64(2), totalsOf(scanner).Processed.count)
		assert.Equal(uint64(0), totalsOf(scanner).Errors.count)
		assert.Equal(1, len(dirNames(assert, "a"))+len(dirNames(assert, "b")))
	})
}

func TestCheckAliasedRoots_Message(t *testing.T) {
	assert := require.New(t)
	l := &testLayout{dirs: []string{"./real"}, content: map[string]string{"f": "x"}}
	setupTestLayout(assert, l, func(*testLayout, func(*testLayout)) {
		assert.NoError(os.Symlink(".", "link"))
		assert.EqualError(checkAliasedRoots([]string{"real", "link/real"}, true),
			`"real" and "link/real" reach the same files by different paths; list only one`)
	})
}
