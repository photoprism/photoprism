package photoprism

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/onnx"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

// tempPreviewDirs returns the temporary preview directories that currently exist.
func tempPreviewDirs(t *testing.T, conf *config.Config) []string {
	t.Helper()

	matches, err := filepath.Glob(filepath.Join(conf.TempPath(), "nsfw-preview-*"))
	require.NoError(t, err)

	return matches
}

// assertPreviewLogsBaseNames checks that no recorded log line contains a path.
func assertPreviewLogsBaseNames(t *testing.T, messages []string) {
	t.Helper()

	for _, message := range messages {
		assert.NotContains(t, message, "/", "log lines must name files by their base name only")
	}
}

// TestConvert_TempPreview verifies that images are rendered with libvips, other media are converted within
// the screening budget, and temporary files never outlive the call or its cleanup.
func TestConvert_TempPreview(t *testing.T) {
	conf := config.TestConfig()
	converter := NewConvert(conf)

	t.Run("NativeImage", func(t *testing.T) {
		before := tempPreviewDirs(t, conf)
		mediaFile, err := NewMediaFile(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		assert.NotEqual(t, mediaFile.FileName(), preview)
		assert.True(t, strings.HasPrefix(preview, conf.TempPath()))
		cfg, format, err := fs.DecodeImageConfigFile(preview)
		require.NoError(t, err)
		assert.Equal(t, "jpeg", format)
		assert.LessOrEqual(t, cfg.Width, uploadPreviewSize.Width)
		assert.LessOrEqual(t, cfg.Height, uploadPreviewSize.Height)
		cleanup()
		assert.NoDirExists(t, filepath.Dir(preview))
		assert.Equal(t, before, tempPreviewDirs(t, conf))
	})
	t.Run("NoGoDecode", func(t *testing.T) {
		// The budget admits the 5 MiB libvips needs but not the 12 MiB of a Go decode.
		maxBytes := fs.MaxDecodeBytes
		fs.MaxDecodeBytes = 8 << 20
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		hook := captureLog(t)
		mediaFile, err := NewMediaFile(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		cfg, _, err := fs.DecodeImageConfigFile(preview)
		require.NoError(t, err)
		assert.Equal(t, 720, cfg.Width)
		assert.Equal(t, 542, cfg.Height)
		cleanup()
		assert.Empty(t, loggedMessages(hook, logrus.DebugLevel), "the rendition needs no converter")
	})
	t.Run("AboveDecodeBudget", func(t *testing.T) {
		// A rendition refused by the decode memory budget is logged at info level and screened from a converter preview.
		if !conf.ImageMagickEnabled() {
			t.Skip("ImageMagick must be enabled")
		}

		maxBytes := fs.MaxDecodeBytes
		fs.MaxDecodeBytes = 1 << 20
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		hook := captureLog(t)
		mediaFile, err := NewMediaFile(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err, "the baseline converter preview is rendered within the budget")
		require.NotNil(t, cleanup)
		assert.FileExists(t, preview)
		cleanup()
		messages := loggedMessages(hook, logrus.InfoLevel)
		assert.Contains(t, strings.Join(messages, "\n"), "1001x753 image needs an estimated 5 MiB to decode, 1 MiB available) in progressive-444.jpg, creating a preview")
		assertPreviewLogsBaseNames(t, messages)
	})
	t.Run("NativeWithoutEmbeddedPreview", func(t *testing.T) {
		// A native image is never screened from the thumbnail embedded in it, since indexing renders it with libvips.
		if conf.DisableExifTool() {
			t.Skip("ExifTool must be available")
		}

		fileName := filepath.Join(t.TempDir(), "layered.tif")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "layered-16bit-small.tif"), fileName, false))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		maxBytes, exclude := fs.MaxDecodeBytes, conf.Options().ImageMagickExclude
		fs.MaxDecodeBytes, conf.Options().ImageMagickExclude = 100<<10, "tif"
		t.Cleanup(func() { fs.MaxDecodeBytes, conf.Options().ImageMagickExclude = maxBytes, exclude })

		cmds, _, err := NewConvert(conf).JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "preview.jpg"), "")
		require.NoError(t, err)
		var names []string
		for _, cmd := range cmds {
			names = append(names, cmd.String())
		}
		require.Contains(t, strings.Join(names, "\n"), "-PhotoshopThumbnail", "the thumbnail must be a candidate")
		preview, cleanup, err := NewConvert(conf).TempPreview(mediaFile)
		require.Error(t, err)
		assert.Equal(t, "convert: no usable preview for layered.tif", err.Error())
		assert.Empty(t, preview)
		assert.Nil(t, cleanup)
	})
	t.Run("PsdEmbeddedPreview", func(t *testing.T) {
		// A PSD is screened from the image indexing shows: its composite when ImageMagick renders PSD
		// files, its embedded thumbnail when it does not, and not at all when only its name is refused.
		if conf.DisableExifTool() || !conf.ImageMagickEnabled() {
			t.Skip("ExifTool and ImageMagick must be available")
		}

		dir := t.TempDir()
		screen := func(t *testing.T, name, exclude string) (int, error) {
			t.Helper()
			fileName := filepath.Join(dir, name)
			require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "photoshop-standard-small.psd"), fileName, false))
			mediaFile, err := NewMediaFile(fileName)
			require.NoError(t, err)
			prevExclude := conf.Options().ImageMagickExclude
			conf.Options().ImageMagickExclude = exclude
			t.Cleanup(func() { conf.Options().ImageMagickExclude = prevExclude })
			converter := NewConvert(conf)
			cmds, _, err := converter.JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "preview.jpg"), "")
			require.NoError(t, err)
			var names []string
			for _, cmd := range cmds {
				names = append(names, cmd.String())
			}
			require.Contains(t, strings.Join(names, "\n"), "-PhotoshopThumbnail", "the thumbnail must be a candidate")
			preview, cleanup, err := converter.TempPreview(mediaFile)
			if err != nil {
				return 0, err
			}
			defer cleanup()
			cfg, _, err := fs.DecodeImageConfigFile(preview)
			require.NoError(t, err)
			return cfg.Width, nil
		}
		t.Run("Composite", func(t *testing.T) {
			width, err := screen(t, "cover1.psd", "")
			require.NoError(t, err)
			assert.Equal(t, 200, width)
		})
		t.Run("NameRefused", func(t *testing.T) {
			_, err := screen(t, "cover[1].psd", "")
			require.Error(t, err)
			assert.Equal(t, "convert: no usable preview for cover[1].psd", err.Error())
		})
		t.Run("ImageMagickExcluded", func(t *testing.T) {
			width, err := screen(t, "cover2.psd", "psd")
			require.NoError(t, err)
			assert.Equal(t, 160, width)
		})
	})
	t.Run("NativeFallsBackToConverter", func(t *testing.T) {
		if !conf.ImageMagickEnabled() {
			t.Skip("ImageMagick must be enabled")
		}

		mediaFile, err := NewMediaFile(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		prevRendition := previewRendition
		previewRendition = func(srcFile, dstFile string, width, height, minSide int) (image.Config, error) {
			if srcFile == mediaFile.FileName() {
				return image.Config{}, errors.New("unsupported image format")
			}
			return prevRendition(srcFile, dstFile, width, height, minSide)
		}
		t.Cleanup(func() { previewRendition = prevRendition })

		hook := captureLog(t)
		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		assert.Equal(t, "rendition.jpg", filepath.Base(preview))
		assert.NoFileExists(t, filepath.Join(filepath.Dir(preview), "preview.jpg"))
		cleanup()
		messages := loggedMessages(hook, logrus.DebugLevel)
		assert.Contains(t, strings.Join(messages, "\n"), "creating a preview of flash.jpg (unsupported image format)")
		assertPreviewLogsBaseNames(t, messages)
	})
	t.Run("TruncatedHeader", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		fileName := filepath.Join(t.TempDir(), "truncated.jpg")
		require.NoError(t, os.WriteFile(fileName, data[:64], 0o600)) //nolint:gosec // test file in a temporary directory
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		hook := captureLog(t)
		before := tempPreviewDirs(t, conf)
		_, cleanup, err := converter.TempPreview(mediaFile)
		require.Error(t, err)
		assert.False(t, errors.Is(err, proc.ErrTimeout))
		if conf.ImageMagickEnabled() {
			assert.Equal(t, "convert: no usable preview for truncated.jpg", err.Error())
		}
		assert.Nil(t, cleanup)
		assert.Equal(t, before, tempPreviewDirs(t, conf))
		messages := loggedMessages(hook, logrus.DebugLevel)
		assert.Contains(t, strings.Join(messages, "\n"), "creating a preview of truncated.jpg")
		assertPreviewLogsBaseNames(t, messages)
	})
	t.Run("Nil", func(t *testing.T) {
		_, cleanup, err := converter.TempPreview(nil)
		require.Error(t, err)
		assert.Nil(t, cleanup)
	})
	t.Run("Raw", func(t *testing.T) {
		if !conf.RawEnabled() {
			t.Skip("RAW conversion must be enabled")
		}

		hook := captureLog(t)
		before := tempPreviewDirs(t, conf)
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)

		start := time.Now()
		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err)
		t.Logf("raw preview created in %s", time.Since(start))

		require.NotNil(t, cleanup)
		assert.FileExists(t, preview)
		assert.NotEqual(t, mediaFile.FileName(), preview)
		assert.True(t, strings.HasPrefix(preview, conf.TempPath()))
		// A converter renders the RAW image rather than the small preview in its first TIFF directory.
		cfg, _, err := fs.DecodeImageConfigFile(preview)
		require.NoError(t, err)
		assert.Equal(t, uploadPreviewSize.Width, cfg.Width)
		cleanup()
		assert.NoDirExists(t, filepath.Dir(preview))
		assert.Equal(t, before, tempPreviewDirs(t, conf))
		assertPreviewLogsBaseNames(t, loggedMessages(hook, logrus.DebugLevel))
	})
	t.Run("Video", func(t *testing.T) {
		if !conf.FFmpegEnabled() {
			t.Skip("FFmpeg must be enabled")
		}

		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "earth.mov"))
		require.NoError(t, err)

		start := time.Now()
		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err)
		t.Logf("video preview created in %s", time.Since(start))

		require.NotNil(t, cleanup)
		assert.FileExists(t, preview)
		cleanup()
		assert.NoDirExists(t, filepath.Dir(preview))
	})
	t.Run("Stdout", func(t *testing.T) {
		if conf.DisableExifTool() {
			t.Skip("ExifTool must be available for the embedded preview")
		}

		origRaw := conf.Options().DisableRaw
		conf.Options().DisableRaw = true
		t.Cleanup(func() { conf.Options().DisableRaw = origRaw })

		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)

		cmds, _, err := converter.JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "preview.jpg"), "")
		require.NoError(t, err)
		require.NotEmpty(t, cmds)

		// Every candidate writes the embedded preview to stdout.
		for _, cmd := range cmds {
			require.Equal(t, "exiftool", filepath.Base(cmd.Cmd.Path))
		}

		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		assert.FileExists(t, preview)
		cleanup()
		assert.NoDirExists(t, filepath.Dir(preview))
	})
	t.Run("NilBudget", func(t *testing.T) {
		// A nil budget is replaced with the preview budget, so the converters still have a deadline.
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)

		prevLimit := uploadPreviewLimit
		uploadPreviewLimit = time.Millisecond
		t.Cleanup(func() { uploadPreviewLimit = prevLimit })

		preview, cleanup, err := converter.tempPreview(mediaFile, nil)
		require.Error(t, err)
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		assert.Empty(t, preview)
		assert.Nil(t, cleanup)
	})
	t.Run("BudgetExhausted", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)

		cmds, _, err := converter.JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "preview.jpg"), "")
		require.NoError(t, err)
		require.Greater(t, len(cmds), 1, "the fixture must have several candidates")

		// With presets, darktable needs the converter mutex, which must be released again.
		origPresets := conf.Options().RawPresets
		conf.Options().RawPresets = true
		t.Cleanup(func() { conf.Options().RawPresets = origPresets })

		hook := captureLog(t)
		before := tempPreviewDirs(t, conf)

		preview, cleanup, err := converter.tempPreview(mediaFile, NewConvertBudget(time.Millisecond))
		require.True(t, converter.cmdMutex.TryLock(), "the converter mutex must be released")
		converter.cmdMutex.Unlock()
		require.Error(t, err)
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		assert.NotContains(t, err.Error(), "/")
		assert.Empty(t, preview)
		assert.Nil(t, cleanup)
		assert.Equal(t, before, tempPreviewDirs(t, conf))

		// Only the first candidate runs; the loop stops once the budget is used up.
		warnings := loggedMessages(hook, logrus.WarnLevel)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "within the time allowed")
		assert.Contains(t, warnings[0], "canon_eos_6d.dng")
		assertPreviewLogsBaseNames(t, loggedMessages(hook, logrus.DebugLevel))
	})
	t.Run("UsesPreviewBudget", func(t *testing.T) {
		origLimit := uploadPreviewLimit
		uploadPreviewLimit = time.Millisecond
		t.Cleanup(func() { uploadPreviewLimit = origLimit })

		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)

		_, cleanup, err := converter.TempPreview(mediaFile)
		require.Error(t, err)
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		assert.Nil(t, cleanup)
	})
	t.Run("NoUsablePreview", func(t *testing.T) {
		hook := captureLog(t)
		before := tempPreviewDirs(t, conf)
		fileName := filepath.Join(t.TempDir(), "broken.dng")
		require.NoError(t, os.WriteFile(fileName, bytes.Repeat([]byte("broken"), 1024), 0o600))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		_, cleanup, err := converter.TempPreview(mediaFile)
		require.Error(t, err)
		assert.False(t, errors.Is(err, proc.ErrTimeout))
		assert.NotContains(t, err.Error(), "/")
		assert.Nil(t, cleanup)
		assert.Equal(t, before, tempPreviewDirs(t, conf))
		assertPreviewLogsBaseNames(t, loggedMessages(hook, logrus.DebugLevel))
	})
}

// TestConvert_PreviewBudget verifies that upload screening uses its own bound by default.
func TestConvert_PreviewBudget(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		require.Greater(t, conf.ConvertTimeout(), UploadPreviewTimeout)
		assert.Equal(t, UploadPreviewTimeout, NewConvert(conf).previewBudget())
	})
	t.Run("ConvertTimeoutDisabled", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		conf.Options().ConvertTimeout = -1
		require.Zero(t, conf.ConvertTimeout())
		assert.Equal(t, UploadPreviewTimeout, NewConvert(conf).previewBudget())
	})
}

// TestUploadPreviewBudget verifies that the screening budget never exceeds either bound.
func TestUploadPreviewBudget(t *testing.T) {
	t.Run("SmallerConvertTimeout", func(t *testing.T) {
		assert.Equal(t, 30*time.Second, uploadPreviewBudget(30*time.Second, time.Minute))
	})
	t.Run("LargerConvertTimeout", func(t *testing.T) {
		assert.Equal(t, time.Minute, uploadPreviewBudget(10*time.Minute, time.Minute))
	})
	t.Run("EqualConvertTimeout", func(t *testing.T) {
		assert.Equal(t, time.Minute, uploadPreviewBudget(time.Minute, time.Minute))
	})
	t.Run("ConvertTimeoutDisabled", func(t *testing.T) {
		assert.Equal(t, time.Minute, uploadPreviewBudget(0, time.Minute))
	})
	t.Run("NegativeConvertTimeout", func(t *testing.T) {
		assert.Equal(t, time.Minute, uploadPreviewBudget(-time.Second, time.Minute))
	})
}

// testPreviewCmds returns conversion candidates running the given shell scripts.
func testPreviewCmds(scripts ...string) ConvertCmds {
	result := NewConvertCmds()

	for _, script := range scripts {
		result = append(result, NewConvertCmd(exec.Command("/bin/sh", "-c", script))) //nolint:gosec // test scripts
	}

	return result
}

// TestPreviewFromCmds verifies that each candidate is judged on its own output within the budget.
func TestPreviewFromCmds(t *testing.T) {
	jpegName, err := filepath.Abs(filepath.Join("testdata", "flash.jpg"))
	require.NoError(t, err)

	t.Run("Stdout", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '" + jpegName + "'")
		assert.True(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
		assert.FileExists(t, renditionName)
		assert.NoFileExists(t, previewName)
	})
	t.Run("RemovesPartialOutput", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds(
			"printf partial > '"+previewName+"'; exit 1",
			"cat '"+jpegName+"'",
		)
		assert.True(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
	})
	t.Run("RemovesUndecodableOutput", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds(
			"printf partial > '"+previewName+"'",
			"cat '"+jpegName+"'",
		)
		assert.True(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
	})
	t.Run("UnrenderableOutput", func(t *testing.T) {
		corruptName, err := filepath.Abs(filepath.Join("..", "thumb", "testdata", "corrupt-preview.jpg"))
		require.NoError(t, err)
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		marker := filepath.Join(t.TempDir(), "ran")
		cmds := testPreviewCmds(
			"cat '"+corruptName+"' > '"+previewName+"'",
			"touch '"+marker+"'; cat '"+jpegName+"'",
		)
		assert.True(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
		assert.FileExists(t, marker, "a preview that cannot be rendered must not end the search")
		assert.FileExists(t, renditionName)
	})
	t.Run("StdoutNotJpeg", func(t *testing.T) {
		pngName, err := filepath.Abs(filepath.Join("..", "thumb", "testdata", "example.png"))
		require.NoError(t, err)
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '" + pngName + "'")
		assert.False(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
		assert.NoFileExists(t, renditionName)
	})
	t.Run("NoUsableOutput", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("printf invalid", "exit 1")
		assert.False(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
	})
	t.Run("EmptyEnv", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '" + jpegName + "'")
		assert.True(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
		assert.NotNil(t, cmds[0].Cmd.Env, "commands must not inherit the process environment")
		assert.Empty(t, cmds[0].Cmd.Env)
	})
	t.Run("StderrRejected", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '"+jpegName+"'; echo unsupported >&2", "exit 1")
		cmds[0].WithStderrRejection("unsupported")
		assert.False(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil))
	})
	t.Run("BudgetExhausted", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		marker := filepath.Join(t.TempDir(), "ran")
		cmds := testPreviewCmds("sleep 5", "touch '"+marker+"'; cat '"+jpegName+"'")
		budget := NewConvertBudget(200 * time.Millisecond)
		assert.False(t, previewFromCmds(cmds, previewName, renditionName, "test.raw", budget, nil))
		assert.True(t, budget.Exhausted())
		assert.NoFileExists(t, marker, "no candidate may run once the budget is used up")
	})
}

// TestWithoutCmd verifies that the candidates running the named program are removed.
func TestWithoutCmd(t *testing.T) {
	cmds := NewConvertCmds()
	cmds = append(cmds, NewConvertCmd(exec.Command("/usr/bin/magick", "in.tif", "out.jpg")))
	cmds = append(cmds, NewConvertCmd(exec.Command("/usr/bin/exiftool", "-b", "-PhotoshopThumbnail", "in.tif")))
	t.Run("Removed", func(t *testing.T) {
		result := withoutCmd(cmds, "/usr/local/bin/exiftool")
		require.Len(t, result, 1)
		assert.Equal(t, "magick", filepath.Base(result[0].Cmd.Path))
	})
	t.Run("NoBin", func(t *testing.T) {
		assert.Len(t, withoutCmd(cmds, ""), 2)
	})
}

// TestConvert_CmdEnv verifies that conversion commands get the configured cache and library paths.
func TestConvert_CmdEnv(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		env := NewConvert(conf).cmdEnv()
		require.Len(t, env, 2)
		assert.Equal(t, "HOME="+conf.CmdCachePath(), env[0])
		assert.Equal(t, "LD_LIBRARY_PATH="+conf.CmdLibPath(), env[1])
	})
}

// TestConvert_TempPreviewVerdicts verifies that the screening rendition keeps the detector's verdicts.
func TestConvert_TempPreviewVerdicts(t *testing.T) {
	conf := config.TestConfig()
	model := nsfw.NewRegisteredModel(conf.ModelsPath(), nsfw.DefaultModelName(), onnx.DefaultProvider, false)
	if model == nil || !nsfw.FindModel(nsfw.DefaultModelName()).Installed(conf.ModelsPath()) {
		t.Skip("nsfw: default ONNX model is not installed")
	}
	require.NoError(t, model.Init())
	t.Cleanup(func() { assert.NoError(t, model.Close()) })
	converter := NewConvert(conf)

	t.Run("WideStrip", func(t *testing.T) {
		// A 16:1 strip keeps enough pixels on its short side for the detector to crop from.
		src, _, err := fs.DecodeImageFile(filepath.Join("..", "ai", "nsfw", "testdata", "hentai_2.jpg"))
		require.NoError(t, err)
		bounds := src.Bounds()
		strip := image.NewRGBA(image.Rect(0, 0, bounds.Dy()*16, bounds.Dy()))
		draw.Draw(strip, strip.Bounds(), image.Black, image.Point{}, draw.Src)
		offset := (strip.Bounds().Dx() - bounds.Dx()) / 2
		draw.Draw(strip, image.Rect(offset, 0, offset+bounds.Dx(), bounds.Dy()), src, bounds.Min, draw.Src)
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, strip, &jpeg.Options{Quality: 90}))
		fileName := filepath.Join(t.TempDir(), "strip.jpg")
		require.NoError(t, os.WriteFile(fileName, buf.Bytes(), 0o600)) //nolint:gosec // test file in a temporary directory
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		preview, cleanup, err := converter.TempPreview(mediaFile)
		require.NoError(t, err)
		t.Cleanup(cleanup)
		rendition, err := model.File(preview, 0)
		require.NoError(t, err)
		assert.True(t, rendition.IsUnsafe())
	})
	for name, unsafe := range map[string]bool{"hentai_2.jpg": true, "cat_brown.jpg": false, "beach_sand.jpg": false} {
		t.Run(name, func(t *testing.T) {
			mediaFile, err := NewMediaFile(filepath.Join("..", "ai", "nsfw", "testdata", name))
			require.NoError(t, err)
			preview, cleanup, err := converter.TempPreview(mediaFile)
			require.NoError(t, err)
			t.Cleanup(cleanup)
			original, err := model.File(mediaFile.FileName(), 0)
			require.NoError(t, err)
			rendition, err := model.File(preview, 0)
			require.NoError(t, err)
			assert.Equal(t, unsafe, original.IsUnsafe())
			assert.Equal(t, unsafe, rendition.IsUnsafe())
		})
	}
}
