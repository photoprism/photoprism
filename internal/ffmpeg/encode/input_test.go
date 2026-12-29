package encode

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/media/video"
)

func TestInputFormatWhitelist(t *testing.T) {
	t.Run("Containers", func(t *testing.T) {
		list := strings.Split(InputFormatWhitelist(), ",")
		assert.Subset(t, list, []string{"mov", "matroska", "avi", "mpegts", "gif", "apng", "webp_pipe"})
	})
	t.Run("NoPlaylistsOrSequences", func(t *testing.T) {
		list := strings.Split(InputFormatWhitelist(), ",")
		for _, name := range []string{"concat", "hls", "dash", "image2", "jpeg_pipe", "tee"} {
			assert.NotContains(t, list, name)
		}
	})
}

func TestSetInputExclude(t *testing.T) {
	saved := inputWhitelist.Load()
	t.Cleanup(func() { inputWhitelist.Store(saved) })

	all := strings.Join(InputFormats, ",")

	t.Run("Container", func(t *testing.T) {
		SetInputExclude(video.NewFormats("ASF, magy"))
		assert.Equal(t, strings.Replace(all, "asf,", "", 1), InputFormatWhitelist())
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist(), "-i", "/a/b.avi"}, InputArgs("/a/b.avi"))
	})
	t.Run("MovAlsoReadsMp4", func(t *testing.T) {
		SetInputExclude(video.NewFormats("mov"))
		assert.Equal(t, all, InputFormatWhitelist())
	})
	t.Run("Empty", func(t *testing.T) {
		SetInputExclude(nil)
		assert.Equal(t, all, InputFormatWhitelist())
	})
}

func TestInputArgs(t *testing.T) {
	t.Run("Jpeg", func(t *testing.T) {
		assert.Equal(t, []string{"-f", "jpeg_pipe", "-i", "/a/b.JPG"}, InputArgs("/a/b.JPG"))
	})
	t.Run("Insp", func(t *testing.T) {
		assert.Equal(t, []string{"-f", "jpeg_pipe", "-i", "/a/b.insp"}, InputArgs("/a/b.insp"))
	})
	t.Run("Mjpeg", func(t *testing.T) {
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist() + ",jpeg_pipe", "-i", "/a/b.mjpg"}, InputArgs("/a/b.mjpg"))
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist() + ",jpeg_pipe", "-i", "/a/b.MJPEG"}, InputArgs("/a/b.MJPEG"))
	})
	t.Run("Insv", func(t *testing.T) {
		assert.Equal(t, []string{"-f", "mov", "-i", "/a/b.insv"}, InputArgs("/a/b.insv"))
	})
	t.Run("Lrv", func(t *testing.T) {
		assert.Equal(t, []string{"-f", "mov", "-i", "/a/b.lrv"}, InputArgs("/a/b.lrv"))
	})
	t.Run("Video", func(t *testing.T) {
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist(), "-i", "/a/v%d.mp4"}, InputArgs("/a/v%d.mp4"))
	})
	t.Run("Unknown", func(t *testing.T) {
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist(), "-i", "SRC"}, InputArgs("SRC"))
	})
}

func TestInputFormatArgs(t *testing.T) {
	t.Run("Jpeg", func(t *testing.T) {
		assert.Equal(t, []string{"-f", "jpeg_pipe"}, InputFormatArgs("/a/b.jpg"))
	})
	t.Run("Insv", func(t *testing.T) {
		assert.Equal(t, []string{"-f", "mov"}, InputFormatArgs("/a/b.insv"))
	})
	t.Run("Mjpeg", func(t *testing.T) {
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist() + ",jpeg_pipe"}, InputFormatArgs("/a/b.mjpeg"))
	})
	t.Run("Video", func(t *testing.T) {
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist()}, InputFormatArgs("/a/b.mp4"))
	})
}
