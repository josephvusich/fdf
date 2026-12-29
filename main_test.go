package main

import (
	"os"
	"os/exec"
	"path/filepath"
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
