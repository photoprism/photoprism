package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/proc"
)

func TestVideoRunFFprobe(t *testing.T) {
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}

	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not found")
	}

	dir := t.TempDir()

	t.Run("MotionJpeg", func(t *testing.T) {
		fileName := filepath.Join(dir, "clip.mjpeg")
		// #nosec G204 -- arguments are test constants.
		out, runErr := exec.Command(ffmpegBin, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=5",
			"-frames:v", "1", "-c:v", "mjpeg", "-f", "mjpeg", fileName).CombinedOutput()
		require.NoError(t, runErr, string(out))

		parsed, raw, probeErr := videoRunFFprobe(ffprobeBin, fileName)
		require.NoError(t, probeErr)
		assert.NotNil(t, parsed)
		assert.Contains(t, raw, `"codec_name": "mjpeg"`)
	})
	t.Run("JpegAsMp4", func(t *testing.T) {
		fileName := filepath.Join(dir, "image.mp4")
		// #nosec G204 -- arguments are test constants.
		out, runErr := exec.Command(ffmpegBin, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=320x240",
			"-frames:v", "1", "-f", "image2", "-update", "1", fileName).CombinedOutput()
		require.NoError(t, runErr, string(out))

		_, _, probeErr := videoRunFFprobe(ffprobeBin, fileName)
		assert.Error(t, probeErr)
	})
}

func TestVideoRunFFprobe_OutputLimit(t *testing.T) {
	t.Run("AboveLimit", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_JSON_LIMIT", "1024")
		script := filepath.Join(t.TempDir(), "ffprobe")
		require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nhead -c 100000 /dev/zero | tr '\\0' ' '\necho '{}'\n"), 0o700)) //nolint:gosec // test script
		_, _, err := videoRunFFprobe(script, filepath.Join(t.TempDir(), "clip.mp4"))
		assert.ErrorIs(t, err, proc.ErrOutputTooLarge)
	})
}
