//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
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

// A signal ends the run between two files, not partway through one.
func TestSignals_Delete(t *testing.T) {
	const fileCount = 2000

	cases := []struct {
		name      string
		signal    os.Signal
		ignoreHUP bool
		finishes  bool
	}{
		{name: "SIGINT", signal: syscall.SIGINT},
		{name: "SIGTERM", signal: syscall.SIGTERM},
		{name: "SIGHUP", signal: syscall.SIGHUP},
		{name: "SIGHUP under nohup", signal: syscall.SIGHUP, ignoreHUP: true, finishes: true},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			assert := require.New(t)
			dir := t.TempDir()
			for i := 0; i < fileCount; i++ {
				assert.NoError(os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04d", i)), []byte("data"), 0644))
			}

			script := `exec "$0" "$@"`
			if c.ignoreHUP {
				script = `trap '' HUP; ` + script
			}
			self, err := os.Executable()
			assert.NoError(err)
			cmd := exec.Command("sh", "-c", script, self, "-qd")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), runMainEnv+"=1")
			stdout, err := cmd.StdoutPipe()
			assert.NoError(err)
			assert.NoError(cmd.Start())

			// The output of a full run exceeds the pipe buffer, so the run is
			// still in progress when the signal is sent.
			r := bufio.NewReader(stdout)
			first, err := r.ReadString('\n')
			assert.NoError(err)
			assert.NoError(cmd.Process.Signal(c.signal))
			rest, err := io.ReadAll(r)
			assert.NoError(err)
			err = cmd.Wait()

			deleted := strings.Count(first+string(rest), ") success\n")
			names := dirNames(assert, dir)
			for _, n := range names {
				assert.False(strings.HasPrefix(n, ".fdf-"), "left behind: %s", n)
			}

			if c.finishes {
				assert.NoError(err)
				assert.Len(names, 1)
				return
			}
			var exit *exec.ExitError
			assert.ErrorAs(err, &exit)
			assert.Equal(1, exit.ExitCode())
			assert.Contains(string(rest), "Received")
			assert.Greater(len(names), 1, "run was not interrupted")
			// The final deletion may complete without its result being printed
			assert.InDelta(fileCount-deleted, len(names), 1)
		})
	}
}
