package photoprism

import (
	"bytes"
	"errors"
	"image"
	"image/color"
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
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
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

// singlePreview returns the rendition TempPreviews renders for a file that indexing shows one preview of.
func singlePreview(t *testing.T, w *Convert, f *MediaFile) (string, func(), error) {
	t.Helper()

	previews, cleanup, err := w.TempPreviews(f)
	require.LessOrEqual(t, len(previews), 1)

	if len(previews) == 0 {
		return "", cleanup, err
	}

	return previews[0], cleanup, err
}

// rawPreviewOptions replaces the RAW developers with the given program for the duration of a test.
func rawPreviewOptions(t *testing.T, conf *config.Config, bin string) {
	t.Helper()

	opt := conf.Options()
	darktableBin, rawTherapeeBin := opt.DarktableBin, opt.RawTherapeeBin
	disableDarktable, disableRawTherapee := opt.DisableDarktable, opt.DisableRawTherapee
	opt.DarktableBin, opt.RawTherapeeBin = bin, bin
	opt.DisableDarktable, opt.DisableRawTherapee = false, false
	t.Cleanup(func() {
		opt.DarktableBin, opt.RawTherapeeBin = darktableBin, rawTherapeeBin
		opt.DisableDarktable, opt.DisableRawTherapee = disableDarktable, disableRawTherapee
	})
}

// writeScript writes an executable shell script for a test.
func writeScript(t *testing.T, name, script string) string {
	t.Helper()

	fileName := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(fileName, []byte("#!/bin/sh\n"+script+"\n"), 0o700)) //nolint:gosec // test script

	return fileName
}

// TestConvert_TempPreviews verifies that images are rendered with libvips, other media are converted within
// the screening budget, and temporary files never outlive the call or its cleanup.
func TestConvert_TempPreviews(t *testing.T) {
	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	conf := config.TestConfig()
	converter := NewConvert(conf)

	t.Run("NativeImage", func(t *testing.T) {
		before := tempPreviewDirs(t, conf)
		mediaFile, err := NewMediaFile(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		preview, cleanup, err := singlePreview(t, converter, mediaFile)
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
	t.Run("Svg", func(t *testing.T) {
		// Vector graphics are screened from the PNG rsvg-convert renders, as indexing shows it.
		if !conf.VectorEnabled() {
			t.Skip("vector graphics support must be enabled")
		}
		mediaFile, err := NewMediaFile(filepath.Join("testdata", "agpl.svg"))
		require.NoError(t, err)
		_, cleanup, err := singlePreview(t, converter, mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		cleanup()
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		// An image whose header declares more pixels than the budget is not rendered by any converter.
		before := tempPreviewDirs(t, conf)
		mediaFile, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 25000, 25000))
		require.NoError(t, err)
		maxPixels := fs.MaxImagePixels
		fs.MaxImagePixels = 600000000
		t.Cleanup(func() { fs.MaxImagePixels = maxPixels })
		fileNames, cleanup, err := converter.tempPreviews(mediaFile, nil)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Empty(t, fileNames)
		assert.Nil(t, cleanup)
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
		preview, cleanup, err := singlePreview(t, converter, mediaFile)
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
		preview, cleanup, err := singlePreview(t, converter, mediaFile)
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
		preview, cleanup, err := singlePreview(t, NewConvert(conf), mediaFile)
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
			preview, cleanup, err := singlePreview(t, converter, mediaFile)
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
		preview, cleanup, err := singlePreview(t, converter, mediaFile)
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
		_, cleanup, err := singlePreview(t, converter, mediaFile)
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
		_, cleanup, err := converter.TempPreviews(nil)
		require.Error(t, err)
		assert.Nil(t, cleanup)
	})
	t.Run("Raw", func(t *testing.T) {
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		hook := captureLog(t)
		before := tempPreviewDirs(t, conf)
		fileName := filepath.Join(t.TempDir(), "camera.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		start := time.Now()
		previews, cleanup, err := converter.TempPreviews(mediaFile)
		require.NoError(t, err)
		t.Logf("raw previews created in %s", time.Since(start))

		// The embedded previews indexing falls back to are screened as well as the developed image.
		require.NotNil(t, cleanup)
		require.Len(t, previews, 2)
		assert.Regexp(t, `^embedded-\d\.jpg$`, filepath.Base(previews[0]))
		assert.Equal(t, "rendition.jpg", filepath.Base(previews[1]))
		for _, preview := range previews {
			assert.FileExists(t, preview)
			assert.True(t, strings.HasPrefix(preview, conf.TempPath()))
		}
		assert.NoFileExists(t, filepath.Join(filepath.Dir(previews[0]), "preview.jpg"))
		// A converter renders the RAW image rather than the small preview in its first TIFF directory.
		cfg, _, err := fs.DecodeImageConfigFile(previews[1])
		require.NoError(t, err)
		assert.Equal(t, uploadPreviewSize.Width, cfg.Width)
		cleanup()
		assert.NoDirExists(t, filepath.Dir(previews[0]))
		assert.Equal(t, before, tempPreviewDirs(t, conf))
		assertPreviewLogsBaseNames(t, loggedMessages(hook, logrus.DebugLevel))
	})
	t.Run("RawWithSidecar", func(t *testing.T) {
		// A RAW file with a sidecar is developed with and without it.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		dir := t.TempDir()
		fileName := filepath.Join(dir, "camera.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.xmp"), filepath.Join(dir, "camera.xmp"), false))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		start := time.Now()
		previews, cleanup, err := converter.TempPreviews(mediaFile)
		require.NoError(t, err)
		t.Logf("raw previews with sidecar created in %s", time.Since(start))
		require.NotNil(t, cleanup)
		defer cleanup()
		require.Len(t, previews, 3)
		assert.Regexp(t, `^embedded-\d\.jpg$`, filepath.Base(previews[0]))
		assert.Equal(t, "rendition.jpg", filepath.Base(previews[1]))
		assert.Equal(t, "rendition-default.jpg", filepath.Base(previews[2]))
	})
	t.Run("RawSidecar", func(t *testing.T) {
		// RAW files are developed with the XMP sidecar next to them, as indexing does.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		argsLog := filepath.Join(t.TempDir(), "args.log")
		rawPreviewOptions(t, conf, writeScript(t, "developer", "echo \"$@\" >> '"+argsLog+"'; exit 1"))
		dir := t.TempDir()
		fileName := filepath.Join(dir, "raw.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		screen := func(t *testing.T) string {
			t.Helper()
			require.NoError(t, os.WriteFile(argsLog, nil, 0o600))
			previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
			require.NoError(t, err)
			require.NotNil(t, cleanup)
			defer cleanup()
			// The developers fail, so only the embedded preview is screened.
			require.Len(t, previews, 1)
			assert.Regexp(t, `^embedded-\d\.jpg$`, filepath.Base(previews[0]))
			args, err := os.ReadFile(argsLog) //nolint:gosec // test log in a temporary directory
			require.NoError(t, err)
			return string(args)
		}
		// darktable counts the darktable-cli runs, which pass --core.
		darktable := func(args string) int { return strings.Count(args, "--core") }
		t.Run("Without", func(t *testing.T) {
			// Darktable gets the sidecar without edits, as it would otherwise read one named after the file.
			args := screen(t)
			assert.Contains(t, args, "raw.dng")
			assert.Equal(t, 1, strings.Count(args, ".xmp"))
			assert.Equal(t, 1, strings.Count(args, "empty.xmp"))
			assert.Equal(t, 1, darktable(args))
		})
		for _, name := range []string{"raw.xmp", "raw.dng.xmp", "raw.XMP"} {
			t.Run(name, func(t *testing.T) {
				// The import groups and renames the sidecar with the RAW file, and indexing applies it.
				xmpName := filepath.Join(dir, name)
				require.NoError(t, os.WriteFile(xmpName, []byte("<x:xmpmeta/>"), 0o600))
				t.Cleanup(func() { _ = os.Remove(xmpName) })
				args := screen(t)
				assert.Equal(t, 1, strings.Count(args, xmpName))
				assert.Equal(t, 1, strings.Count(args, "empty.xmp"))
				assert.Equal(t, 2, darktable(args), "developed with and without the sidecar")
			})
		}
		t.Run("NotRelated", func(t *testing.T) {
			// A sidecar the import does not group with the RAW file is not applied at indexing either.
			xmpName := filepath.Join(dir, "RAW.xmp")
			require.NoError(t, os.WriteFile(xmpName, []byte("<x:xmpmeta/>"), 0o600))
			t.Cleanup(func() { _ = os.Remove(xmpName) })
			require.Equal(t, xmpName, fs.SidecarXMP.Find(fileName, false), "a name lookup would apply it")
			args := screen(t)
			assert.NotContains(t, args, xmpName)
			assert.Equal(t, 1, darktable(args))
		})
	})
	t.Run("RawPartial", func(t *testing.T) {
		// A developer that runs out of time leaves the embedded preview to be classified, and an error.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		rawPreviewOptions(t, conf, writeScript(t, "developer", "sleep 10"))
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)
		before := tempPreviewDirs(t, conf)

		previews, cleanup, err := NewConvert(conf).tempPreviews(mediaFile, NewConvertBudget(2*time.Second))
		require.Error(t, err)
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		require.NotNil(t, cleanup)
		require.Len(t, previews, 1)
		assert.Regexp(t, `^embedded-\d\.jpg$`, filepath.Base(previews[0]))
		assert.FileExists(t, previews[0])
		cleanup()
		assert.Equal(t, before, tempPreviewDirs(t, conf))
	})
	t.Run("RawSidecarNamedAfterFile", func(t *testing.T) {
		// Darktable reads a sidecar named after the file when it is given none, so it always gets one.
		if !conf.RawEnabled() || conf.DisableExifTool() || conf.DisableDarktable() {
			t.Skip("RAW conversion, Darktable and ExifTool must be enabled")
		}

		dir := t.TempDir()
		fileName := filepath.Join(dir, "camera.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		// A Darktable history that rotates the image by 90 degrees.
		const flip = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" xmlns:darktable="http://darktable.sf.net/" darktable:xmp_version="5" darktable:history_end="1"><darktable:history><rdf:Seq><rdf:li darktable:num="0" darktable:operation="flip" darktable:enabled="1" darktable:modversion="2" darktable:params="05000000" darktable:multi_name="" darktable:multi_priority="0"/></rdf:Seq></darktable:history></rdf:Description></rdf:RDF></x:xmpmeta>`
		require.NoError(t, os.WriteFile(fileName+".xmp", []byte(flip), 0o600))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		previews, cleanup, err := converter.TempPreviews(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		defer cleanup()
		require.Len(t, previews, 3)
		withSidecar, _, err := fs.DecodeImageConfigFile(previews[1])
		require.NoError(t, err)
		withoutSidecar, _, err := fs.DecodeImageConfigFile(previews[2])
		require.NoError(t, err)
		assert.Equal(t, "rendition-default.jpg", filepath.Base(previews[2]))
		assert.Less(t, withSidecar.Width, withSidecar.Height, "developed with the sidecar")
		assert.Greater(t, withoutSidecar.Width, withoutSidecar.Height, "developed without the sidecar")
	})
	t.Run("RawSidecars", func(t *testing.T) {
		// A RAW file is developed with each related sidecar and without one.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		argsLog := filepath.Join(t.TempDir(), "args.log")
		rawPreviewOptions(t, conf, writeScript(t, "developer", "echo \"$@\" >> '"+argsLog+"'; exit 1"))
		dir := t.TempDir()
		fileName := filepath.Join(dir, "raw.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		screen := func(t *testing.T, sidecars ...string) (string, error) {
			t.Helper()
			for _, name := range sidecars {
				sidecar := filepath.Join(dir, name)
				require.NoError(t, os.WriteFile(sidecar, []byte("<x:xmpmeta/>"), 0o600))
				t.Cleanup(func() { _ = os.Remove(sidecar) })
			}
			require.NoError(t, os.WriteFile(argsLog, nil, 0o600))
			mediaFile, err := NewMediaFile(fileName)
			require.NoError(t, err)
			previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
			require.NotNil(t, cleanup)
			defer cleanup()
			require.Len(t, previews, 1)
			args, readErr := os.ReadFile(argsLog) //nolint:gosec // test log in a temporary directory
			require.NoError(t, readErr)
			return string(args), err
		}
		t.Run("Two", func(t *testing.T) {
			args, err := screen(t, "raw.xmp", "raw.dng.xmp")
			require.NoError(t, err)
			assert.Equal(t, 3, strings.Count(args, "--core"))
			assert.Equal(t, 1, strings.Count(args, filepath.Join(dir, "raw.xmp")))
			assert.Equal(t, 1, strings.Count(args, filepath.Join(dir, "raw.dng.xmp")))
		})
		t.Run("AtLimit", func(t *testing.T) {
			args, err := screen(t, "raw.xmp", "raw.a.xmp", "raw.b.xmp", "raw.dng.xmp")
			require.NoError(t, err)
			assert.Equal(t, maxPreviewSidecars+1, strings.Count(args, "--core"))
		})
		t.Run("AboveLimit", func(t *testing.T) {
			// Sidecars beyond the limit leave the file undecided.
			args, err := screen(t, "raw.xmp", "raw.a.xmp", "raw.b.xmp", "raw.c.xmp", "raw.dng.xmp")
			require.Error(t, err)
			assert.Equal(t, "convert: raw.dng has more sidecars than are screened", err.Error())
			assert.Equal(t, maxPreviewSidecars+1, strings.Count(args, "--core"))
			assert.Contains(t, args, filepath.Join(dir, "raw.dng.xmp"), "the paired sidecar is applied first")
			assert.NotContains(t, args, "raw.c.xmp", "the longest other name is not applied")
		})
	})
	t.Run("RawWithSidecarNoDarktable", func(t *testing.T) {
		// Without Darktable, which alone reads the sidecar, the file is developed once.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		argsLog := filepath.Join(t.TempDir(), "args.log")
		rawPreviewOptions(t, conf, writeScript(t, "developer", "echo \"$@\" >> '"+argsLog+"'; exit 1"))
		conf.Options().RawTherapeeBin = writeScript(t, "rawtherapee-cli", "echo \"$@\" >> '"+argsLog+"'; exit 1")
		rawTherapeeExclude := conf.Options().RawTherapeeExclude
		conf.Options().DisableDarktable, conf.Options().RawTherapeeExclude = true, ""
		t.Cleanup(func() { conf.Options().RawTherapeeExclude = rawTherapeeExclude })
		dir := t.TempDir()
		fileName := filepath.Join(dir, "raw.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "raw.xmp"), []byte("<x:xmpmeta/>"), 0o600))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		_, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		cleanup()
		args, err := os.ReadFile(argsLog) //nolint:gosec // test log in a temporary directory
		require.NoError(t, err)
		assert.Equal(t, 1, strings.Count(string(args), "\n"), "RawTherapee runs once: %s", args)
	})
	t.Run("RawDefaultRenderPartial", func(t *testing.T) {
		// A render without the sidecar that runs out of time leaves the file undecided.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		rawPreviewOptions(t, conf, writeScript(t, "developer", `case "$*" in
*empty.xmp*) sleep 10;;
*) exit 1;;
esac`))
		dir := t.TempDir()
		fileName := filepath.Join(dir, "raw.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "raw.xmp"), []byte("<x:xmpmeta/>"), 0o600))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		previews, cleanup, err := NewConvert(conf).tempPreviews(mediaFile, NewConvertBudget(2*time.Second))
		require.Error(t, err)
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		require.NotNil(t, cleanup)
		defer cleanup()
		require.Len(t, previews, 1)
		assert.Regexp(t, `^embedded-\d\.jpg$`, filepath.Base(previews[0]))
	})
	t.Run("RawEachEmbeddedPreview", func(t *testing.T) {
		// Each embedded preview is rendered, since indexing may fall back to any of them.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		safeName, err := filepath.Abs(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		otherName, err := filepath.Abs(filepath.Join("..", "ai", "nsfw", "testdata", "cat_brown.jpg"))
		require.NoError(t, err)
		rawPreviewOptions(t, conf, writeScript(t, "developer", "exit 1"))
		exifToolBin, disableExifTool := conf.Options().ExifToolBin, conf.Options().DisableExifTool
		conf.Options().ExifToolBin = writeScript(t, "exiftool", `case "$*" in
*-JpgFromRaw*) cat '`+safeName+`';;
*-PreviewImage*) cat '`+otherName+`';;
esac`)
		t.Cleanup(func() { conf.Options().ExifToolBin, conf.Options().DisableExifTool = exifToolBin, disableExifTool })
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)

		previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		defer cleanup()
		require.Len(t, previews, 2)
		assert.Equal(t, "embedded-1.jpg", filepath.Base(previews[0]))
		assert.Equal(t, "embedded-2.jpg", filepath.Base(previews[1]))
		first, _, err := fs.DecodeImageConfigFile(previews[0])
		require.NoError(t, err)
		second, _, err := fs.DecodeImageConfigFile(previews[1])
		require.NoError(t, err)
		assert.NotEqual(t, first, second, "each preview is rendered from its own source")
	})
	t.Run("RawDecodeLimit", func(t *testing.T) {
		// An embedded preview refused by the decode limits leaves the file undecided.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		progressiveName, err := filepath.Abs(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		safeName, err := filepath.Abs(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		rawPreviewOptions(t, conf, writeScript(t, "developer", "exit 1"))
		exifToolBin, disableExifTool := conf.Options().ExifToolBin, conf.Options().DisableExifTool
		conf.Options().ExifToolBin = writeScript(t, "exiftool", `case "$*" in
*-JpgFromRaw*) cat '`+progressiveName+`';;
*-PreviewImage*) cat '`+safeName+`';;
esac`)
		t.Cleanup(func() { conf.Options().ExifToolBin, conf.Options().DisableExifTool = exifToolBin, disableExifTool })
		maxScans := fs.MaxJpegScans
		fs.MaxJpegScans = 1
		t.Cleanup(func() { fs.MaxJpegScans = maxScans })
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)

		previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.Error(t, err)
		assert.Equal(t, "convert: a preview of canon_eos_6d.dng could not be rendered within the decode limits", err.Error())
		require.NotNil(t, cleanup)
		defer cleanup()
		require.Len(t, previews, 1)
		assert.Equal(t, "embedded-2.jpg", filepath.Base(previews[0]))
	})
	t.Run("ConverterDecodeLimit", func(t *testing.T) {
		// A refused candidate leaves any file undecided, while the next one is still screened.
		if !conf.FFmpegEnabled() || !conf.ImageMagickEnabled() {
			t.Skip("FFmpeg and ImageMagick must be enabled")
		}

		progressiveName, err := filepath.Abs(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "pythagoras.gif"))
		require.NoError(t, err)
		require.True(t, mediaFile.IsAnimated())
		prevRendition := previewRendition
		previewRendition = func(srcFile, dstFile string, width, height, minSide int) (image.Config, error) {
			if srcFile == mediaFile.FileName() {
				return image.Config{}, errors.New("unsupported image format")
			}
			return prevRendition(srcFile, dstFile, width, height, minSide)
		}
		t.Cleanup(func() { previewRendition = prevRendition })
		ffmpegBin, disableFFmpeg := conf.Options().FFmpegBin, conf.Options().DisableFFmpeg
		conf.Options().FFmpegBin = writeScript(t, "ffmpeg", `for a; do last="$a"; done; cp '`+progressiveName+`' "$last"`)
		conf.Options().DisableFFmpeg = false
		t.Cleanup(func() { conf.Options().FFmpegBin, conf.Options().DisableFFmpeg = ffmpegBin, disableFFmpeg })
		maxScans := fs.MaxJpegScans
		fs.MaxJpegScans = 1
		t.Cleanup(func() { fs.MaxJpegScans = maxScans })
		before := tempPreviewDirs(t, conf)

		previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.Error(t, err)
		assert.Equal(t, "convert: a preview of pythagoras.gif could not be rendered within the decode limits", err.Error())
		require.NotNil(t, cleanup)
		require.Len(t, previews, 1)
		assert.Equal(t, "rendition.jpg", filepath.Base(previews[0]))
		cleanup()
		assert.Equal(t, before, tempPreviewDirs(t, conf))
	})
	t.Run("Video", func(t *testing.T) {
		if !conf.FFmpegEnabled() {
			t.Skip("FFmpeg must be enabled")
		}

		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "earth.mov"))
		require.NoError(t, err)

		if jsonName, jsonErr := mediaFile.ExifToolJsonName(); jsonErr == nil && !fs.FileExists(jsonName) {
			t.Cleanup(func() { _ = os.Remove(jsonName) })
		}

		start := time.Now()
		preview, cleanup, err := singlePreview(t, converter, mediaFile)
		require.NoError(t, err)
		t.Logf("video preview created in %s", time.Since(start))

		require.NotNil(t, cleanup)
		assert.FileExists(t, preview)
		cleanup()
		assert.NoDirExists(t, filepath.Dir(preview))
	})
	t.Run("VideoPreviewOffset", func(t *testing.T) {
		// A video is screened on the frame its preview is taken from at indexing, which depends on its duration.
		if !conf.FFmpegEnabled() || conf.DisableExifTool() {
			t.Skip("FFmpeg and ExifTool must be enabled")
		}

		fileName := filepath.Join(t.TempDir(), "long.mp4")
		// #nosec G204 -- arguments are the configured FFmpeg binary, fixed values, and a test file path.
		require.NoError(t, exec.Command(conf.FFmpegBin(), "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=1:d=70",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", fileName).Run())

		argsLog := filepath.Join(t.TempDir(), "args.log")
		origBin := conf.Options().FFmpegBin
		conf.Options().FFmpegBin = writeScript(t, "ffmpeg", "echo \"$@\" >> '"+argsLog+"'; exec '"+conf.FFmpegBin()+"' \"$@\"")
		t.Cleanup(func() { conf.Options().FFmpegBin = origBin })

		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		require.NoFileExists(t, jsonName)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		preview, cleanup, err := singlePreview(t, NewConvert(conf), mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		assert.FileExists(t, preview)
		cleanup()
		require.FileExists(t, jsonName, "the import reuses the cached ExifTool JSON")

		// The import reads the duration from the same cached ExifTool JSON and builds the same command.
		imported, err := NewMediaFile(fileName)
		require.NoError(t, err)
		require.NoError(t, imported.CreateExifToolJson(NewConvert(conf)))
		require.Greater(t, imported.Duration(), time.Minute)
		cmds, _, err := NewConvert(conf).JpegConvertCmds(imported, filepath.Join(t.TempDir(), "preview.jpg"), "")
		require.NoError(t, err)
		require.NotEmpty(t, cmds)
		var offsets []string
		for i, arg := range cmds[0].Cmd.Args {
			if arg == "-ss" && i+1 < len(cmds[0].Cmd.Args) {
				offsets = append(offsets, cmds[0].Cmd.Args[i+1])
			}
		}
		require.Contains(t, offsets, encode.PreviewTimeOffset(imported.Duration()))
		args, err := os.ReadFile(argsLog) //nolint:gosec // test log in a temporary directory
		require.NoError(t, err)
		for _, offset := range offsets {
			assert.Contains(t, string(args), "-ss "+offset)
		}
		assert.NotContains(t, string(args), "-ss "+encode.PreviewTimeOffset(0))
		assert.NotContains(t, string(args), "-ss "+encode.PreviewTimeOffset(5*time.Minute), "no other offsets with a duration")
	})
	t.Run("VideoExportStopped", func(t *testing.T) {
		// An export that does not finish leaves time for the previews, which are then rendered at every offset.
		if testing.Short() {
			t.Skip("skipping test in short mode, since it waits for half of the screening budget")
		} else if !conf.FFmpegEnabled() || conf.DisableExifTool() {
			t.Skip("FFmpeg and ExifTool must be enabled")
		}

		fileName := filepath.Join(t.TempDir(), "export-stopped.mp4")
		// #nosec G204 -- arguments are the configured FFmpeg binary, fixed values, and a test file path.
		require.NoError(t, exec.Command(conf.FFmpegBin(), "-loglevel", "error", "-f", "lavfi", "-i", "color=c=green:s=32x32:r=1:d=70",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", fileName).Run())

		origBin, origLimit := conf.Options().ExifToolBin, uploadPreviewLimit
		conf.Options().ExifToolBin = writeScript(t, "exiftool", "exec sleep 30")
		uploadPreviewLimit = 3 * time.Second
		t.Cleanup(func() {
			conf.Options().ExifToolBin = origBin
			uploadPreviewLimit = origLimit
		})

		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		defer cleanup()
		var names []string
		for _, preview := range previews {
			names = append(names, filepath.Base(preview))
		}
		assert.Equal(t, []string{"rendition.jpg", "offset-1.jpg", "offset-2.jpg"}, names)
	})
	t.Run("VideoExportFailed", func(t *testing.T) {
		// A video whose metadata cannot be exported is also screened at the other preview offsets.
		if !conf.FFmpegEnabled() || conf.DisableExifTool() {
			t.Skip("FFmpeg and ExifTool must be enabled")
		}

		fileName := filepath.Join(t.TempDir(), "export-failed.mp4")
		// #nosec G204 -- arguments are the configured FFmpeg binary, fixed values, and a test file path.
		require.NoError(t, exec.Command(conf.FFmpegBin(), "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=32x32:r=1:d=70",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", fileName).Run())

		origBin := conf.Options().ExifToolBin
		conf.Options().ExifToolBin = writeScript(t, "exiftool", "exit 1")
		t.Cleanup(func() { conf.Options().ExifToolBin = origBin })

		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		defer cleanup()
		var names []string
		for _, preview := range previews {
			names = append(names, filepath.Base(preview))
		}
		assert.Equal(t, []string{"rendition.jpg", "offset-1.jpg", "offset-2.jpg"}, names, "offsets within the 70 s stream")
		assert.NoFileExists(t, jsonName)
	})
	t.Run("AnimatedGif", func(t *testing.T) {
		// An animated GIF is screened on its first frame, which indexing converts to its preview too.
		if !conf.FFmpegEnabled() {
			t.Skip("FFmpeg must be enabled to create the test file")
		}

		fileName := filepath.Join(t.TempDir(), "animated.gif")
		// #nosec G204 -- arguments are the configured FFmpeg binary, fixed values, and a test file path.
		require.NoError(t, exec.Command(conf.FFmpegBin(), "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=32x32:r=1:d=5",
			"-f", "lavfi", "-i", "color=c=blue:s=32x32:r=1:d=70", "-filter_complex", "[0:v][1:v]concat=n=2:v=1", fileName).Run())

		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		preview, cleanup, err := singlePreview(t, NewConvert(conf), mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		defer cleanup()
		screened := centerColor(t, preview)
		assert.Greater(t, screened.R, screened.B, "first frame")

		indexed, err := NewConvert(conf).ToImage(mediaFile, true)
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(indexed.FileName()) })
		shown := centerColor(t, indexed.FileName())
		assert.Greater(t, shown.R, shown.B, "the preview indexing creates shows the first frame too")
	})
	t.Run("VideoExifToolError", func(t *testing.T) {
		// A video whose ExifTool JSON cannot be read is still screened, also at the other offsets.
		if !conf.FFmpegEnabled() || conf.DisableExifTool() {
			t.Skip("FFmpeg and ExifTool must be enabled")
		}

		origBin := conf.Options().ExifToolBin
		conf.Options().ExifToolBin = writeScript(t, "exiftool", `echo '["x"]'`)
		t.Cleanup(func() { conf.Options().ExifToolBin = origBin })

		fileName := filepath.Join(t.TempDir(), "json-error.mp4")
		// #nosec G204 -- arguments are the configured FFmpeg binary, fixed values, and a test file path.
		require.NoError(t, exec.Command(conf.FFmpegBin(), "-loglevel", "error", "-f", "lavfi", "-i", "color=c=yellow:s=32x32:r=1:d=70",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", fileName).Run())

		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		defer cleanup()
		var names []string
		for _, preview := range previews {
			names = append(names, filepath.Base(preview))
		}
		assert.Equal(t, []string{"rendition.jpg", "offset-1.jpg", "offset-2.jpg"}, names)
	})
	t.Run("VideoExifToolDisabled", func(t *testing.T) {
		// Without ExifTool, indexing takes the preview of a video at the start, so only that frame is screened.
		if !conf.FFmpegEnabled() {
			t.Skip("FFmpeg must be enabled")
		}

		origDisable := conf.Options().DisableExifTool
		conf.Options().DisableExifTool = true
		t.Cleanup(func() { conf.Options().DisableExifTool = origDisable })

		fileName := filepath.Join(t.TempDir(), "no-exiftool.mp4")
		// #nosec G204 -- arguments are the configured FFmpeg binary, fixed values, and a test file path.
		require.NoError(t, exec.Command(conf.FFmpegBin(), "-loglevel", "error", "-f", "lavfi", "-i", "color=c=white:s=32x32:r=1:d=70",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", fileName).Run())

		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		previews, cleanup, err := NewConvert(conf).TempPreviews(mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		defer cleanup()
		require.Len(t, previews, 1)
		assert.Equal(t, "rendition.jpg", filepath.Base(previews[0]))
	})
	t.Run("RawWithoutExifToolJson", func(t *testing.T) {
		// Files that are neither videos nor possibly animated get no ExifTool JSON for screening.
		if conf.DisableExifTool() {
			t.Skip("ExifTool must be enabled")
		}

		// The embedded preview is enough to screen the file, so it is not developed.
		opt := *conf.Options()
		conf.Options().DisableDarktable = true
		conf.Options().DisableRawTherapee = true
		t.Cleanup(func() { *conf.Options() = opt })

		fileName := filepath.Join(t.TempDir(), "raw.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		f, err := os.OpenFile(fileName, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // test file in a temporary directory
		require.NoError(t, err)
		_, err = f.WriteString("RawWithoutExifToolJson")
		require.NoError(t, err)
		require.NoError(t, f.Close())

		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		previews, cleanup, _ := NewConvert(conf).TempPreviews(mediaFile)
		if cleanup != nil {
			cleanup()
		}
		require.NotEmpty(t, previews)
		assert.NoFileExists(t, jsonName)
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

		preview, cleanup, err := singlePreview(t, converter, mediaFile)
		require.NoError(t, err)
		require.NotNil(t, cleanup)
		assert.FileExists(t, preview)
		assert.Regexp(t, `^embedded-\d\.jpg$`, filepath.Base(preview))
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

		previews, cleanup, err := converter.tempPreviews(mediaFile, nil)
		require.Error(t, err)
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		assert.Empty(t, previews)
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

		previews, cleanup, err := converter.tempPreviews(mediaFile, NewConvertBudget(time.Millisecond))
		require.True(t, converter.cmdMutex.TryLock(), "the converter mutex must be released")
		converter.cmdMutex.Unlock()
		require.Error(t, err)
		assert.True(t, errors.Is(err, proc.ErrTimeout))
		assert.NotContains(t, err.Error(), "/")
		assert.Empty(t, previews)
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

		_, cleanup, err := singlePreview(t, converter, mediaFile)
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

		_, cleanup, err := singlePreview(t, converter, mediaFile)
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
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.False(t, limited)
		assert.FileExists(t, renditionName)
		assert.NoFileExists(t, previewName)
	})
	t.Run("StdoutAboveLimit", func(t *testing.T) {
		// A JPEG on stdout above the output limit fails the candidate, and the next one is tried.
		largeName, err := filepath.Abs(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		smallName, err := filepath.Abs(filepath.Join("..", "thumb", "testdata", "example.jpg"))
		require.NoError(t, err)
		large, err := os.Stat(largeName)
		require.NoError(t, err)
		small, err := os.Stat(smallName)
		require.NoError(t, err)
		require.Less(t, small.Size(), large.Size())
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		marker := filepath.Join(t.TempDir(), "ran")
		cmds := testPreviewCmds("cat '"+largeName+"'", "touch '"+marker+"'; cat '"+smallName+"'")
		rendered, _ := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, large.Size()-1)
		assert.True(t, rendered)
		assert.FileExists(t, marker)
		assert.FileExists(t, renditionName)
	})
	t.Run("StderrFlood", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("head -c 1000000 /dev/zero | tr '\\0' 'a' >&2; cat '" + jpegName + "'")
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.False(t, limited)
		assert.FileExists(t, renditionName)
	})
	t.Run("StderrRejectedAfterFlood", func(t *testing.T) {
		// A rejection printed at the end of a long stderr still discards the output.
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		marker := filepath.Join(t.TempDir(), "ran")
		cmds := testPreviewCmds("head -c 1000000 /dev/zero | tr '\\0' 'a' >&2; echo 'Cannot use camera white balance.' >&2; cat '"+jpegName+"'", "touch '"+marker+"'")
		cmds[0] = cmds[0].WithStderrRejection("Cannot use camera white balance")
		rendered, _ := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.False(t, rendered)
		assert.FileExists(t, marker)
	})
	t.Run("RemovesPartialOutput", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds(
			"printf partial > '"+previewName+"'; exit 1",
			"cat '"+jpegName+"'",
		)
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.False(t, limited)
	})
	t.Run("RemovesUndecodableOutput", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds(
			"printf partial > '"+previewName+"'",
			"cat '"+jpegName+"'",
		)
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.False(t, limited)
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
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.False(t, limited)
		assert.FileExists(t, marker, "a preview that cannot be rendered must not end the search")
		assert.FileExists(t, renditionName)
	})
	t.Run("DecodeLimit", func(t *testing.T) {
		// Output refused by the decode limits is reported, so the other candidates cannot clear the file.
		progressiveName, err := filepath.Abs(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		maxScans := fs.MaxJpegScans
		fs.MaxJpegScans = 1
		t.Cleanup(func() { fs.MaxJpegScans = maxScans })
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '"+progressiveName+"'", "cat '"+jpegName+"'")
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.True(t, limited)
		assert.FileExists(t, renditionName)
	})
	t.Run("DecodeBudget", func(t *testing.T) {
		progressiveName, err := filepath.Abs(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		maxBytes := fs.MaxDecodeBytes
		fs.MaxDecodeBytes = 1 << 20
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '"+progressiveName+"'", "cat '"+jpegName+"'")
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.True(t, limited)
	})
	t.Run("StdoutNotJpeg", func(t *testing.T) {
		pngName, err := filepath.Abs(filepath.Join("..", "thumb", "testdata", "example.png"))
		require.NoError(t, err)
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '" + pngName + "'")
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.False(t, rendered)
		assert.False(t, limited)
		assert.NoFileExists(t, renditionName)
	})
	t.Run("NoUsableOutput", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("printf invalid", "exit 1")
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.False(t, rendered)
		assert.False(t, limited)
	})
	t.Run("EmptyEnv", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '" + jpegName + "'")
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.True(t, rendered)
		assert.False(t, limited)
		assert.NotNil(t, cmds[0].Cmd.Env, "commands must not inherit the process environment")
		assert.Empty(t, cmds[0].Cmd.Env)
	})
	t.Run("StderrRejected", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		cmds := testPreviewCmds("cat '"+jpegName+"'; echo unsupported >&2", "exit 1")
		cmds[0].WithStderrRejection("unsupported")
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", NewConvertBudget(time.Minute), nil, MaxPreviewOutputBytes)
		assert.False(t, rendered)
		assert.False(t, limited)
	})
	t.Run("BudgetExhausted", func(t *testing.T) {
		previewName := filepath.Join(t.TempDir(), "preview.jpg")
		renditionName := filepath.Join(filepath.Dir(previewName), "rendition.jpg")
		marker := filepath.Join(t.TempDir(), "ran")
		cmds := testPreviewCmds("sleep 5", "touch '"+marker+"'; cat '"+jpegName+"'")
		budget := NewConvertBudget(200 * time.Millisecond)
		rendered, limited := previewFromCmds(cmds, previewName, renditionName, "test.raw", budget, nil, MaxPreviewOutputBytes)
		assert.False(t, rendered)
		assert.False(t, limited)
		assert.True(t, budget.Exhausted())
		assert.NoFileExists(t, marker, "no candidate may run once the budget is used up")
	})
}

// TestConvert_RelatedXmps verifies that sidecars are resolved from the files the import groups with a RAW file.
func TestConvert_RelatedXmps(t *testing.T) {
	conf := config.TestConfig()
	converter := NewConvert(conf)
	setup := func(t *testing.T, names ...string) *MediaFile {
		t.Helper()
		dir := t.TempDir()
		fileName := filepath.Join(dir, "raw.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		for _, name := range names {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("<x:xmpmeta/>"), 0o600))
		}
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		return mediaFile
	}
	baseNames := func(fileNames []string) (result []string) {
		for _, fileName := range fileNames {
			result = append(result, filepath.Base(fileName))
		}
		return result
	}
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, []string{"raw.xmp"}, baseNames(converter.relatedXmps(setup(t, "raw.xmp"))))
	})
	t.Run("PairedFirst", func(t *testing.T) {
		assert.Equal(t, []string{"raw.dng.xmp", "raw.xmp"}, baseNames(converter.relatedXmps(setup(t, "raw.dng.xmp", "raw.xmp"))))
		assert.Equal(t, []string{"raw.xmp", "raw.a.xmp"}, baseNames(converter.relatedXmps(setup(t, "raw.a.xmp", "raw.xmp"))))
	})
	t.Run("None", func(t *testing.T) {
		assert.Empty(t, converter.relatedXmps(setup(t)))
	})
	t.Run("NotRelated", func(t *testing.T) {
		assert.Empty(t, converter.relatedXmps(setup(t, "RAW.xmp")))
	})
}

// TestWriteEmptyXmp verifies that the sidecar without edits is written to the given folder.
func TestWriteEmptyXmp(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := t.TempDir()
		fileName, err := writeEmptyXmp(dir)
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, "empty.xmp"), fileName)
		data, err := os.ReadFile(fileName) //nolint:gosec // test file in a temporary directory
		require.NoError(t, err)
		assert.Contains(t, string(data), `darktable:history_end="0"`)
		assert.NotContains(t, string(data), "rdf:li", "the history has no entries")
	})
	t.Run("MissingFolder", func(t *testing.T) {
		_, err := writeEmptyXmp(filepath.Join(t.TempDir(), "missing"))
		assert.Error(t, err)
	})
}

// TestSplitCmds verifies that the candidates running the named program are separated from the others.
func TestSplitCmds(t *testing.T) {
	cmds := NewConvertCmds()
	cmds = append(cmds, NewConvertCmd(exec.Command("/usr/bin/darktable-cli", "in.dng", "out.jpg")))
	cmds = append(cmds, NewConvertCmd(exec.Command("/usr/bin/exiftool", "-b", "-JpgFromRaw", "in.dng")))
	cmds = append(cmds, NewConvertCmd(exec.Command("/usr/bin/magick", "in.tif", "out.jpg")))
	cmds = append(cmds, NewConvertCmd(exec.Command("/usr/bin/exiftool", "-b", "-PreviewImage", "in.dng")))
	t.Run("Split", func(t *testing.T) {
		matching, other := splitCmds(cmds, "/usr/local/bin/exiftool")
		require.Len(t, matching, 2)
		assert.Contains(t, matching[0].String(), "-JpgFromRaw")
		assert.Contains(t, matching[1].String(), "-PreviewImage")
		require.Len(t, other, 2)
		assert.Equal(t, "darktable-cli", filepath.Base(other[0].Cmd.Path))
		assert.Equal(t, "magick", filepath.Base(other[1].Cmd.Path))
	})
	t.Run("NoBin", func(t *testing.T) {
		matching, other := splitCmds(cmds, "")
		assert.Empty(t, matching)
		assert.Len(t, other, 4)
	})
}

// TestConvert_CmdEnv verifies that conversion commands get the configured cache and library paths.
func TestConvert_CmdEnv(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		env := NewConvert(conf).cmdEnv("")
		require.Len(t, env, 2)
		assert.Equal(t, "HOME="+conf.CmdCachePath(), env[0])
		assert.Equal(t, "LD_LIBRARY_PATH="+conf.CmdLibPath(), env[1])
	})
	t.Run("TempDir", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		env := NewConvert(conf).cmdEnv("/tmp/convert-123")
		require.Len(t, env, 4)
		assert.Equal(t, "MAGICK_TEMPORARY_PATH=/tmp/convert-123", env[2])
		assert.Equal(t, "TMPDIR=/tmp/convert-123", env[3])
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
		preview, cleanup, err := singlePreview(t, converter, mediaFile)
		require.NoError(t, err)
		t.Cleanup(cleanup)
		rendition, err := model.File(preview, 0)
		require.NoError(t, err)
		assert.True(t, rendition.IsUnsafe())
	})
	t.Run("RawEmbeddedPreview", func(t *testing.T) {
		// The embedded preview of a RAW file is classified as well as the developed image.
		if !conf.RawEnabled() || conf.DisableExifTool() {
			t.Skip("RAW conversion and ExifTool must be enabled")
		}

		fileName := filepath.Join(t.TempDir(), "embedded.dng")
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
		unsafeName, err := filepath.Abs(filepath.Join("..", "ai", "nsfw", "testdata", "hentai_2.jpg"))
		require.NoError(t, err)
		// #nosec G204 -- test command with fixed arguments.
		cmd := exec.Command(conf.ExifToolBin(), "-q", "-overwrite_original", "-PreviewImage<="+unsafeName, fileName)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)

		previews, cleanup, err := converter.TempPreviews(mediaFile)
		require.NoError(t, err)
		t.Cleanup(cleanup)
		require.Len(t, previews, 2)
		embedded, err := model.File(previews[0], 0)
		require.NoError(t, err)
		developed, err := model.File(previews[1], 0)
		require.NoError(t, err)
		assert.True(t, embedded.IsUnsafe())
		assert.False(t, developed.IsUnsafe())
	})
	for name, unsafe := range map[string]bool{"hentai_2.jpg": true, "cat_brown.jpg": false, "beach_sand.jpg": false} {
		t.Run(name, func(t *testing.T) {
			mediaFile, err := NewMediaFile(filepath.Join("..", "ai", "nsfw", "testdata", name))
			require.NoError(t, err)
			preview, cleanup, err := singlePreview(t, converter, mediaFile)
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

// TestPreviewOffsetDurations verifies that the durations cover every preview offset a video may get.
func TestPreviewOffsetDurations(t *testing.T) {
	covered := map[string]bool{encode.PreviewSeekOffset(0) + encode.PreviewTimeOffset(0): true}

	for _, d := range previewOffsetDurations {
		covered[encode.PreviewSeekOffset(d)+encode.PreviewTimeOffset(d)] = true
	}

	for d := time.Duration(0); d <= 24*time.Hour; d += 500 * time.Millisecond {
		key := encode.PreviewSeekOffset(d) + encode.PreviewTimeOffset(d)
		require.True(t, covered[key], "offset for %s is not screened", d)
	}

	assert.Len(t, covered, len(previewOffsetDurations)+1, "each duration gives another offset")
}

// centerColor returns the color of the pixel in the center of a JPEG file.
func centerColor(t *testing.T, fileName string) color.RGBA {
	t.Helper()
	f, err := os.Open(fileName) //nolint:gosec // test file in a temporary directory
	require.NoError(t, err)
	defer f.Close()
	img, err := jpeg.Decode(f)
	require.NoError(t, err)
	b := img.Bounds()
	r, g, bl, a := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(bl >> 8), A: uint8(a >> 8)} //nolint:gosec // 16-bit to 8-bit
}

// TestConvert_previewCmds verifies that vector graphics are screened from the PNG preview indexing renders.
func TestConvert_previewCmds(t *testing.T) {
	conf := config.TestConfig()
	converter := NewConvert(conf)
	dir := t.TempDir()

	t.Run("Svg", func(t *testing.T) {
		if !conf.VectorEnabled() {
			t.Skip("vector graphics support must be enabled")
		}
		mediaFile, err := NewMediaFile(filepath.Join("testdata", "agpl.svg"))
		require.NoError(t, err)
		cmds, previewName, _, err := converter.previewCmds(mediaFile, dir, "")
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, "preview.png"), previewName)
		require.Len(t, cmds, 1)
		assert.Equal(t, filepath.Base(conf.RsvgConvertBin()), filepath.Base(cmds[0].Cmd.Path))
	})
	t.Run("Image", func(t *testing.T) {
		if !conf.ImageMagickEnabled() && !conf.ExifToolEnabled() {
			t.Skip("ImageMagick or ExifTool must be enabled")
		}
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "purple.tiff"))
		require.NoError(t, err)
		_, previewName, _, err := converter.previewCmds(mediaFile, dir, "")
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, "preview.jpg"), previewName)
	})
}
