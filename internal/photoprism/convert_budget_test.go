package photoprism

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/proc"
)

func TestNewConvertBudget(t *testing.T) {
	t.Run("Limited", func(t *testing.T) {
		b := NewConvertBudget(time.Minute)
		assert.Equal(t, time.Minute, b.Remaining())
		assert.False(t, b.Exhausted())
	})
	t.Run("Unlimited", func(t *testing.T) {
		b := NewConvertBudget(0)
		assert.Equal(t, time.Duration(0), b.Remaining())
		assert.False(t, b.Exhausted(), "an unlimited budget is never exhausted")
	})
	t.Run("Nil", func(t *testing.T) {
		var b *ConvertBudget
		assert.Equal(t, time.Duration(0), b.Remaining())
		assert.False(t, b.Exhausted())
	})
}

func TestConvertBudget_Run(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		b := NewConvertBudget(time.Minute)
		assert.NoError(t, b.Run(exec.Command("/bin/sh", "-c", "true"), nil))
	})
	t.Run("ChargesWhatItUsed", func(t *testing.T) {
		b := NewConvertBudget(2 * time.Second)
		before := b.Remaining()
		require.NoError(t, b.Run(exec.Command("/bin/sh", "-c", "sleep 0.3"), nil))
		assert.Less(t, b.Remaining(), before, "a completed command must reduce the budget")
	})
	t.Run("SharedAcrossCommands", func(t *testing.T) {
		// The budget belongs to the file, not to the command, so a chain of candidates cannot
		// occupy the converter for the configured time once per candidate.
		b := NewConvertBudget(700 * time.Millisecond)
		assert.True(t, errors.Is(b.Run(exec.Command("/bin/sh", "-c", "sleep 30"), nil), proc.ErrTimeout))
		assert.True(t, b.Exhausted())
		err := b.Run(exec.Command("/bin/sh", "-c", "sleep 30"), nil)
		assert.True(t, errors.Is(err, proc.ErrTimeout), "the next command must not get a fresh budget")
	})
	t.Run("UnlimitedRunsWithoutDeadline", func(t *testing.T) {
		b := NewConvertBudget(0)
		assert.NoError(t, b.Run(exec.Command("/bin/sh", "-c", "sleep 0.2"), nil))
		assert.False(t, b.Exhausted())
	})
	t.Run("KeepsTheDeadlineWhenStderrIsPresent", func(t *testing.T) {
		// A stopped command has usually written to stderr too, so the diagnostic is added to
		// the deadline rather than replacing it.
		b := NewConvertBudget(300 * time.Millisecond)
		err := b.Run(exec.Command("/bin/sh", "-c", "echo broken 1>&2; sleep 30"),
			func() string { return "broken" })
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		assert.Contains(t, err.Error(), "broken")
	})
	t.Run("StderrTail", func(t *testing.T) {
		// A command that floods stderr before it fails is reported with the end of its output.
		b := NewConvertBudget(time.Minute)
		cmd := exec.Command("/bin/sh", "-c", "head -c 1000000 /dev/zero | tr '\\0' 'a' >&2; echo 'no decode delegate' >&2; exit 1")
		stderr := proc.NewTail(0)
		cmd.Stderr = stderr
		err := b.Run(cmd, stderr.String)
		require.Error(t, err)
		assert.True(t, strings.HasSuffix(err.Error(), "no decode delegate"))
		assert.Contains(t, err.Error(), proc.TailPrefix)
		assert.Less(t, len(err.Error()), proc.TailLimit+100)
	})
	t.Run("ReportsExitStatus", func(t *testing.T) {
		b := NewConvertBudget(time.Minute)
		err := b.Run(exec.Command("/bin/sh", "-c", "exit 5"), func() string { return "" })
		assert.Error(t, err)
		assert.False(t, errors.Is(err, proc.ErrTimeout))
	})
}

func TestRunWithStdinFile(t *testing.T) {
	dir := t.TempDir()
	fileName := filepath.Join(dir, "input.svg")
	data := strings.Repeat("0123456789abcdef", 16384)
	require.NoError(t, os.WriteFile(fileName, []byte(data), 0o600))

	t.Run("Success", func(t *testing.T) {
		out := new(strings.Builder)
		cmd := exec.Command("/bin/cat")
		cmd.Stdout = out

		require.NoError(t, runConvertCmd(NewConvertCmd(cmd).WithStdinFile(fileName), NewConvertBudget(time.Minute), nil, dir))

		assert.Equal(t, data, out.String())
		file, ok := cmd.Stdin.(*os.File)
		require.True(t, ok)
		assert.ErrorIs(t, file.Close(), os.ErrClosed)
	})
	t.Run("CommandFails", func(t *testing.T) {
		cmd := exec.Command("/bin/sh", "-c", "exit 3")

		err := runConvertCmd(NewConvertCmd(cmd).WithStdinFile(fileName), NewConvertBudget(time.Minute), func() string { return "Error reading SVG stdin" }, dir)

		require.Error(t, err)
		assert.Equal(t, "input.svg: exit status 3: Error reading SVG stdin", err.Error())
		file, ok := cmd.Stdin.(*os.File)
		require.True(t, ok)
		assert.ErrorIs(t, file.Close(), os.ErrClosed)
	})
	t.Run("Timeout", func(t *testing.T) {
		cmd := exec.Command("/bin/sh", "-c", "sleep 30")
		err := runConvertCmd(NewConvertCmd(cmd).WithStdinFile(fileName), NewConvertBudget(100*time.Millisecond), nil, dir)
		assert.ErrorIs(t, err, proc.ErrTimeout)
	})
	t.Run("MissingFile", func(t *testing.T) {
		cmd := exec.Command("/bin/cat")
		err := runConvertCmd(NewConvertCmd(cmd).WithStdinFile(filepath.Join(dir, "missing.svg")), NewConvertBudget(time.Minute), nil, dir)
		assert.ErrorIs(t, err, os.ErrNotExist)
		assert.Contains(t, clean.Error(err), "missing.svg")
		assert.Nil(t, cmd.Process, "the command is not started")
	})
}

func TestRemoveConvertOutput(t *testing.T) {
	t.Run("RemovesPartialOutput", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "partial.jpg")
		require.NoError(t, os.WriteFile(name, []byte("truncated"), 0o600))
		RemoveConvertOutput(name, nil)
		assert.NoFileExists(t, name)
	})
	t.Run("Missing", func(t *testing.T) {
		assert.NotPanics(t, func() { RemoveConvertOutput(filepath.Join(t.TempDir(), "none.jpg"), nil) })
	})
	t.Run("Empty", func(t *testing.T) {
		assert.NotPanics(t, func() { RemoveConvertOutput("", nil) })
	})
}

func TestLogConvertError(t *testing.T) {
	t.Run("Timeout", func(t *testing.T) {
		assert.NotPanics(t, func() {
			LogConvertError(proc.ErrTimeout, exec.Command("/bin/sh", "-c", "true"), "example.jpg")
		})
	})
	t.Run("Other", func(t *testing.T) {
		assert.NotPanics(t, func() {
			LogConvertError(errors.New("broken"), exec.Command("/bin/sh", "-c", "true"), "example.jpg")
		})
	})
	t.Run("NoError", func(t *testing.T) {
		assert.NotPanics(t, func() { LogConvertError(nil, nil, "example.jpg") })
	})
	t.Run("NoCommand", func(t *testing.T) {
		assert.NotPanics(t, func() { LogConvertError(proc.ErrTimeout, nil, "example.jpg") })
	})
}

func TestConvertBudget_Half(t *testing.T) {
	t.Run("Limited", func(t *testing.T) {
		parent := NewConvertBudget(time.Minute)
		half := parent.Half()
		assert.Equal(t, 30*time.Second, half.Remaining())
		require.NoError(t, half.Run(exec.Command("true"), nil))
		assert.Less(t, half.Remaining(), 30*time.Second)
		assert.Less(t, parent.Remaining(), time.Minute)
		assert.Greater(t, parent.Remaining(), 59*time.Second)
	})
	t.Run("Unlimited", func(t *testing.T) {
		parent := NewConvertBudget(0)
		assert.Same(t, parent, parent.Half())
	})
	t.Run("Nil", func(t *testing.T) {
		var parent *ConvertBudget
		assert.Nil(t, parent.Half())
	})
}

func TestWithStderr(t *testing.T) {
	exitErr := errors.New("exit status 1")

	t.Run("Output", func(t *testing.T) {
		err := withStderr(exitErr, "  Unknown encoder libx264\n")
		assert.EqualError(t, err, "exit status 1: Unknown encoder libx264")
		assert.ErrorIs(t, err, exitErr)
	})
	t.Run("CodecList", func(t *testing.T) {
		err := withStderr(exitErr, "Codec (cfhd) not on whitelist 'h264,hevc,aac'")
		assert.EqualError(t, err, "exit status 1: Codec (cfhd) not on whitelist '...'")
	})
	t.Run("NoOutput", func(t *testing.T) {
		assert.Equal(t, exitErr, withStderr(exitErr, " \n"))
	})
	t.Run("NoError", func(t *testing.T) {
		assert.NoError(t, withStderr(nil, "warning"))
	})
}
