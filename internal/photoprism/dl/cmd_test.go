package dl

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/proc"
)

func TestYtDlpCommand(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("limits are set on Linux only")
	}

	orig := YtDlpBin
	t.Cleanup(func() { YtDlpBin = orig })

	t.Run("Script", func(t *testing.T) {
		// A script is run through bash, with the converter limits and the arguments appended later.
		script := filepath.Join(t.TempDir(), "yt-dlp")
		require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ncat /proc/self/oom_score_adj\necho \"$@\"\n"), 0o755)) //nolint:gosec // test script must be executable
		YtDlpBin = script

		cmd := ytDlpCommand(context.Background(), []string{"--first"})
		cmd.Args = append(cmd.Args, "--second")
		require.True(t, proc.Limited(cmd))
		assert.Equal(t, "bash", proc.Name(cmd))

		out, err := cmd.Output()
		require.NoError(t, err)
		assert.Equal(t, "1000\n--first --second", strings.TrimSpace(string(out)))
	})
	t.Run("Binary", func(t *testing.T) {
		YtDlpBin = "/bin/echo"
		t.Setenv("YTDLP_FORCE_SHELL", "")

		cmd := ytDlpCommand(context.Background(), []string{"--first"})
		cmd.Args = append(cmd.Args, "--second")
		require.True(t, proc.Limited(cmd))
		assert.Equal(t, "echo", proc.Name(cmd))

		out, err := cmd.Output()
		require.NoError(t, err)
		assert.Equal(t, "--first --second", strings.TrimSpace(string(out)))
	})
}
