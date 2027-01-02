package photoprism

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/ffmpeg"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media/video"
)

// TestConvert_ExcludedCodec converts a video with an excluded codec that is only recognized by FFmpeg.
func TestConvert_ExcludedCodec(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	conf := config.TestConfig()

	if !conf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to convert videos")
	}

	dir := filepath.Join(conf.OriginalsPath(), "excluded-codec")
	require.NoError(t, fs.MkdirAll(dir))
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
		_ = os.RemoveAll(filepath.Join(conf.SidecarPath(), "excluded-codec"))
	})

	fileName := writeFFmpegFixture(t, conf.FFmpegBin(), dir, "clip.mp4", "mov", "cfhd")

	// The worker is created without excluded formats, so that only FFmpeg refuses the codec.
	saved := ffmpeg.Exclude()
	t.Cleanup(func() { ffmpeg.SetExclude(saved) })
	ffmpeg.SetExclude(video.NewFormats(""))
	convert := NewConvert(conf)
	ffmpeg.SetExclude(video.NewFormats(ffmpeg.DefaultExclude))

	orig := log
	logger, hook := logtest.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	log = logger
	t.Cleanup(func() { log = orig })

	mediaFile, err := NewMediaFile(fileName)
	require.NoError(t, err)
	require.True(t, convert.FFmpegAllowed(mediaFile))

	t.Run("ToImage", func(t *testing.T) {
		_, err = convert.ToImage(mediaFile, false)
		assert.Error(t, err)
	})
	t.Run("ToAvc", func(t *testing.T) {
		_, err = convert.ToAvc(mediaFile, encode.SoftwareAvc, false, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Codec (cfhd) not on whitelist '...'")
		assert.Less(t, len(err.Error()), 1024)
	})
	t.Run("Logs", func(t *testing.T) {
		require.NotEmpty(t, hook.AllEntries())
		for _, entry := range hook.AllEntries() {
			assert.NotContains(t, entry.Message, "h264_cuvid,")
			assert.Less(t, len(entry.Message), 2048)
		}
	})
	t.Run("Allowed", func(t *testing.T) {
		ffmpeg.SetExclude(video.NewFormats("magy, vfw"))
		jpeg, imageErr := convert.ToImage(mediaFile, false)
		require.NoError(t, imageErr)
		assert.True(t, jpeg.IsJpeg())
	})
}
