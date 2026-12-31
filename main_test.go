package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const runMainEnv = "FDF_TEST_RUN_MAIN"

// TestMain lets tests run this binary as fdf itself.
func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// runMain runs this binary as fdf in dir and returns its output.
func runMain(dir string, args ...string) (output string, err error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(self, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), runMainEnv+"=1")
	b, err := cmd.CombinedOutput()
	return string(b), err
}

func TestMain_NegativeSkip(t *testing.T) {
	for _, flag := range []string{"--skip-header", "--skip-footer"} {
		assert := require.New(t)
		output, err := runMain(t.TempDir(), flag, "-1")
		var exit *exec.ExitError
		assert.ErrorAs(err, &exit)
		assert.Equal(1, exit.ExitCode())
		assert.Contains(output, "must not be negative")
	}
}

// Every *-dir flag is rejected before anything is deleted.
func TestMain_DirFlagThroughSymlink(t *testing.T) {
	for _, flag := range []string{"protect-dir", "unprotect-dir", "exclude-dir", "include-dir", "if-kept-dir", "if-not-kept-dir"} {
		t.Run(flag, func(t *testing.T) {
			assert := require.New(t)
			dir := t.TempDir()
			for _, d := range []string{"photos", "other"} {
				assert.NoError(os.Mkdir(filepath.Join(dir, d), 0755))
				assert.NoError(os.WriteFile(filepath.Join(dir, d, "f"), []byte("x"), 0644))
			}
			assert.NoError(os.Symlink(".", filepath.Join(dir, "link")))

			output, err := runMain(dir, "-rd", "--"+flag, "link/photos", ".")
			assert.Error(err)
			assert.Contains(output, "--"+flag+` "link/photos" has no effect on files scanned as "photos"`)
			assert.Equal([]string{"f"}, dirNames(assert, filepath.Join(dir, "photos")))
			assert.Equal([]string{"f"}, dirNames(assert, filepath.Join(dir, "other")))
		})
	}
}

func TestMain_NoReportAfterFailedScan(t *testing.T) {
	assert := require.New(t)
	dir := t.TempDir()
	for _, d := range []string{"foo", "fizz"} {
		assert.NoError(os.Mkdir(filepath.Join(dir, d), 0755))
	}
	assert.NoError(os.WriteFile(filepath.Join(dir, "foo", "only"), []byte("x"), 0644))
	args := []string{"-r", "--if-kept-dir", "fizz", "--json-report", "report.json", "foo", "fizz"}

	output, err := runMain(dir, append(args, "missing")...)
	assert.Error(err)
	assert.Contains(output, "Not writing report.json")
	assert.Equal([]string{"fizz", "foo"}, dirNames(assert, dir))

	_, err = runMain(dir, args...)
	assert.NoError(err)
	data, err := os.ReadFile(filepath.Join(dir, "report.json"))
	assert.NoError(err)
	assert.Contains(string(data), "only")
}

func TestMain_ExitStatus(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(assert *require.Assertions, dir string)
		args   []string
		expect int
		output string
	}{
		{name: "success", args: []string{"--delete", "."}},
		{
			name: "skipped by design",
			setup: func(assert *require.Assertions, dir string) {
				assert.NoError(os.WriteFile(filepath.Join(dir, ".hidden"), []byte("x"), 0644))
				assert.NoError(os.WriteFile(filepath.Join(dir, "empty"), nil, 0644))
				assert.NoError(os.Symlink("1", filepath.Join(dir, "sym")))
				assert.NoError(os.Mkdir(filepath.Join(dir, "sub"), 0755))
			},
			args: []string{"--exclude", "2", "."},
		},
		{
			name:   "unreadable file",
			setup:  func(assert *require.Assertions, dir string) { assert.NoError(os.Chmod(filepath.Join(dir, "2"), 0)) },
			args:   []string{"."},
			expect: 1,
			output: "1 entry failed, see the errors above\n",
		},
		{
			name:   "file cannot be deleted",
			setup:  func(assert *require.Assertions, dir string) { assert.NoError(os.Chmod(dir, 0555)) },
			args:   []string{"--delete", "."},
			expect: 1,
			output: "    1 could not be deleted (4 B)\n",
		},
		{name: "report cannot be written", args: []string{"--json-report", "missing/report.json", "."}, expect: 1, output: "Unable to write JSON report"},
		{name: "missing folder", args: []string{"missing"}, expect: 1, output: "Incomplete"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if os.Getuid() == 0 && c.setup != nil && c.expect != 0 {
				t.Skip("permissions are not enforced for root")
			}
			assert := require.New(t)
			dir := t.TempDir()
			for _, name := range []string{"1", "2"} {
				assert.NoError(os.WriteFile(filepath.Join(dir, name), []byte("data"), 0644))
			}
			if c.setup != nil {
				c.setup(assert, dir)
				defer os.Chmod(dir, 0755)
			}

			output, err := runMain(dir, c.args...)
			assert.Contains(output, c.output)
			if c.expect == 0 {
				assert.NoError(err, output)
				return
			}
			var exit *exec.ExitError
			assert.ErrorAs(err, &exit, output)
			assert.Equal(c.expect, exit.ExitCode())
		})
	}
}

// --ignore-content is only valid if contents would otherwise be required.
func TestMain_IgnoreContent(t *testing.T) {
	const (
		contradiction = "--ignore-content specified, but --match contains 'content'\n"
		required      = "--ignore-content requires --match without 'content'\n"
	)
	cases := []struct {
		args   []string
		expect string // error message, or empty if permitted
	}{
		{[]string{"--delete", "--ignore-content"}, required},
		{[]string{"--copy", "--ignore-content"}, required},
		{[]string{"--delete", "--ignore-content", "-m", "content"}, contradiction},
		{[]string{"--delete", "--ignore-content", "-m", "name+content"}, contradiction},
		{[]string{"--link", "--ignore-content", "-m", "CONTENT+parent"}, contradiction},
		{[]string{"--copy", "--copy-unlinked", "--ignore-content", "-m", "content"}, contradiction},
		{[]string{"--delete", "--ignore-content", "--dry-run", "-m", "size"}, "--ignore-content is mutually exclusive with --dry-run\n"},
		{[]string{"--ignore-content", "-m", "size"}, "--ignore-content specified without a verb\n"},
		{[]string{"--delete", "-m", "size"}, "Must specify --ignore-content to use --match without 'content'\n"},
		{[]string{"--delete", "--ignore-content", "-m", "size"}, ""},
		{[]string{"--copy", "--ignore-content", "-m", "name"}, ""},
		{[]string{"--copy", "-m", "name"}, ""},
		{[]string{"--delete"}, ""},
	}

	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			assert := require.New(t)
			dir := t.TempDir()
			for name, content := range map[string]string{"1": "one", "2": "two", "3": "one"} {
				assert.NoError(os.WriteFile(filepath.Join(dir, name), []byte(content), 0644))
			}

			output, err := runMain(dir, append(c.args, ".")...)
			if c.expect == "" {
				assert.NoError(err, output)
				return
			}
			var exit *exec.ExitError
			assert.ErrorAs(err, &exit, output)
			assert.Equal(1, exit.ExitCode())
			assert.Equal(c.expect, output)
			assert.Equal([]string{"1", "2", "3"}, dirNames(assert, dir))
		})
	}
}

// -h must not start a run, in particular not in combination with --delete.
func TestMain_Help(t *testing.T) {
	cases := []struct {
		args     []string
		exitCode int
		expect   string
	}{
		{[]string{"-h"}, 0, "usage: fdf"},
		{[]string{"--help"}, 0, "usage: fdf"},
		{[]string{"--delete", "-h"}, 0, "usage: fdf"},
		{[]string{"-dh"}, 0, "usage: fdf"},
		{[]string{"-hrd", "."}, 0, "usage: fdf"},
		{[]string{"--delete", "--ignore-hardlinks"}, 1, "flag provided but not defined: --ignore-hardlinks"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			assert := require.New(t)
			dir := t.TempDir()
			for _, name := range []string{"1", "2"} {
				assert.NoError(os.WriteFile(filepath.Join(dir, name), []byte("data"), 0644))
			}

			output, err := runMain(dir, c.args...)
			assert.Contains(output, c.expect)
			assert.NotContains(output, "Finished")
			if c.exitCode == 0 {
				assert.NoError(err)
			} else {
				var exit *exec.ExitError
				assert.ErrorAs(err, &exit)
				assert.Equal(c.exitCode, exit.ExitCode())
			}
			assert.Equal([]string{"1", "2"}, dirNames(assert, dir))
		})
	}
}
