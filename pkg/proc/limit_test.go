package proc

import (
	"bytes"
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLimit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("limits are set on Linux only")
	}

	t.Run("Success", func(t *testing.T) {
		cmd := Limit(exec.Command("sh", "-c", `ulimit -v; cat /proc/self/oom_score_adj; echo "$0 $1"`, "first", "second arg"), Limits{AddressSpace: 512 << 20, OOMScoreAdj: 1000})
		out, err := cmd.Output()
		require.NoError(t, err)
		assert.Equal(t, []string{"524288", "1000", "first second arg"}, strings.Split(strings.TrimSpace(string(out)), "\n"))
	})
	t.Run("Unlimited", func(t *testing.T) {
		out, err := Limit(exec.Command("sh", "-c", "ulimit -v"), Limits{}).Output()
		require.NoError(t, err)
		assert.Equal(t, "unlimited", strings.TrimSpace(string(out)))
	})
	t.Run("AddressSpaceExceeded", func(t *testing.T) {
		// A program that maps more than the limit fails rather than running.
		err := Limit(exec.Command("sh", "-c", "exit 0"), Limits{AddressSpace: 1024}).Run()
		assert.Error(t, err)
	})
	t.Run("EnvAndDir", func(t *testing.T) {
		dir := t.TempDir()
		cmd := exec.Command("sh", "-c", `echo "$PROC_LIMIT_TEST"; pwd`)
		cmd.Env = []string{"PROC_LIMIT_TEST=value"}
		cmd.Dir = dir
		out, err := Limit(cmd, Limits{AddressSpace: 1 << 30}).Output()
		require.NoError(t, err)
		assert.Equal(t, "value\n"+dir, strings.TrimSpace(string(out)))
	})
	t.Run("LowerInheritedLimit", func(t *testing.T) {
		// A lower limit the command inherits is kept.
		inner := Limit(exec.Command("sh", "-c", "ulimit -v"), Limits{AddressSpace: 1 << 30})
		out, err := Limit(inner, Limits{AddressSpace: 512 << 20}).Output()
		require.NoError(t, err)
		assert.Equal(t, "524288", strings.TrimSpace(string(out)))
	})
	t.Run("LowerHardLimit", func(t *testing.T) {
		// A lower hard limit is kept rather than failing the command.
		limited := Limit(exec.Command("sh", "-c", "ulimit -v"), Limits{AddressSpace: 2 << 30})
		out, err := exec.Command("sh", append([]string{"-c", `ulimit -v 1048576 && exec "$0" "$@"`, limited.Path}, limited.Args[1:]...)...).Output()
		require.NoError(t, err)
		assert.Equal(t, "1048576", strings.TrimSpace(string(out)))
	})
	t.Run("UnreadableLimit", func(t *testing.T) {
		// The command does not run if the shell reports a limit that is not a number.
		marker := t.TempDir() + "/ran"
		cmd := exec.Command(limitShell, "-c", `ulimit() { echo bogus; }; `+limitScript, "sh", "1048576", "1000", "touch", marker)
		err := cmd.Run()
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		assert.Equal(t, 125, exitErr.ExitCode())
		assert.NoFileExists(t, marker)
	})
	t.Run("OOMScoreOnly", func(t *testing.T) {
		out, err := Limit(exec.Command("sh", "-c", "cat /proc/self/oom_score_adj; ulimit -v"), ConverterLimits).Output()
		require.NoError(t, err)
		assert.Equal(t, []string{"1000", "unlimited"}, strings.Split(strings.TrimSpace(string(out)), "\n"))
	})
	t.Run("UnreadableLimitWithoutAddressSpace", func(t *testing.T) {
		// Without an address space limit, the current limit is not read, so the command runs.
		marker := t.TempDir() + "/ran"
		cmd := exec.Command(limitShell, "-c", `ulimit() { echo bogus; }; `+limitScript, "sh", "unlimited", "1000", "touch", marker)
		require.NoError(t, cmd.Run())
		assert.FileExists(t, marker)
	})
	t.Run("InPlace", func(t *testing.T) {
		// The command keeps the settings made before and after Limit.
		var stdout bytes.Buffer
		cmd := exec.Command("sh", "-c", `read line; echo "$line"; cat /proc/self/oom_score_adj`)
		cmd.Stdout = &stdout
		assert.Same(t, cmd, Limit(cmd, ConverterLimits))
		cmd.Stdin = strings.NewReader("input\n")
		require.NoError(t, cmd.Run())
		assert.Equal(t, "input\n1000", strings.TrimSpace(stdout.String()))
	})
	t.Run("Context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		cmd := Limit(exec.CommandContext(ctx, "sh", "-c", "exit 0"), ConverterLimits)
		require.True(t, Limited(cmd))
		assert.ErrorIs(t, cmd.Run(), context.Canceled)
	})
	t.Run("LookupError", func(t *testing.T) {
		cmd := exec.Command("photoprism-test-missing-program")
		require.Error(t, cmd.Err)
		assert.Same(t, cmd, Limit(cmd, Limits{AddressSpace: 1 << 30}))
	})
	t.Run("NoCommand", func(t *testing.T) {
		assert.Nil(t, Limit(nil, Limits{}))
		started := exec.Command("true")
		require.NoError(t, started.Run())
		assert.Same(t, started, Limit(started, Limits{}))
	})
}

func TestLimited(t *testing.T) {
	assert.False(t, Limited(nil))
	assert.False(t, Limited(exec.Command("sh", "-c", "exit 0")))
	assert.False(t, Limited(&exec.Cmd{Path: limitShell, Args: []string{limitShell, "-c", "true", "sh", "unlimited", "1000", "/bin/true"}}))
	assert.True(t, Limited(&exec.Cmd{Path: limitShell, Args: []string{limitShell, "-c", limitScript, "sh", "unlimited", "1000", "/bin/true"}}))
}

func TestConverterLimits(t *testing.T) {
	assert.Equal(t, Limits{AddressSpace: 0, OOMScoreAdj: 1000}, ConverterLimits)
}

func TestName(t *testing.T) {
	t.Run("Command", func(t *testing.T) {
		assert.Equal(t, "heif-dec", Name(&exec.Cmd{Path: "/usr/bin/heif-dec", Args: []string{"heif-dec", "a", "b"}}))
	})
	t.Run("Limited", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("limits are set on Linux only")
		}
		cmd := Limit(&exec.Cmd{Path: "/usr/bin/heif-dec", Args: []string{"heif-dec", "a", "b"}}, Limits{AddressSpace: 1 << 30})
		assert.Equal(t, "/bin/sh", cmd.Path)
		assert.Equal(t, "heif-dec", Name(cmd))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.Equal(t, "", Name(nil))
	})
}
