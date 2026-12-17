package dl

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/proc"
)

func TestStderrError(t *testing.T) {
	t.Run("LastErrorLine", func(t *testing.T) {
		stderr := "[youtube] abc: Downloading webpage\nERROR: first\nWARNING: retrying\nERROR: [youtube] abc: Video unavailable\n"
		assert.Equal(t, "[youtube] abc: Video unavailable", stderrError(stderr))
	})
	t.Run("NoErrorLine", func(t *testing.T) {
		assert.Equal(t, "", stderrError("[download] 100% of 1.00MiB\n"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", stderrError(""))
	})
}

func TestDownloadToFileWithOptions_ErrorReason(t *testing.T) {
	t.Run("Failed", func(t *testing.T) {
		// A failed download is reported with the reason yt-dlp printed, also after long output.
		fake := filepath.Join(t.TempDir(), "yt-dlp")
		script := "#!/bin/sh\nhead -c 200000 /dev/zero | tr '\\0' 'a' >&2\necho >&2\necho 'ERROR: [generic] Video unavailable' >&2\nexit 1\n"
		require.NoError(t, os.WriteFile(fake, []byte(script), 0o700)) //nolint:gosec // test script
		orig := YtDlpBin
		YtDlpBin = fake
		t.Cleanup(func() { YtDlpBin = orig })
		r := Metadata{RawURL: "https://example.com/v", Options: Options{noInfoDownload: true}}
		_, err := r.DownloadToFileWithOptions(context.Background(), DownloadOptions{Output: filepath.Join(t.TempDir(), "ppdl_%(id)s.%(ext)s")})
		require.Error(t, err)
		assert.True(t, strings.HasSuffix(err.Error(), ": [generic] Video unavailable"), err.Error())
	})
}

func TestInfoFromURL_OutputLimit(t *testing.T) {
	t.Run("AboveLimit", func(t *testing.T) {
		// yt-dlp output above MaxInfoJSONBytes is refused rather than parsed.
		fake := filepath.Join(t.TempDir(), "yt-dlp")
		script := "#!/bin/sh\nhead -c " + strconv.FormatInt(MaxInfoJSONBytes+1, 10) + " /dev/zero | tr '\\0' ' '\n"
		require.NoError(t, os.WriteFile(fake, []byte(script), 0o700)) //nolint:gosec // test script
		orig := YtDlpBin
		YtDlpBin = fake
		t.Cleanup(func() { YtDlpBin = orig })
		_, _, err := infoFromURL(context.Background(), "https://example.com/video", Options{Type: TypeSingle})
		assert.ErrorIs(t, err, proc.ErrOutputTooLarge)
	})
}

func TestDownloadToFileWithOptions_OutputLimit(t *testing.T) {
	t.Run("AboveLimit", func(t *testing.T) {
		// Printed output above MaxInfoJSONBytes fails the download.
		fake := filepath.Join(t.TempDir(), "yt-dlp")
		script := "#!/bin/sh\nhead -c " + strconv.FormatInt(MaxInfoJSONBytes+1, 10) + " /dev/zero | tr '\\0' 'a'\n"
		require.NoError(t, os.WriteFile(fake, []byte(script), 0o700)) //nolint:gosec // test script
		orig := YtDlpBin
		YtDlpBin = fake
		t.Cleanup(func() { YtDlpBin = orig })
		r := Metadata{RawURL: "https://example.com/v", Options: Options{noInfoDownload: true}}
		_, err := r.DownloadToFileWithOptions(context.Background(), DownloadOptions{Output: filepath.Join(t.TempDir(), "ppdl_%(id)s.%(ext)s")})
		assert.ErrorIs(t, err, proc.ErrOutputTooLarge)
	})
}
