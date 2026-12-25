package photoprism

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/raw"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media/projection"
)

func TestConvert_ToImage(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cnf := config.TestConfig()
	initErr := cnf.InitializeTestData()
	assert.NoError(t, initErr)
	convert := NewConvert(cnf)
	samplesPath := cnf.SamplesPath()

	t.Run("Video", func(t *testing.T) {
		fileName := filepath.Join(cnf.SamplesPath(), "gopher-video.mp4")
		outputName := filepath.Join(cnf.SidecarPath(), cnf.SamplesPath(), "gopher-video.mp4.jpg")

		_ = os.Remove(outputName)

		assert.Truef(t, fs.FileExists(fileName), "input file does not exist: %s", fileName)

		mf, err := NewMediaFile(fileName)

		if err != nil {
			t.Fatal(err)
		}

		img, err := convert.ToImage(mf, false)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, img.FileName(), outputName)
		assert.Truef(t, fs.FileExists(img.FileName()), "output file does not exist: %s", img.FileName())

		t.Logf("video metadata: %+v", img.MetaData())

		_ = os.Remove(outputName)
	})
	t.Run("JpegXL", func(t *testing.T) {
		if cnf.JpegXLDecoderBin() == "" {
			t.Skip("djxl must be available for the JPEG XL conversion path")
		}

		fileName := filepath.Join(cnf.SamplesPath(), "dice.jxl")
		outputName := filepath.Join(cnf.SidecarPath(), cnf.SamplesPath(), "dice.jxl.jpg")

		_ = os.Remove(outputName)

		mf, err := NewMediaFile(fileName)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, mf.IsJpegXL())

		img, err := convert.ToImage(mf, false)

		if err != nil {
			t.Fatal(err)
		}

		// With djxl available the native libvips path is skipped (some builds
		// mis-render JPEG XL); the djxl-produced preview must be decodable.
		assert.Equal(t, outputName, img.FileName())
		assert.True(t, img.IsPreviewImage())
		assert.NoError(t, thumb.Verify(img.FileName()))

		_ = os.Remove(outputName)
	})
	t.Run("Raw", func(t *testing.T) {
		jpegFilename := filepath.Join(cnf.ImportPath(), "fern_green.jpg")

		assert.Truef(t, fs.FileExists(jpegFilename), "file does not exist: %s", jpegFilename)

		t.Logf("Testing RAW to JPEG convert with %s", jpegFilename)

		mf, err := NewMediaFile(jpegFilename)

		if err != nil {
			t.Fatal(err)
		}

		imageJpeg, err := convert.ToImage(mf, false)

		if err != nil {
			t.Fatal(err)
		}

		infoJpeg := imageJpeg.MetaData()

		assert.Equal(t, jpegFilename, imageJpeg.fileName)

		assert.Equal(t, "Canon EOS 7D", infoJpeg.CameraModel)

		rawFilename := filepath.Join(cnf.ImportPath(), "raw", "IMG_2567.CR2")
		jpgFilename := filepath.Join(cnf.SidecarPath(), cnf.ImportPath(), "raw/IMG_2567.CR2.jpg")

		t.Logf("Testing RAW to JPEG convert with %s", rawFilename)

		rawMediaFile, err := NewMediaFile(rawFilename)

		if err != nil {
			t.Fatalf("%s for %s", err.Error(), rawFilename)
		}

		imageRaw, err := convert.ToImage(rawMediaFile, false)

		if err != nil {
			t.Fatalf("%s for %s", err.Error(), rawFilename)
		}

		assert.True(t, fs.FileExists(jpgFilename), "Primary file was not found - is Darktable installed?")

		if imageRaw == nil {
			t.Fatal("imageRaw is nil")
		}

		assert.NotEqual(t, rawFilename, imageRaw.fileName)

		infoRaw := imageRaw.MetaData()

		assert.Equal(t, "Canon EOS 6D", infoRaw.CameraModel)

		_ = os.Remove(jpgFilename)
	})
	t.Run("RawEmbeddedPreviewOrientation", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
		}

		disableRaw := cnf.Options().DisableRaw
		cnf.Options().DisableRaw = true
		rawFile := filepath.Join(cnf.OriginalsPath(), "portrait-preview-orientation.dng")

		t.Cleanup(func() {
			cnf.Options().DisableRaw = disableRaw
			_ = os.Remove(rawFile)
		})

		require.NoError(t, fs.Copy(filepath.Join(samplesPath, "canon_eos_6d.dng"), rawFile, true))
		// #nosec G204 -- arguments are the configured ExifTool binary and a test fixture path.
		require.NoError(t, exec.Command(cnf.ExifToolBin(), "-q", "-overwrite_original", "-n", "-Orientation=8", rawFile).Run())

		rawMediaFile, err := NewMediaFile(rawFile)
		require.NoError(t, err)
		assert.Equal(t, 8, rawMediaFile.Orientation())

		preview, err := convert.ToImage(rawMediaFile, true)
		require.NoError(t, err)
		t.Cleanup(func() { _ = preview.Remove() })
		assert.Equal(t, 8, preview.Orientation())
		info, err := os.Stat(preview.FileName())
		require.NoError(t, err)
		assert.Equal(t, info.Size(), preview.FileSize(), "the returned preview must describe the tagged file")

		img, err := thumb.Open(preview.FileName(), preview.Orientation())
		require.NoError(t, err)
		assert.Less(t, img.Bounds().Dx(), img.Bounds().Dy(), "preview must render in portrait orientation")
	})
	t.Run("RawEmbeddedPreviewKeepsOwnOrientation", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
		}

		disableRaw := cnf.Options().DisableRaw
		cnf.Options().DisableRaw = true
		rawFile := filepath.Join(cnf.OriginalsPath(), "preview-keeps-orientation.dng")

		t.Cleanup(func() {
			cnf.Options().DisableRaw = disableRaw
			_ = os.Remove(rawFile)
		})

		require.NoError(t, fs.Copy(filepath.Join(samplesPath, "canon_eos_6d.dng"), rawFile, true))
		setExifOrientationTag(t, cnf, rawFile, "8")

		rawMediaFile, err := NewMediaFile(rawFile)
		require.NoError(t, err)
		require.Equal(t, 8, rawMediaFile.Orientation())

		// The stub returns an embedded preview that carries an Orientation tag of its own.
		tagged := extractTestPreview(t, cnf, filepath.Join(t.TempDir(), "tagged.jpg"))
		setExifOrientationTag(t, cnf, tagged, "3")
		useExifToolStub(t, cnf, fmt.Sprintf("case \" $* \" in *\" -PreviewImage \"*) exec /bin/cat '%s';; esac\nexec '%s' \"$@\"\n", tagged, cnf.ExifToolBin()))

		preview, err := convert.ToImage(rawMediaFile, true)
		require.NoError(t, err)
		t.Cleanup(func() { _ = preview.Remove() })
		assert.Equal(t, "3", exifOrientationTag(t, cnf, preview.FileName()))
		assert.Equal(t, 3, preview.Orientation())
	})
	t.Run("RawEmbeddedPreviewOrientationWriteFails", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
		}

		disableRaw := cnf.Options().DisableRaw
		cnf.Options().DisableRaw = true
		rawFile := filepath.Join(cnf.OriginalsPath(), "preview-orientation-fails.dng")

		t.Cleanup(func() {
			cnf.Options().DisableRaw = disableRaw
			_ = os.Remove(rawFile)
		})

		require.NoError(t, fs.Copy(filepath.Join(samplesPath, "canon_eos_6d.dng"), rawFile, true))
		setExifOrientationTag(t, cnf, rawFile, "8")

		rawMediaFile, err := NewMediaFile(rawFile)
		require.NoError(t, err)
		require.Equal(t, 8, rawMediaFile.Orientation())

		// The stub refuses every orientation write and runs ExifTool for anything else.
		useExifToolStub(t, cnf, fmt.Sprintf("for a; do case \"$a\" in -Orientation=*) echo 'write refused' >&2; exit 1;; esac; done\nexec '%s' \"$@\"\n", cnf.ExifToolBin()))

		preview, err := convert.ToImage(rawMediaFile, true)
		require.NoError(t, err, "a failed orientation write must keep the preview")
		t.Cleanup(func() { _ = preview.Remove() })
		assert.True(t, preview.IsJpeg())
		assert.Empty(t, exifOrientationTag(t, cnf, preview.FileName()))
		assert.Equal(t, 1, preview.Orientation())
		leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(preview.FileName()), "*_exiftool_tmp"))
		assert.Empty(t, leftovers)
		staged, _ := filepath.Glob(filepath.Join(filepath.Dir(preview.FileName()), "."+filepath.Base(preview.FileName())+".*"))
		assert.Empty(t, staged)
	})
	t.Run("RawEmbeddedPreviewTaggedBeforePublishing", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
		}

		disableRaw := cnf.Options().DisableRaw
		cnf.Options().DisableRaw = true
		rawFile := filepath.Join(cnf.OriginalsPath(), "preview-tagged-before-publishing.dng")

		t.Cleanup(func() {
			cnf.Options().DisableRaw = disableRaw
			_ = os.Remove(rawFile)
		})

		require.NoError(t, fs.Copy(filepath.Join(samplesPath, "canon_eos_6d.dng"), rawFile, true))
		setExifOrientationTag(t, cnf, rawFile, "8")

		rawMediaFile, err := NewMediaFile(rawFile)
		require.NoError(t, err)
		require.Equal(t, 8, rawMediaFile.Orientation())

		imageName, err := fs.FileName(rawFile, cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
		require.NoError(t, err)

		// The stub refuses the orientation write once the preview is visible under its final name.
		useExifToolStub(t, cnf, fmt.Sprintf("for a; do case \"$a\" in -Orientation=*) [ -e '%s' ] && { echo 'published' >&2; exit 1; };; esac; done\nexec '%s' \"$@\"\n", imageName, cnf.ExifToolBin()))

		preview, err := convert.ToImage(rawMediaFile, true)
		require.NoError(t, err)
		t.Cleanup(func() { _ = preview.Remove() })
		assert.Equal(t, imageName, preview.FileName())
		assert.Equal(t, "8", exifOrientationTag(t, cnf, preview.FileName()))
	})
	t.Run("RawEmbeddedPreviewUndecodableFallsBack", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
		}

		disableRaw := cnf.Options().DisableRaw
		cnf.Options().DisableRaw = true
		rawFile := filepath.Join(cnf.OriginalsPath(), "preview-undecodable-falls-back.dng")

		t.Cleanup(func() {
			cnf.Options().DisableRaw = disableRaw
			_ = os.Remove(rawFile)
		})

		require.NoError(t, fs.Copy(filepath.Join(samplesPath, "canon_eos_6d.dng"), rawFile, true))
		setExifOrientationTag(t, cnf, rawFile, "8")

		rawMediaFile, err := NewMediaFile(rawFile)
		require.NoError(t, err)

		// The stub returns a JPEG header followed by zeros for -JpgFromRaw, which passes the MIME sniff only.
		bogus := filepath.Join(t.TempDir(), "bogus.jpg")
		require.NoError(t, os.WriteFile(bogus, append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 1024)...), 0o600))
		useExifToolStub(t, cnf, fmt.Sprintf("case \" $* \" in *\" -JpgFromRaw \"*) exec /bin/cat '%s';; esac\nexec '%s' \"$@\"\n", bogus, cnf.ExifToolBin()))

		preview, err := convert.ToImage(rawMediaFile, true)
		require.NoError(t, err)
		t.Cleanup(func() { _ = preview.Remove() })
		assert.Equal(t, "8", exifOrientationTag(t, cnf, preview.FileName()))
		require.NoError(t, thumb.Verify(preview.FileName()))
		staged, _ := filepath.Glob(filepath.Join(filepath.Dir(preview.FileName()), "."+filepath.Base(preview.FileName())+".*"))
		assert.Empty(t, staged)
	})
	t.Run("RawEmbeddedPreviewWrittenDirectly", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
		}

		disableRaw := cnf.Options().DisableRaw
		cnf.Options().DisableRaw = true
		rawFile := filepath.Join(cnf.OriginalsPath(), "preview-written-directly.dng")

		t.Cleanup(func() {
			cnf.Options().DisableRaw = disableRaw
			_ = os.Remove(rawFile)
		})

		require.NoError(t, fs.Copy(filepath.Join(samplesPath, "canon_eos_6d.dng"), rawFile, true))
		setExifOrientationTag(t, cnf, rawFile, "8")

		rawMediaFile, err := NewMediaFile(rawFile)
		require.NoError(t, err)
		require.Equal(t, 8, rawMediaFile.Orientation())

		imageName, err := fs.FileName(rawFile, cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
		require.NoError(t, err)

		// The stub writes the untagged preview to the target file itself instead of to stdout.
		untagged := extractTestPreview(t, cnf, filepath.Join(t.TempDir(), "untagged.jpg"))
		useExifToolStub(t, cnf, fmt.Sprintf("case \" $* \" in *\" -JpgFromRaw \"*) exec /bin/cp '%s' '%s';; esac\nexec '%s' \"$@\"\n", untagged, imageName, cnf.ExifToolBin()))

		preview, err := convert.ToImage(rawMediaFile, true)
		require.NoError(t, err)
		t.Cleanup(func() { _ = preview.Remove() })
		assert.Equal(t, imageName, preview.FileName())
		assert.Empty(t, exifOrientationTag(t, cnf, preview.FileName()), "a file written by the command itself is not tagged")
	})
	t.Run("Svg", func(t *testing.T) {
		svgFile := fs.Abs("./testdata/agpl.svg")

		mediaFile, err := NewMediaFile(svgFile)

		t.Logf("svg: %s", mediaFile.FileName())

		if err != nil {
			t.Fatal(err)
		}

		imageFile, err := convert.ToImage(mediaFile, false)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("jpeg: %s", imageFile.FileName())

		_ = imageFile.Remove()
	})
	t.Run("SvgReplacesJpegPreview", func(t *testing.T) {
		if !cnf.VectorEnabled() {
			t.Skip("vector graphics support must be enabled")
		}

		dir := filepath.Join(cnf.OriginalsPath(), "svg-replace")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		t.Cleanup(func() { _ = os.RemoveAll(dir) })

		svgName := filepath.Join(dir, "agpl.svg")
		require.NoError(t, fs.Copy(fs.Abs("./testdata/agpl.svg"), svgName, false))
		mediaFile, err := NewMediaFile(svgName)
		require.NoError(t, err)

		// A JPEG preview in the sidecar folder, as older versions rendered with ImageMagick.
		jpegName, _ := fs.FileName(svgName, cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
		require.NoError(t, fs.Copy("testdata/flash.jpg", jpegName, false))
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(jpegName)) })

		imageFile, err := convert.ToImage(mediaFile, true)
		require.NoError(t, err)
		t.Cleanup(func() { _ = imageFile.Remove() })

		assert.Equal(t, fs.ExtPng, fs.LowerExt(imageFile.FileName()))
		assert.NoFileExists(t, jpegName)
	})
	t.Run("SvgWithVectorsDisabled", func(t *testing.T) {
		svgFile := fs.Abs("./testdata/agpl.svg")

		cnf.Options().DisableVectors = true

		mediaFile, err := NewMediaFile(svgFile)

		t.Logf("svg: %s", mediaFile.FileName())

		if err != nil {
			t.Fatal(err)
		}

		imageFile, err := convert.ToImage(mediaFile, false)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Nil(t, imageFile)

		cnf.Options().DisableVectors = false

	})
	t.Run("Webp", func(t *testing.T) {
		webpFile := fs.Abs("./testdata/windows95.webp")

		mediaFile, err := NewMediaFile(webpFile)

		t.Logf("webp: %s", mediaFile.FileName())

		if err != nil {
			t.Fatal(err)
		}

		imageFile, err := convert.ToImage(mediaFile, false)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("jpeg: %s", imageFile.FileName())

		_ = imageFile.Remove()
	})
	t.Run("JpegXL", func(t *testing.T) {
		if !cnf.JpegXLEnabled() {
			t.Skip("JPEG XL support requires libvips or djxl")
		}

		jxlFile := filepath.Join(samplesPath, "dice.jxl")

		mediaFile, err := NewMediaFile(jxlFile)
		if err != nil {
			t.Fatal(err)
		}

		imageFile, err := convert.ToImage(mediaFile, false)
		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, fs.FileExists(imageFile.FileName()))
		assert.Equal(t, fs.ImageJpeg, imageFile.FileType())
		assert.Greater(t, imageFile.Width(), 0)
		assert.Greater(t, imageFile.Height(), 0)

		_ = imageFile.Remove()
	})
	t.Run("Layered16BitTiff", func(t *testing.T) {
		tiffFile := filepath.Join(samplesPath, "layered-16bit-small.tif")

		mediaFile, err := NewMediaFile(tiffFile)
		if err != nil {
			t.Fatal(err)
		}

		imageFile, err := convert.ToImage(mediaFile, false)
		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, fs.FileExists(imageFile.FileName()))
		assert.Equal(t, fs.ImageJpeg, imageFile.FileType())
		assert.Greater(t, imageFile.Width(), 0)
		assert.Greater(t, imageFile.Height(), 0)

		_ = imageFile.Remove()
	})
	t.Run("PsdWithoutImageMagick", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available for PSD preview fallback")
		}

		psdFile := filepath.Join(samplesPath, "photoshop-standard-small.psd")
		cnf.Options().DisableImageMagick = true
		t.Cleanup(func() {
			cnf.Options().DisableImageMagick = false
		})

		mediaFile, err := NewMediaFile(psdFile)
		if err != nil {
			t.Fatal(err)
		}

		imageFile, err := convert.ToImage(mediaFile, false)
		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, fs.FileExists(imageFile.FileName()))
		assert.Equal(t, fs.ImageJpeg, imageFile.FileType())
		assert.Greater(t, imageFile.Width(), 0)
		assert.Greater(t, imageFile.Height(), 0)
		assert.Less(t, imageFile.Width(), mediaFile.Width())
		assert.Less(t, imageFile.Height(), mediaFile.Height())

		_ = imageFile.Remove()
	})
	t.Run("DoNotConvertThumb", func(t *testing.T) {
		thumbFile := fs.Abs("./testdata/animated-earth.thm")

		mediaFile, err := NewMediaFile(thumbFile)

		t.Logf("svg: %s", mediaFile.FileName())

		if err != nil {
			t.Fatal(err)
		}

		imageFile, err := convert.ToImage(mediaFile, false)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Nil(t, imageFile)
	})
}

func TestConvert_JpegConvertCmds(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be available for PSD preview fallback")
	}

	cnf.Options().DisableImageMagick = true
	t.Cleanup(func() {
		cnf.Options().DisableImageMagick = false
	})

	convert := NewConvert(cnf)
	psdFile := filepath.Join(cnf.SamplesPath(), "photoshop-standard-small.psd")
	jpegFile := filepath.Join(cnf.SamplesPath(), "photoshop-standard-small.jpg")

	mediaFile, err := NewMediaFile(psdFile)
	if err != nil {
		t.Fatal(err)
	}

	cmds, useMutex, err := convert.JpegConvertCmds(mediaFile, jpegFile, "")
	if err != nil {
		t.Fatal(err)
	}

	assert.False(t, useMutex)
	assert.NotEmpty(t, cmds)

	found := false
	for _, cmd := range cmds {
		if strings.Contains(cmd.String(), "-PhotoshopThumbnail") {
			found = true
			break
		}
	}

	assert.True(t, found)
}

// TestConvert_JpegConvertCmds_Insp verifies that an Insta360 .insp photo emits the FFmpeg v360
// dewarp as its highest-priority command and tags the equirectangular output for the sphere viewer.
func TestConvert_JpegConvertCmds_Insp(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to dewarp .insp files")
	}

	convert := NewConvert(cnf)

	mediaFile, err := NewMediaFile("testdata/insta360.insp")
	if err != nil {
		t.Fatal(err)
	}

	cmds, _, err := convert.JpegConvertCmds(mediaFile, "insta360.insp.jpg", "")
	if err != nil {
		t.Fatal(err)
	}

	assert.NotEmpty(t, cmds)
	first := cmds[0]
	assert.Contains(t, first.String(), "v360=input=dfisheye:output=e")
	assert.NotContains(t, first.String(), "roll=180")
	assert.True(t, first.Projection.Equal(projection.Equirectangular.String()))
	assert.True(t, first.VerifyImage)

	oneRS, err := NewMediaFile(oneRSInspFixture(t, t.TempDir(), "camera.insp"))
	require.NoError(t, err)
	oneRSCmds, _, err := convert.JpegConvertCmds(oneRS, "camera.insp.jpg", "")
	require.NoError(t, err)
	require.NotEmpty(t, oneRSCmds)
	assert.Contains(t, oneRSCmds[0].String(), "v360=input=dfisheye:output=e:ih_fov=190:iv_fov=190:roll=180")
}

// TestConvert_JpegConvertCmds_Insta360Pair verifies paired-lens poster generation.
func TestConvert_JpegConvertCmds_Insta360Pair(t *testing.T) {
	cnf := config.TestConfig()
	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to dewarp paired INSV files")
	}

	t.Run("Pair", func(t *testing.T) {
		dir := t.TempDir()
		leftName, rightName := filepath.Join(dir, insta360StackLeft), filepath.Join(dir, insta360StackRight)
		writeInsta360StackMedia(t, cnf, dir, insta360StackLeft)
		writeInsta360StackMedia(t, cnf, dir, insta360StackRight)
		left, err := NewMediaFile(leftName)
		require.NoError(t, err)

		cmds, _, err := NewConvert(cnf).JpegConvertCmds(left, filepath.Join(dir, "poster.jpg"), "")
		require.NoError(t, err)
		require.NotEmpty(t, cmds)

		assert.Contains(t, cmds[0].String(), "-f mov -i "+leftName+" -f mov -i "+rightName)
		assert.Contains(t, cmds[0].String(), "hstack=inputs=2:shortest=1,v360=input=dfisheye:output=e")
		assert.True(t, cmds[0].Projection.Equal(projection.Equirectangular.String()))
	})
	t.Run("RightLensTypeMismatch", func(t *testing.T) {
		dir := t.TempDir()
		leftName := filepath.Join(dir, insta360StackLeft)
		writeInsta360StackMedia(t, cnf, dir, insta360StackLeft)
		rightName := filepath.Join(dir, insta360StackRight)
		writeInsta360Photo(t, cnf, rightName, "320x320")
		left, err := NewMediaFile(leftName)
		require.NoError(t, err)
		require.True(t, FindInsta360Capture(left).ValidPair(), "the capture is still grouped")

		cmds, _, err := NewConvert(cnf).JpegConvertCmds(left, filepath.Join(dir, "poster.jpg"), "")
		require.NoError(t, err)
		require.NotEmpty(t, cmds)

		for _, cmd := range cmds {
			assert.NotContains(t, cmd.String(), rightName)
			assert.NotContains(t, cmd.String(), "v360")
		}
	})
}

// TestConvert_JpegConvertCmds_Insta360DualStream verifies that both streams are stacked before
// dewarping, and that the file is never dewarped as a single side-by-side frame.
func TestConvert_JpegConvertCmds_Insta360DualStream(t *testing.T) {
	cnf := config.TestConfig()
	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to dewarp two-stream INSV files")
	}

	dir := t.TempDir()
	f := newInsta360StreamFile(t, dir, "VID_20240415_213145_00_035.insv")

	// Metadata may report the size of both lenses side by side.
	f.width, f.height = 128, 64
	require.True(t, f.DualFisheyeLayout())

	cmds, _, err := NewConvert(cnf).JpegConvertCmds(f, filepath.Join(dir, "poster.jpg"), "")
	require.NoError(t, err)
	require.NotEmpty(t, cmds)

	assert.Contains(t, cmds[0].String(), "[0:v:1][0:v:0]hstack=inputs=2:shortest=1,v360=input=dfisheye:output=e")
	assert.True(t, cmds[0].Projection.Equal(projection.Equirectangular.String()))

	for _, cmd := range cmds[1:] {
		assert.NotContains(t, cmd.String(), "v360")
	}
}

// TestConvert_JpegConvertCmds_Insta360LensCodedPhotos verifies that photos with lens codes are not combined.
func TestConvert_JpegConvertCmds_Insta360LensCodedPhotos(t *testing.T) {
	cnf := config.TestConfig()
	dir := t.TempDir()
	leftName := writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_00_008.insp", "testdata/flash.jpg")
	rightName := writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_10_008.insp", "testdata/flash.jpg")
	left, err := NewMediaFile(leftName)
	require.NoError(t, err)
	require.Nil(t, FindInsta360Capture(left))

	// The photo is converted exactly as it would be without the other file.
	paired, _, err := NewConvert(cnf).JpegConvertCmds(left, filepath.Join(dir, "preview.jpg"), "")
	require.NoError(t, err)
	require.NoError(t, os.Remove(rightName))
	single, _, err := NewConvert(cnf).JpegConvertCmds(left, filepath.Join(dir, "preview.jpg"), "")
	require.NoError(t, err)

	require.Equal(t, len(single), len(paired))

	for i := range paired {
		assert.NotContains(t, paired[i].String(), rightName)
		assert.Equal(t, single[i].String(), paired[i].String())
	}
}

// TestConvert_writeEquirectangularProjection verifies that the GPano equirectangular tag is
// written so a dewarped derivative is self-describing to external tools.
func TestConvert_writeEquirectangularProjection(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be available to write GPano metadata")
	}

	convert := NewConvert(cnf)

	src, err := NewMediaFile("testdata/insta360.insp.jpg")
	require.NoError(t, err)

	dst := filepath.Join(t.TempDir(), "equirect.jpg")
	require.NoError(t, src.Copy(dst, false))
	require.NoError(t, convert.writeEquirectangularProjection(dst))

	// #nosec G204 -- arguments are the configured ExifTool binary and a temp file path.
	out, err := exec.Command(cnf.ExifToolBin(), "-s3", "-XMP-GPano:ProjectionType", dst).Output()
	require.NoError(t, err)
	assert.Equal(t, "equirectangular", strings.TrimSpace(string(out)))

	t.Run("ExifToolDisabled", func(t *testing.T) {
		cnf.Options().DisableExifTool = true
		t.Cleanup(func() { cnf.Options().DisableExifTool = false })
		// Returns nil (no-op) when ExifTool is unavailable, leaving the file untagged.
		assert.NoError(t, NewConvert(cnf).writeEquirectangularProjection(filepath.Join(t.TempDir(), "x.jpg")))
	})
}

func TestConvert_dewarpFileInPlace(t *testing.T) {
	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	t.Run("Success", func(t *testing.T) {
		if !cnf.FFmpegEnabled() {
			t.Skip("FFmpeg must be available to dewarp")
		}
		dir := t.TempDir()
		dst := copyFixture(t, dir, "df.jpg", "testdata/insta360.insp") // 2:1 dual-fisheye JPEG.
		require.NoError(t, convert.dewarpFileInPlace(dst, projection.DualFisheye, false, 204, 0))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Len(t, entries, 1, "staged output must not leak")
		out, err := NewMediaFile(dst)
		require.NoError(t, err)
		assert.InDelta(t, 2.0, float64(out.AspectRatio()), 0.2) // equirectangular output is ~2:1.
	})
	t.Run("LeavesOtherNamesAlone", func(t *testing.T) {
		if !cnf.FFmpegEnabled() {
			t.Skip("FFmpeg must be available to dewarp")
		}
		dir := t.TempDir()
		dst := copyFixture(t, dir, "df.jpg", "testdata/insta360.insp")
		other := dst + ".dewarp.jpg"
		require.NoError(t, os.WriteFile(other, []byte("KEEP"), fs.ModeFile))
		require.NoError(t, convert.dewarpFileInPlace(dst, projection.DualFisheye, false, 204, 0))
		data, err := os.ReadFile(other) //nolint:gosec // test file in a temporary folder
		require.NoError(t, err)
		assert.True(t, string(data) == "KEEP", "other files must be left unchanged")
	})
	t.Run("NoOutput", func(t *testing.T) {
		if !cnf.FFmpegEnabled() {
			t.Skip("FFmpeg must be available to dewarp")
		}
		dir := t.TempDir()
		dst := filepath.Join(dir, "df.jpg")
		require.NoError(t, os.WriteFile(dst, []byte("not an image"), fs.ModeFile))
		assert.Error(t, convert.dewarpFileInPlace(dst, projection.DualFisheye, false, 204, 0))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Len(t, entries, 1, "staged output must be removed")
	})
	t.Run("SymlinkRefused", func(t *testing.T) {
		dir := t.TempDir()
		src := copyFixture(t, dir, "df.jpg", "testdata/insta360.insp")
		link := filepath.Join(dir, "link.jpg")
		require.NoError(t, os.Symlink(src, link))
		assert.Error(t, convert.dewarpFileInPlace(link, projection.DualFisheye, false, 204, 0))
		assert.True(t, fs.IsSymlink(link))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Len(t, entries, 2)
	})
	t.Run("SingleFisheye", func(t *testing.T) {
		if !cnf.FFmpegEnabled() {
			t.Skip("FFmpeg must be available to dewarp")
		}
		dir := t.TempDir()
		dst := copyFixture(t, dir, "fisheye.jpg", "testdata/flash.jpg")
		require.NoError(t, convert.dewarpFileInPlace(dst, projection.Fisheye, false, 204, 0))
		out, err := NewMediaFile(dst)
		require.NoError(t, err)
		assert.InDelta(t, 2.0, float64(out.AspectRatio()), 0.2)
	})
	t.Run("StackedDualFisheye", func(t *testing.T) {
		if !cnf.FFmpegEnabled() {
			t.Skip("FFmpeg must be available to dewarp")
		}
		dst := filepath.Join(t.TempDir(), "stacked.jpg")
		// #nosec G204 -- arguments are the configured FFmpeg binary, a fixture, and a temp path.
		cmd := exec.Command(cnf.FFmpegBin(), "-hide_banner", "-loglevel", "error", "-y", "-i", "testdata/flash.jpg", "-filter_complex", "[0:v][0:v]vstack=inputs=2[v]", "-map", "[v]", dst)
		require.NoError(t, cmd.Run())
		require.NoError(t, convert.dewarpFileInPlace(dst, projection.DualFisheye, true, 204, 180))
		out, err := NewMediaFile(dst)
		require.NoError(t, err)
		assert.InDelta(t, 2.0, float64(out.AspectRatio()), 0.2)
	})
	t.Run("FFmpegDisabled", func(t *testing.T) {
		cnf.Options().DisableFFmpeg = true
		t.Cleanup(func() { cnf.Options().DisableFFmpeg = false })
		err := NewConvert(cnf).dewarpFileInPlace(filepath.Join(t.TempDir(), "x.jpg"), projection.DualFisheye, false, 204, 0)
		assert.Error(t, err)
	})
}

func TestConvert_fisheyeFov(t *testing.T) {
	cnf := config.TestConfig()
	// Deliberately not a value CameraFisheyeFov returns, so the fallback cases below cannot
	// pass by accident when the per-camera lookup fails.
	cnf.Options().FFmpegFisheyeFov = 175
	t.Cleanup(func() { cnf.Options().FFmpegFisheyeFov = 0 })
	convert := NewConvert(cnf)

	t.Run("NilFallsBackToConfig", func(t *testing.T) {
		assert.Equal(t, 175, convert.fisheyeFov(nil))
	})
	t.Run("NoCameraFallsBackToConfig", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		require.NoError(t, err)
		assert.Equal(t, 175, convert.fisheyeFov(f))
	})
	t.Run("PerCamera", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available")
		}
		dir := t.TempDir()
		f, err := NewMediaFile(dngFixture(t, dir, "insta360.dng", true)) // Make=Insta360, Model=Insta360 X4.
		require.NoError(t, err)
		assert.Equal(t, 190, convert.fisheyeFov(f))
	})
	t.Run("OneRSInspMetadata", func(t *testing.T) {
		f, err := NewMediaFile(oneRSInspFixture(t, t.TempDir(), "camera.insp"))
		require.NoError(t, err)
		assert.Equal(t, 190, convert.fisheyeFov(f))
	})
	t.Run("OneRSInsvTrailer", func(t *testing.T) {
		f, err := NewMediaFile(oneRSInsvFixture(t, t.TempDir(), "camera.insv"))
		require.NoError(t, err)
		assert.Equal(t, 190, convert.fisheyeFov(f))
	})
}

// TestConvert_fisheyeRoll verifies that only supported OneRS fisheye originals are corrected.
func TestConvert_fisheyeRoll(t *testing.T) {
	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	t.Run("Nil", func(t *testing.T) {
		assert.Equal(t, 0, convert.fisheyeRoll(nil))
	})
	t.Run("UnknownInsp", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insp")
		require.NoError(t, err)
		assert.Equal(t, 0, convert.fisheyeRoll(f))
	})
	t.Run("OneRSInsv", func(t *testing.T) {
		f, err := NewMediaFile(oneRSInsvFixture(t, t.TempDir(), "camera.insv"))
		require.NoError(t, err)
		assert.Equal(t, 180, convert.fisheyeRoll(f))
	})
	t.Run("LensCodedPhotos", func(t *testing.T) {
		dir := t.TempDir()
		// Only the other photo identifies the camera, so a roll could only come from pairing them.
		payload, err := os.ReadFile("testdata/flash.jpg")
		require.NoError(t, err)
		payload = append(payload, append([]byte{0x12, 0x0e}, []byte("Insta360 OneRS")...)...)
		// #nosec G703 -- the destination directory and filename are controlled by the test.
		require.NoError(t, os.WriteFile(filepath.Join(dir, "IMG_20220625_140410_00_008.insp"), payload, fs.ModeFile))
		right, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_10_008.insp", "testdata/flash.jpg"))
		require.NoError(t, err)
		require.Nil(t, FindInsta360Capture(right))
		assert.Equal(t, 0, convert.fisheyeRoll(right))
	})
	t.Run("OneRSSquareInsv", func(t *testing.T) {
		f, err := NewMediaFile(oneRSInsvFixture(t, t.TempDir(), "camera.insv"))
		require.NoError(t, err)
		f.width = 3072
		f.height = 3072
		assert.Equal(t, 0, convert.fisheyeRoll(f))
	})
	t.Run("Insta360Dng", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available")
		}
		f, err := NewMediaFile(dngFixture(t, t.TempDir(), "insta360.dng", true))
		require.NoError(t, err)
		assert.Equal(t, 0, convert.fisheyeRoll(f))
	})
	t.Run("OneRSDng", func(t *testing.T) {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available")
		}
		dst := dngFixture(t, t.TempDir(), "insta360.dng", true)
		// #nosec G204 -- arguments are the configured ExifTool binary and a temp file path.
		require.NoError(t, exec.Command(cnf.ExifToolBin(), "-q", "-overwrite_original", "-Make=Arashi Vision", "-Model=Insta360 OneRS", dst).Run())
		f, err := NewMediaFile(dst)
		require.NoError(t, err)
		assert.Equal(t, 180, convert.fisheyeRoll(f))
	})
}

// TestConvert_JpegConvertCmds_RawEmbeddedPreview verifies that RAW inputs emit
// ExifTool embedded-preview extraction commands (largest-first) ordered after the
// RAW developers (Darktable and RawTherapee), so an unsupported camera falls back
// to the camera-rendered JPEG instead of a wrong-color demosaic.
func TestConvert_JpegConvertCmds_RawEmbeddedPreview(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
	}

	convert := NewConvert(cnf)
	dir := t.TempDir()
	rawFile := dngFixture(t, dir, "portrait.dng", false)
	jpegFile := filepath.Join(dir, "portrait.dng.jpg")

	// #nosec G204 -- arguments are the configured ExifTool binary and a temp file path.
	require.NoError(t, exec.Command(cnf.ExifToolBin(), "-q", "-overwrite_original", "-n", "-Orientation=6", rawFile).Run())

	mediaFile, err := NewMediaFile(rawFile)
	if err != nil {
		t.Fatal(err)
	}

	require.Equal(t, 6, mediaFile.Orientation())

	cmds, _, err := convert.JpegConvertCmds(mediaFile, jpegFile, "")
	if err != nil {
		t.Fatal(err)
	}

	assert.NotEmpty(t, cmds)

	// Record the position of each command in the priority-ordered list.
	jpgFromRaw, previewImage, rawTherapee := -1, -1, -1
	var rawTherapeeCmd *ConvertCmd
	for i, cmd := range cmds {
		s := cmd.String()
		switch {
		case jpgFromRaw < 0 && strings.Contains(s, "-JpgFromRaw"):
			jpgFromRaw = i
		case previewImage < 0 && strings.Contains(s, "-PreviewImage"):
			previewImage = i
		case rawTherapee < 0 && strings.Contains(s, filepath.Base(cnf.RawTherapeeBin())):
			rawTherapee = i
			rawTherapeeCmd = cmd
		}
	}

	assert.GreaterOrEqual(t, jpgFromRaw, 0, "expected a -JpgFromRaw extraction command")
	assert.GreaterOrEqual(t, previewImage, 0, "expected a -PreviewImage extraction command")
	assert.Less(t, jpgFromRaw, previewImage, "JpgFromRaw must be tried before PreviewImage")
	assert.Equal(t, 6, cmds[jpgFromRaw].SourceOrientation, "JpgFromRaw must carry the RAW orientation")
	assert.Equal(t, 6, cmds[previewImage].SourceOrientation, "PreviewImage must carry the RAW orientation")
	for i, cmd := range cmds {
		if i != jpgFromRaw && i != previewImage {
			assert.Zero(t, cmd.SourceOrientation, "only the embedded-preview extractions carry the RAW orientation: %s", cmd.String())
		}
	}
	if cnf.RawTherapeeEnabled() {
		assert.GreaterOrEqual(t, rawTherapee, 0, "expected a RawTherapee command")
		assert.Less(t, rawTherapee, jpgFromRaw, "RawTherapee must be tried before the embedded preview")
		assert.Empty(t, rawTherapeeCmd.RejectStderr, "a non-gated RAW format (.dng) must keep its render, so no stderr rejection is attached")
	}
}

// TestConvert_JpegConvertCmds_FisheyeDngOrientation verifies that the embedded-preview extractions of a
// fisheye DNG carry no source orientation, so the preview reaches the dewarp as extracted.
func TestConvert_JpegConvertCmds_FisheyeDngOrientation(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
	}

	convert := NewConvert(cnf)

	for name, tags := range map[string][]string{
		"Insta360": {"-Make=Insta360", "-Model=Insta360 X4"},
		"Theta":    {"-Make=RICOH", "-Model=RICOH THETA Z1"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			rawFile := dngFixture(t, dir, "fisheye.dng", false)
			args := append([]string{"-q", "-overwrite_original", "-n", "-Orientation=8"}, append(tags, rawFile)...)

			// #nosec G204 -- arguments are the configured ExifTool binary, fixed tags, and a temp file path.
			require.NoError(t, exec.Command(cnf.ExifToolBin(), args...).Run())

			mediaFile, err := NewMediaFile(rawFile)
			require.NoError(t, err)
			require.True(t, mediaFile.FisheyeDng())
			require.Equal(t, 8, mediaFile.Orientation())

			cmds, _, err := convert.JpegConvertCmds(mediaFile, filepath.Join(dir, "fisheye.dng.jpg"), "")
			require.NoError(t, err)

			extractions := 0
			for _, cmd := range cmds {
				if s := cmd.String(); strings.Contains(s, "-JpgFromRaw") || strings.Contains(s, "-PreviewImage") {
					extractions++
				}
				assert.Zero(t, cmd.SourceOrientation, cmd.String())
			}
			assert.Equal(t, 2, extractions, "expected the -JpgFromRaw and -PreviewImage extraction commands")
		})
	}
}

// TestConvert_JpegConvertCmds_DiscardRenderGate verifies that the RawTherapee stderr rejection is
// attached only for formats in the discard set (raw.DiscardRenderOnWarning, e.g. CR3), so a magenta
// CR3 falls back to its embedded preview, while formats RawTherapee alone can decode (e.g. .raw/.kdc)
// keep their render.
func TestConvert_JpegConvertCmds_DiscardRenderGate(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.RawTherapeeEnabled() {
		t.Skip("RawTherapee must be available for the discard-render gate")
	}

	convert := NewConvert(cnf)
	dir := t.TempDir()

	cases := []struct {
		name, ext string
		gated     bool
	}{
		{"Cr3", ".cr3", true},
		{"Raw", ".raw", false},
		{"Kdc", ".kdc", false},
		{"Cr2", ".cr2", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rawFile := filepath.Join(dir, "sample"+tc.ext)
			if err := os.WriteFile(rawFile, []byte("raw"), fs.ModeFile); err != nil {
				t.Fatal(err)
			}

			mediaFile, err := NewMediaFile(rawFile)
			if err != nil {
				t.Fatal(err)
			}
			assert.True(t, mediaFile.IsRaw(), "%s must be recognized as RAW", tc.ext)

			cmds, _, err := convert.JpegConvertCmds(mediaFile, rawFile+".jpg", "")
			if err != nil {
				t.Fatal(err)
			}

			var rtCmd *ConvertCmd
			for _, cmd := range cmds {
				if filepath.Base(cmd.Cmd.Path) == filepath.Base(cnf.RawTherapeeBin()) {
					rtCmd = cmd
					break
				}
			}

			if rtCmd == nil {
				t.Fatalf("expected a RawTherapee command for %s", tc.ext)
			}

			if tc.gated {
				assert.Contains(t, rtCmd.RejectStderr, raw.WhiteBalanceError, "%s is gated, so its render must be rejected on a decode warning", tc.ext)
			} else {
				assert.Empty(t, rtCmd.RejectStderr, "%s is not gated, so its render must be kept", tc.ext)
			}
		})
	}
}

// TestConvert_JpegConvertCmds_RawDisabled verifies that with RAW conversion disabled (--disable-raw)
// PhotoPrism only extracts an existing embedded preview and never renders the RAW with Darktable or
// RawTherapee.
func TestConvert_JpegConvertCmds_RawDisabled(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be available for the RAW embedded-preview fallback")
	}

	origRaw := cnf.Options().DisableRaw
	cnf.Options().DisableRaw = true
	t.Cleanup(func() {
		cnf.Options().DisableRaw = origRaw
	})

	convert := NewConvert(cnf)
	rawFile := filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng")
	jpegFile := filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng.jpg")

	mediaFile, err := NewMediaFile(rawFile)
	if err != nil {
		t.Fatal(err)
	}

	cmds, _, err := convert.JpegConvertCmds(mediaFile, jpegFile, "")
	if err != nil {
		t.Fatal(err)
	}

	assert.NotEmpty(t, cmds)

	previewImage := false
	for _, cmd := range cmds {
		base := filepath.Base(cmd.Cmd.Path)
		assert.NotEqual(t, "darktable-cli", base, "Darktable must not run when RAW conversion is disabled")
		assert.NotEqual(t, "rawtherapee-cli", base, "RawTherapee must not run when RAW conversion is disabled")
		if strings.Contains(cmd.String(), "-PreviewImage") {
			previewImage = true
		}
	}

	assert.True(t, previewImage, "embedded preview must still be extracted when RAW conversion is disabled")
}

// TestConvert_JpegConvertCmds_DarktableOutputName verifies that unsupported Darktable output names are
// rendered by the next converter.
func TestConvert_JpegConvertCmds_DarktableOutputName(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.DarktableEnabled() {
		t.Skip("Darktable must be available")
	}

	convert := NewConvert(cnf)
	rawFile := filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng")

	mediaFile, err := NewMediaFile(rawFile)
	if err != nil {
		t.Fatal(err)
	}

	darktable := func(cmds ConvertCmds) bool {
		for _, cmd := range cmds {
			if filepath.Base(cmd.Cmd.Path) == "darktable-cli" {
				return true
			}
		}
		return false
	}

	t.Run("Default", func(t *testing.T) {
		cmds, _, cmdErr := convert.JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "canon_eos_6d.dng.jpg"), "")
		require.NoError(t, cmdErr)
		assert.True(t, darktable(cmds))
	})
	t.Run("Unsupported", func(t *testing.T) {
		cmds, _, cmdErr := convert.JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "image$(x).dng.jpg"), "")
		require.NoError(t, cmdErr)
		assert.False(t, darktable(cmds))
		assert.NotEmpty(t, cmds)
	})
}

// TestConvert_JpegConvertCmds_HeifFallback verifies that the documented external
// fallback command is emitted for HEIC and AVIF inputs when libheif tooling
// (heif-dec / heif-convert) is available — see issue #5509.
func TestConvert_JpegConvertCmds_HeifFallback(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.HeifConvertEnabled() {
		t.Skip("heif-dec/heif-convert must be available for the HEIF fallback path")
	}

	convert := NewConvert(cnf)
	heifBin := filepath.Base(cnf.HeifConvertBin())

	cases := []struct {
		name, src, dst string
	}{
		{"Heic", "iphone_15_pro.heic", "iphone_15_pro.heic.jpg"},
		{"Avif", "fox.profile0.8bpc.yuv420.avif", "fox.profile0.8bpc.yuv420.avif.jpg"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcFile := filepath.Join(cnf.SamplesPath(), tc.src)
			dstFile := filepath.Join(cnf.SidecarPath(), cnf.SamplesPath(), tc.dst)

			mediaFile, err := NewMediaFile(srcFile)
			if err != nil {
				t.Fatal(err)
			}

			cmds, useMutex, err := convert.JpegConvertCmds(mediaFile, dstFile, "")
			if err != nil {
				t.Fatal(err)
			}

			assert.False(t, useMutex)
			assert.NotEmpty(t, cmds)

			found := false
			for _, cmd := range cmds {
				s := cmd.String()
				if strings.Contains(s, heifBin) && strings.Contains(s, srcFile) && strings.Contains(s, dstFile) {
					found = true
					break
				}
			}

			assert.True(t, found, "expected a %s fallback command for %s", heifBin, tc.src)
		})
	}
}

// TestConvert_JpegConvertCmds_JpegXLFallback verifies that the external "djxl"
// fallback command is emitted for JPEG XL inputs when the decoder is available,
// so runtimes whose libvips lacks JPEG XL support can still convert these files.
func TestConvert_JpegConvertCmds_JpegXLFallback(t *testing.T) {
	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	if cnf.JpegXLDecoderBin() == "" {
		t.Skip("djxl must be available for the JPEG XL fallback path")
	}

	srcFile := filepath.Join(cnf.SamplesPath(), "dice.jxl")
	dstFile := filepath.Join(t.TempDir(), "dice.jxl.jpg")

	mediaFile, err := NewMediaFile(srcFile)
	if err != nil {
		t.Fatal(err)
	}

	if !mediaFile.IsJpegXL() {
		t.Fatalf("%s not recognized as JPEG XL", srcFile)
	}

	cmds, useMutex, err := convert.JpegConvertCmds(mediaFile, dstFile, "")
	if err != nil {
		t.Fatal(err)
	}

	assert.False(t, useMutex)
	assert.NotEmpty(t, cmds)

	djxlBin := filepath.Base(cnf.JpegXLDecoderBin())
	found := false
	for _, cmd := range cmds {
		s := cmd.String()
		if strings.Contains(s, djxlBin) && strings.Contains(s, srcFile) && strings.Contains(s, dstFile) {
			found = true
			break
		}
	}

	assert.True(t, found, "expected a djxl fallback command for %s", srcFile)
}

func TestConvert_PngConvertCmds(t *testing.T) {
	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	t.Run("SVG", func(t *testing.T) {
		svgFile := fs.Abs("./testdata/agpl.svg")
		pngFile := fs.Abs("./testdata/agpl.png")

		mediaFile, err := NewMediaFile(svgFile)

		t.Logf("svg: %s", mediaFile.FileName())

		if err != nil {
			t.Fatal(err)
		}

		cmds, useMutex, err := convert.PngConvertCmds(mediaFile, pngFile)

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, useMutex)

		assert.NotEmpty(t, cmds)
		assert.True(t, strings.Contains(cmds[0].String(), "rsvg"))

		t.Logf("commands: %#v", cmds)
	})
	t.Run("SvgWithRsvgOnly", func(t *testing.T) {
		if !cnf.ImageMagickEnabled() || !cnf.VectorEnabled() {
			t.Skip("ImageMagick and vector graphics support must be enabled")
		}

		mediaFile, err := NewMediaFile(fs.Abs("./testdata/agpl.svg"))
		require.NoError(t, err)

		cmds, _, err := convert.PngConvertCmds(mediaFile, filepath.Join(t.TempDir(), "agpl.png"))
		require.NoError(t, err)
		require.Len(t, cmds, 1)
		assert.Equal(t, filepath.Base(cnf.RsvgConvertBin()), filepath.Base(cmds[0].Cmd.Path))

		cmds, _, err = convert.JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "agpl.jpg"), "")
		assert.Error(t, err)
		assert.Empty(t, cmds)
	})
	t.Run("SvgContent", func(t *testing.T) {
		if !cnf.RsvgConvertEnabled() {
			t.Skip("rsvg-convert must be enabled")
		}

		const css = "rect { fill: #ff0000 }"
		dir := t.TempDir()
		red, blue, black := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}, color.RGBA{A: 255}

		sibling := image.NewRGBA(image.Rect(0, 0, 8, 8))
		draw.Draw(sibling, sibling.Bounds(), image.NewUniform(red), image.Point{}, draw.Src)
		siblingData := new(bytes.Buffer)
		require.NoError(t, png.Encode(siblingData, sibling))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "sibling.png"), siblingData.Bytes(), fs.ModeFile))

		// svg returns a blue SVG document with an image that covers it.
		svg := func(href, comment string) []byte {
			return []byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="8" height="8">` +
				`<!--` + comment + `--><rect width="8" height="8" fill="#0000ff"/><image width="8" height="8" xlink:href="` + href + `"/></svg>`)
		}

		require.NoError(t, os.WriteFile(filepath.Join(dir, "style.css"), []byte(css), fs.ModeFile))

		// styled returns an SVG document with a black square and the style.
		styled := func(style string) []byte {
			return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><style>` + style + `</style><rect width="8" height="8"/></svg>`)
		}

		embedded := "data:image/png;base64," + base64.StdEncoding.EncodeToString(siblingData.Bytes())
		compressed := new(bytes.Buffer)
		gz := gzip.NewWriter(compressed)
		_, err := gz.Write(svg(embedded, ""))
		require.NoError(t, err)
		require.NoError(t, gz.Close())

		for _, tc := range []struct {
			name     string
			data     []byte
			expected color.RGBA
		}{
			{"sibling.svg", svg("sibling.png", ""), blue},
			{"stylesheet.svg", styled(`@import url("style.css");`), black},
			{"inline-style.svg", styled(css), red},
			{"embedded.svg", svg(embedded, ""), red},
			{"large.svg", svg(embedded, strings.Repeat("x", 200000)), red},
			{"compressed.svg", compressed.Bytes(), red},
		} {
			fileName, pngName := filepath.Join(dir, tc.name), filepath.Join(dir, tc.name+".png")
			require.NoError(t, os.WriteFile(fileName, tc.data, fs.ModeFile))
			mediaFile, mediaErr := NewMediaFile(fileName)
			require.NoError(t, mediaErr)

			cmds, _, cmdErr := convert.PngConvertCmds(mediaFile, pngName)
			require.NoError(t, cmdErr)
			require.Len(t, cmds, 1)
			assert.NotContains(t, cmds[0].Cmd.Args, fileName)
			require.NoError(t, runConvertCmd(cmds[0], NewConvertBudget(time.Minute), nil, dir), tc.name)

			assert.Equal(t, tc.expected, centerColor(t, pngName), tc.name)
		}

		// The linked files are valid, so the expected colors come from the SVG content.
		assert.Equal(t, red, centerColor(t, filepath.Join(dir, "sibling.png")))
	})
	t.Run("MarkupUnderOtherExtensions", func(t *testing.T) {
		if !cnf.ImageMagickEnabled() || !cnf.VectorEnabled() {
			t.Skip("ImageMagick and vector graphics support must be enabled")
		}

		svgData, err := os.ReadFile("./testdata/agpl.svg")
		require.NoError(t, err)

		for _, name := range []string{"agpl.eps", "agpl.ai", "agpl.psd"} {
			fileName := filepath.Join(t.TempDir(), name)
			require.NoError(t, os.WriteFile(fileName, svgData, fs.ModeFile))
			mediaFile, mediaErr := NewMediaFile(fileName)
			require.NoError(t, mediaErr)

			pngCmds, _, _ := convert.PngConvertCmds(mediaFile, filepath.Join(t.TempDir(), "out.png"))
			jpegCmds, _, _ := convert.JpegConvertCmds(mediaFile, filepath.Join(t.TempDir(), "out.jpg"), "")

			for _, c := range append(pngCmds, jpegCmds...) {
				assert.NotEqual(t, filepath.Base(cnf.ImageMagickBin()), filepath.Base(c.Cmd.Path), name)
			}
		}
	})
	t.Run("Raw", func(t *testing.T) {
		// RAW is converted to JPEG, not PNG: no converter command is emitted and the call reports
		// the format as unsupported (see internal/raw/README.md).
		mediaFile, err := NewMediaFile(filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng"))
		if err != nil {
			t.Fatal(err)
		}

		cmds, _, err := convert.PngConvertCmds(mediaFile, filepath.Join(t.TempDir(), "canon_eos_6d.png"))
		assert.Error(t, err)
		assert.Empty(t, cmds)
	})
}

// writeImageMagickFixture renders a small test image into dir and returns its path, so format
// coverage needs no binary media in the repository. A build that cannot write the format cannot
// read it either, so this fails rather than skips and keeps that result visible.
func writeImageMagickFixture(t *testing.T, bin, dir, name string) string {
	t.Helper()

	fileName := filepath.Join(dir, name)

	// #nosec G204 -- arguments are test constants.
	if out, err := exec.Command(bin, "-size", "64x48", "gradient:red-blue", "-depth", "8", fileName).CombinedOutput(); err != nil {
		t.Fatalf("ImageMagick cannot write %s: %s", name, strings.TrimSpace(string(out)))
	}

	return fileName
}

// TestConvert_JpegConvertCmds_ImageMagickFormats verifies that image formats without a dedicated
// converter reach the generic ImageMagick branch, and that the command it builds renders them.
func TestConvert_JpegConvertCmds_ImageMagickFormats(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.ImageMagickEnabled() {
		t.Skip("ImageMagick must be available to render these formats")
	}

	convert := NewConvert(cnf)
	bin := cnf.ImageMagickBin()

	cases := []struct {
		name     string
		fileName string
		fileType fs.Type
	}{
		{"Cineon", "sample.cin", fs.ImageCineon},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			srcName := writeImageMagickFixture(t, bin, dir, tc.fileName)

			mediaFile, err := NewMediaFile(srcName)
			require.NoError(t, err)
			require.Equal(t, tc.fileType, mediaFile.FileType())
			require.True(t, mediaFile.IsImage())
			require.False(t, mediaFile.IsRaw())
			require.False(t, mediaFile.IsVideo())

			jpegName := filepath.Join(dir, tc.fileName+".jpg")
			cmds, useMutex, err := convert.JpegConvertCmds(mediaFile, jpegName, "")
			require.NoError(t, err)
			require.NotEmpty(t, cmds)
			assert.False(t, useMutex)
			assert.Contains(t, cmds[0].String(), bin)

			out, err := cmds[0].Cmd.CombinedOutput()
			require.NoErrorf(t, err, "%s: %s", cmds[0].String(), strings.TrimSpace(string(out)))
			require.True(t, fs.FileExistsNotEmpty(jpegName))

			jpegFile, err := NewMediaFile(jpegName)
			require.NoError(t, err)
			assert.True(t, jpegFile.IsJpeg())
		})
	}
}

func TestConvert_publishImageOutput(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be available")
	}

	convert := NewConvert(cnf)
	data, err := os.ReadFile(extractTestPreview(t, cnf, filepath.Join(t.TempDir(), "preview.jpg")))
	require.NoError(t, err)

	// noSiblings fails the test if the directory holds anything but the published file.
	noSiblings := func(t *testing.T, dir string, published ...string) {
		entries, readErr := os.ReadDir(dir)
		require.NoError(t, readErr)
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		assert.ElementsMatch(t, published, names)
	}

	t.Run("Success", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		c := NewConvertCmd(exec.Command("exiftool")).WithImageVerification().WithSourceOrientation(6)
		require.NoError(t, convert.publishImageOutput(c, data, imageName, nil))
		assert.Equal(t, "6", exifOrientationTag(t, cnf, imageName))
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		maxPixels := fs.MaxImagePixels
		fs.MaxImagePixels = 100
		t.Cleanup(func() { fs.MaxImagePixels = maxPixels })
		err := convert.publishImageOutput(NewConvertCmd(exec.Command("exiftool")), data, imageName, nil)
		fs.MaxImagePixels = maxPixels
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		noSiblings(t, dir)
	})
	t.Run("AboveScanLimit", func(t *testing.T) {
		progressive, readErr := os.ReadFile(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive.jpg"))
		require.NoError(t, readErr)
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		maxScans := fs.MaxJpegScans
		fs.MaxJpegScans = 9
		t.Cleanup(func() { fs.MaxJpegScans = maxScans })
		err := convert.publishImageOutput(NewConvertCmd(exec.Command("exiftool")), progressive, imageName, nil)
		fs.MaxJpegScans = maxScans
		assert.ErrorIs(t, err, fs.ErrImageTooComplex)
		noSiblings(t, dir)
	})
	t.Run("LimitsBeforeVerification", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		maxPixels := fs.MaxImagePixels
		fs.MaxImagePixels = 100
		t.Cleanup(func() { fs.MaxImagePixels = maxPixels })
		err := convert.publishImageOutput(NewConvertCmd(exec.Command("exiftool")).WithImageVerification(), data, imageName, nil)
		fs.MaxImagePixels = maxPixels
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.NotContains(t, err.Error(), "undecodable")
		noSiblings(t, dir)
	})
	t.Run("AboveResolutionLimit", func(t *testing.T) {
		// A preview above the resolution limit is refused from its header, before the verification decodes it,
		// so truncated image data is never reported as undecodable.
		large, readErr := os.ReadFile(writeSizedJpeg(t, 2000, 1500))
		require.NoError(t, readErr)
		large = large[:len(large)/2]
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		limit := cnf.Options().ResolutionLimit
		cnf.Options().ResolutionLimit = 2
		t.Cleanup(func() { cnf.Options().ResolutionLimit = limit })
		err := convert.publishImageOutput(NewConvertCmd(exec.Command("exiftool")).WithImageVerification(), large, imageName, nil)
		cnf.Options().ResolutionLimit = limit
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.ErrorContains(t, err, "(3 / 2 MP)")
		assert.NotContains(t, err.Error(), "undecodable")
		noSiblings(t, dir)
	})
	t.Run("NoSourceOrientation", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		c := NewConvertCmd(exec.Command("exiftool")).WithImageVerification()
		require.NoError(t, convert.publishImageOutput(c, data, imageName, nil))
		assert.Empty(t, exifOrientationTag(t, cnf, imageName))
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("Undecodable", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		c := NewConvertCmd(exec.Command("exiftool")).WithImageVerification().WithSourceOrientation(6)
		assert.Error(t, convert.publishImageOutput(c, append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 1024)...), imageName, nil))
		noSiblings(t, dir)
	})
	t.Run("KeepsExistingFile", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		require.NoError(t, os.WriteFile(imageName, []byte("existing"), 0o600))
		c := NewConvertCmd(exec.Command("exiftool")).WithSourceOrientation(6)
		require.NoError(t, convert.publishImageOutput(c, data, imageName, nil))
		content, readErr := os.ReadFile(imageName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "existing", string(content))
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("ReplacesEmptyFile", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		require.NoError(t, os.WriteFile(imageName, nil, 0o600))
		c := NewConvertCmd(exec.Command("exiftool"))
		require.NoError(t, convert.publishImageOutput(c, data, imageName, nil))
		content, readErr := os.ReadFile(imageName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, data, content)
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("MissingDirectory", func(t *testing.T) {
		c := NewConvertCmd(exec.Command("exiftool"))
		assert.Error(t, convert.publishImageOutput(c, data, filepath.Join(t.TempDir(), "missing", "raw.dng.jpg"), nil))
	})
	t.Run("RefusesSymlink", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		require.NoError(t, os.Symlink(filepath.Join(dir, "target.jpg"), imageName))
		c := NewConvertCmd(exec.Command("exiftool"))
		assert.ErrorIs(t, convert.publishImageOutput(c, data, imageName, nil), os.ErrExist)
		assert.True(t, fs.IsSymlink(imageName))
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("RefusesLiveSymlink", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		target := filepath.Join(dir, "target.jpg")
		require.NoError(t, os.WriteFile(target, []byte("target"), 0o600))
		require.NoError(t, os.Symlink(target, imageName))
		c := NewConvertCmd(exec.Command("exiftool"))
		assert.ErrorIs(t, convert.publishImageOutput(c, data, imageName, nil), os.ErrExist)
		content, readErr := os.ReadFile(target) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "target", string(content))
		noSiblings(t, dir, "raw.dng.jpg", "target.jpg")
	})
	t.Run("RefusesDirectory", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		require.NoError(t, os.Mkdir(imageName, 0o700))
		c := NewConvertCmd(exec.Command("exiftool"))
		assert.ErrorIs(t, convert.publishImageOutput(c, data, imageName, nil), os.ErrExist)
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("BudgetExhausted", func(t *testing.T) {
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		c := NewConvertCmd(exec.Command("exiftool")).WithImageVerification().WithSourceOrientation(6)
		require.NoError(t, convert.publishImageOutput(c, data, imageName, &ConvertBudget{limited: true}))
		content, readErr := os.ReadFile(imageName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, data, content, "the preview is published untagged")
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("SlowWriteStopped", func(t *testing.T) {
		// The stub leaves the temporary file ExifTool would write and blocks until it is stopped.
		useExifToolStub(t, cnf, "for a; do last=$a; done\n: > \"${last}_exiftool_tmp\"\nexec sleep 30\n")
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		c := NewConvertCmd(exec.Command("exiftool")).WithSourceOrientation(6)
		start := time.Now()
		require.NoError(t, convert.publishImageOutput(c, data, imageName, NewConvertBudget(500*time.Millisecond)))
		assert.Less(t, time.Since(start), 10*time.Second)
		content, readErr := os.ReadFile(imageName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, data, content, "the preview is published unchanged")
		noSiblings(t, dir, "raw.dng.jpg")
	})
	t.Run("OrientationWriteFails", func(t *testing.T) {
		// The stub leaves the temporary file ExifTool would write in place of its last argument.
		useExifToolStub(t, cnf, "for a; do last=$a; done\nfor a; do case \"$a\" in -Orientation=*) : > \"${last}_exiftool_tmp\"; exit 1;; esac; done\nexit 1\n")
		dir := t.TempDir()
		imageName := filepath.Join(dir, "raw.dng.jpg")
		c := NewConvertCmd(exec.Command("exiftool")).WithSourceOrientation(6)
		require.NoError(t, convert.publishImageOutput(c, data, imageName, nil))
		content, readErr := os.ReadFile(imageName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, data, content, "the preview is published unchanged")
		noSiblings(t, dir, "raw.dng.jpg")
	})
}

// TestConvert_ToImageLogsFirstAttempt verifies that only the first converter tried for a file is logged at
// info level.
func TestConvert_ToImageLogsFirstAttempt(t *testing.T) {
	cnf := config.NewMinimalTestConfig(t.TempDir())
	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be enabled")
	}

	cnf.Options().DisableDarktable = true
	cnf.Options().DisableRawTherapee = true
	cnf.Options().DisableImageMagick = true
	cnf.Options().DisableSips = true

	dir := t.TempDir()
	fileName := filepath.Join(dir, "canon_eos_6d.dng")
	require.NoError(t, fs.Copy(filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng"), fileName, false))

	mediaFile, err := NewMediaFile(fileName)
	require.NoError(t, err)

	hook := captureLog(t)
	img, err := NewConvert(cnf).ToImage(mediaFile, true)
	require.NoError(t, err)
	require.NotNil(t, img)

	var order []string
	created := false
	for _, entry := range hook.AllEntries() {
		switch {
		case entry.Level == logrus.InfoLevel && strings.Contains(entry.Message, "convert: converting"):
			order = append(order, "info")
		case entry.Level == logrus.DebugLevel && strings.Contains(entry.Message, "convert: trying exiftool"):
			order = append(order, "debug")
		case entry.Level == logrus.InfoLevel && strings.Contains(entry.Message, "created in") && strings.HasSuffix(entry.Message, "(exiftool)"):
			created = true
		}
	}

	assert.Equal(t, []string{"info", "debug"}, order)
	assert.True(t, created)
}

// TestConvert_VipsJpegXL verifies that only JPEG XL files are read with libvips, and only without "djxl".
func TestConvert_VipsJpegXL(t *testing.T) {
	conf := config.TestConfig()
	converter := NewConvert(conf)

	t.Run("Jpeg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join("testdata", "flash.jpg"))
		require.NoError(t, err)
		assert.False(t, converter.vipsJpegXL(mediaFile))
	})
	t.Run("JpegXL", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "dice.jxl"))
		require.NoError(t, err)
		expected := thumb.JpegXLSupported() && conf.JpegXLEnabled() && conf.JpegXLDecoderBin() == ""
		assert.Equal(t, expected, converter.vipsJpegXL(mediaFile))
	})
	t.Run("Disabled", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "dice.jxl"))
		require.NoError(t, err)
		disabled := conf.Options().DisableJpegXL
		conf.Options().DisableJpegXL = true
		t.Cleanup(func() { conf.Options().DisableJpegXL = disabled })
		assert.False(t, converter.vipsJpegXL(mediaFile))
	})
}

func TestConvert_JpegConvertCmds_VideoOffsets(t *testing.T) {
	cnf := config.TestConfig()

	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be enabled")
	}

	convert := NewConvert(cnf)
	fileName := filepath.Join(t.TempDir(), "short.mp4")
	// #nosec G204 -- arguments are the configured FFmpeg binary, fixed values, and a test file path.
	require.NoError(t, exec.Command(cnf.FFmpegBin(), "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=1:d=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", fileName).Run())

	// video returns the video with a declared duration, as its metadata may give one longer than its stream.
	video := func(t *testing.T, d time.Duration) *MediaFile {
		t.Helper()
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		f.MetaData()
		f.metaData.Duration = d
		return f
	}

	t.Run("Short", func(t *testing.T) {
		cmds, _, err := convert.JpegConvertCmds(video(t, 2*time.Second), filepath.Join(t.TempDir(), "preview.jpg"), "")
		require.NoError(t, err)
		ffmpegCmds, _ := splitCmds(cmds, cnf.FFmpegBin())
		assert.Len(t, ffmpegCmds, 1)
	})
	t.Run("Long", func(t *testing.T) {
		cmds, _, err := convert.JpegConvertCmds(video(t, 2*time.Minute), filepath.Join(t.TempDir(), "preview.jpg"), "")
		require.NoError(t, err)
		ffmpegCmds, _ := splitCmds(cmds, cnf.FFmpegBin())
		require.Len(t, ffmpegCmds, 2)
		assert.Contains(t, ffmpegCmds[0].String(), "-ss 00:00:09.000")
		assert.Contains(t, ffmpegCmds[1].String(), "-ss "+encode.PreviewTimeOffset(0))
	})
	t.Run("StreamEndsBeforeOffset", func(t *testing.T) {
		f := video(t, 2*time.Minute)
		img, err := convert.ToImage(f, true)
		require.NoError(t, err)
		require.NotNil(t, img)
		t.Cleanup(func() { _ = os.Remove(img.FileName()) })
		assert.True(t, fs.FileExistsNotEmpty(img.FileName()))
	})
}

// TestConvert_ToImage_SizeRefusal verifies that a size refusal by libvips is final, so no external
// converter creates a preview instead.
func TestConvert_ToImage_SizeRefusal(t *testing.T) {
	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	// The converters that would otherwise create the preview must be available.
	if !cnf.ImageMagickEnabled() || !cnf.HeifConvertEnabled() {
		t.Skip("requires ImageMagick and heif-dec")
	}

	maxPixels := fs.MaxImagePixels
	t.Cleanup(func() { fs.MaxImagePixels = maxPixels })

	for _, name := range []string{"layered-16bit-small.tif", "purple.tiff", "iphone_7.heic", "fox.profile0.8bpc.yuv420.avif"} {
		t.Run(name, func(t *testing.T) {
			srcName := filepath.Join(t.TempDir(), name)
			require.NoError(t, fs.Copy(filepath.Join(cnf.SamplesPath(), name), srcName, false))

			mediaFile, err := NewMediaFile(srcName)
			require.NoError(t, err)

			fs.MaxImagePixels = 100
			imageFile, err := convert.ToImage(mediaFile, false)
			fs.MaxImagePixels = maxPixels

			assert.ErrorIs(t, err, fs.ErrImageTooLarge)
			assert.Nil(t, imageFile)

			previewName, _ := fs.FileName(srcName, cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
			assert.NoFileExists(t, previewName)
		})
	}
	t.Run("UnsupportedTiffHeader", func(t *testing.T) {
		mediaFile, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 25000, 25000))
		require.NoError(t, err)

		fs.MaxImagePixels = 600000000
		imageFile, err := convert.ToImage(mediaFile, false)
		fs.MaxImagePixels = maxPixels

		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Nil(t, imageFile)

		previewName, _ := fs.FileName(mediaFile.FileName(), cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
		assert.NoFileExists(t, previewName)
	})
	t.Run("ExistingPreview", func(t *testing.T) {
		dir := filepath.Join(cnf.OriginalsPath(), "size-refusal")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		t.Cleanup(func() { _ = os.RemoveAll(dir) })

		mediaFile, err := NewMediaFile(writeTiff12Bit(t, dir, 25000, 25000))
		require.NoError(t, err)

		previewName, _ := fs.FileName(mediaFile.FileName(), cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
		require.True(t, strings.HasPrefix(previewName, cnf.SidecarPath()))
		require.NoError(t, fs.Copy("testdata/flash.jpg", previewName, false))
		t.Cleanup(func() { _ = os.Remove(previewName) })

		fs.MaxImagePixels = 600000000
		t.Cleanup(func() { fs.MaxImagePixels = maxPixels })

		// Without force, the existing preview is returned.
		imageFile, err := convert.ToImage(mediaFile, false)
		require.NoError(t, err)
		assert.Equal(t, previewName, imageFile.FileName())

		// With force, the refusal keeps the existing preview.
		imageFile, err = convert.ToImage(mediaFile, true)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Nil(t, imageFile)
		assert.FileExists(t, previewName)
	})
	t.Run("WithinBudget", func(t *testing.T) {
		srcName := filepath.Join(t.TempDir(), "purple.tiff")
		require.NoError(t, fs.Copy(filepath.Join(cnf.SamplesPath(), "purple.tiff"), srcName, false))

		mediaFile, err := NewMediaFile(srcName)
		require.NoError(t, err)

		imageFile, err := convert.ToImage(mediaFile, false)
		require.NoError(t, err)
		assert.FileExists(t, imageFile.FileName())
		_ = imageFile.Remove()
	})
}

func TestConvertCandidateFinal(t *testing.T) {
	t.Run("ResolutionLimit", func(t *testing.T) {
		assert.True(t, convertCandidateFinal(fmt.Errorf("checked (%w)", resolutionLimitError{})))
	})
	t.Run("Busy", func(t *testing.T) {
		assert.True(t, convertCandidateFinal(fmt.Errorf("undecodable (%w)", fs.ErrDecodeBusy)))
	})
	t.Run("Other", func(t *testing.T) {
		assert.False(t, convertCandidateFinal(errors.New("exit status 1")))
		assert.False(t, convertCandidateFinal(fs.ErrImageTooLarge))
	})
}

func TestConvertFallback(t *testing.T) {
	samplesPath := config.TestConfig().SamplesPath()
	failed := errors.New("vips: unable to load")
	tooLarge := fmt.Errorf("%w in image", fs.ErrImageTooLarge)
	busy := fmt.Errorf("%w in image", fs.ErrDecodeBusy)

	t.Run("Fallback", func(t *testing.T) {
		for _, name := range []string{"purple.tiff", "iphone_7.heic", "fox.profile0.8bpc.yuv420.avif", "dice.jxl"} {
			f, err := NewMediaFile(filepath.Join(samplesPath, name))
			require.NoError(t, err)
			assert.True(t, convertFallback(f, failed), name)
			assert.False(t, convertFallback(f, tooLarge), name)
			assert.False(t, convertFallback(f, busy), name)
		}
	})
	t.Run("Webp", func(t *testing.T) {
		f, err := NewMediaFile(fs.Abs("./testdata/windows95.webp"))
		require.NoError(t, err)
		assert.True(t, convertFallback(f, failed))
		assert.False(t, convertFallback(f, tooLarge))
	})
	t.Run("NoFallback", func(t *testing.T) {
		for _, name := range []string{"example.bmp", "example.gif"} {
			f, err := NewMediaFile(filepath.Join(samplesPath, name))
			require.NoError(t, err)
			assert.False(t, convertFallback(f, failed), name)
		}
	})
}

// writeSizedJpeg writes a baseline JPEG of the given size to a temporary folder and returns its name.
func writeSizedJpeg(t *testing.T, width, height int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y += 7 {
		for x := 0; x < width; x += 7 {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255}) //nolint:gosec // test pattern
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	fileName := filepath.Join(t.TempDir(), "sized.jpg")
	require.NoError(t, os.WriteFile(fileName, buf.Bytes(), fs.ModeFile))
	return fileName
}

func TestCheckOutputLimits(t *testing.T) {
	maxPixels := fs.MaxImagePixels
	t.Cleanup(func() { fs.MaxImagePixels = maxPixels })

	t.Run("WithinLimits", func(t *testing.T) {
		assert.NoError(t, checkOutputLimits("testdata/flash.jpg", 0))
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		fs.MaxImagePixels = 100
		assert.ErrorIs(t, checkOutputLimits("testdata/flash.jpg", 0), fs.ErrImageTooLarge)
		fs.MaxImagePixels = maxPixels
	})
	t.Run("AboveScanLimit", func(t *testing.T) {
		maxScans := fs.MaxJpegScans
		fs.MaxJpegScans = 9
		t.Cleanup(func() { fs.MaxJpegScans = maxScans })
		assert.ErrorIs(t, checkOutputLimits(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive.jpg"), 0), fs.ErrImageTooComplex)
		fs.MaxJpegScans = maxScans
	})
	t.Run("AboveDecodeBudget", func(t *testing.T) {
		maxBytes := fs.MaxDecodeBytes
		fs.MaxDecodeBytes = 1
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		assert.ErrorIs(t, checkOutputLimits(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive.jpg"), 0), fs.ErrImageTooLarge)
		fs.MaxDecodeBytes = maxBytes
	})
	t.Run("AboveResolutionLimit", func(t *testing.T) {
		// The header is checked against the resolution limit before anything decodes the image.
		fileName := writeSizedJpeg(t, 2000, 1500)
		err := checkOutputLimits(fileName, 2)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.ErrorContains(t, err, "(3 / 2 MP)")
		assert.NoError(t, checkOutputLimits(fileName, 3))
		assert.NoError(t, checkOutputLimits(fileName, -1))
	})
	t.Run("RoundedMegapixels", func(t *testing.T) {
		// 3.25 MP count as 3 MP, as MediaFile.ExceedsResolution counts them.
		assert.NoError(t, checkOutputLimits(writeSizedJpeg(t, 2600, 1250), 3))
	})
	t.Run("Unreadable", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "broken.jpg")
		require.NoError(t, os.WriteFile(fileName, []byte("not an image"), fs.ModeFile))
		assert.NoError(t, checkOutputLimits(fileName, 1))
	})
}

// TestConvert_ToImage_ResolutionLimit verifies that converter output above the resolution limit is discarded and
// ends the candidate list.
func TestConvert_ToImage_ResolutionLimit(t *testing.T) {
	cnf := config.TestConfig()
	convert := NewConvert(cnf)
	largeName, smallName := writeSizedJpeg(t, 2000, 1500), writeSizedJpeg(t, 1000, 500)

	opt := cnf.Options()
	limit, ffmpegBin, exifToolBin, darktableBin := opt.ResolutionLimit, opt.FFmpegBin, opt.ExifToolBin, opt.DarktableBin
	darktable, rawTherapee, maxPixels := opt.DisableDarktable, opt.DisableRawTherapee, fs.MaxImagePixels
	t.Cleanup(func() {
		opt.ResolutionLimit, opt.FFmpegBin, opt.ExifToolBin, opt.DarktableBin = limit, ffmpegBin, exifToolBin, darktableBin
		opt.DisableDarktable, opt.DisableRawTherapee, fs.MaxImagePixels = darktable, rawTherapee, maxPixels
	})
	opt.ResolutionLimit, opt.DisableRawTherapee = 2, true

	// rawFile returns a copy of a RAW sample, so that no preview exists yet.
	rawFile := func(t *testing.T) *MediaFile {
		srcName := filepath.Join(t.TempDir(), "canon_eos_6d.dng")
		require.NoError(t, fs.Copy(filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng"), srcName, false))
		mf, err := NewMediaFile(srcName)
		require.NoError(t, err)
		return mf
	}

	// exifTool returns an ExifTool stub that writes the JpgFromRaw and PreviewImage files given to stdout.
	exifTool := func(t *testing.T, jpgFromRaw, previewImage string) string {
		return writeScript(t, "exiftool", `case "$*" in *-JpgFromRaw*) f="`+jpgFromRaw+`";; *-PreviewImage*) f="`+previewImage+`";; esac; [ -n "$f" ] && cat "$f"; exit 0`)
	}

	t.Run("DirectOutput", func(t *testing.T) {
		// Darktable writes the target file itself; the ExifTool candidates after it do not run.
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available")
		}
		mf := rawFile(t)
		opt.DisableDarktable = false
		opt.DarktableBin = writeScript(t, "darktable-cli", `for a; do case "$a" in *.jpg) out="$a";; esac; done; cp "`+largeName+`" "$out"`)
		opt.ExifToolBin = exifTool(t, smallName, smallName)
		result, err := convert.ToImage(mf, false)
		opt.DisableDarktable, opt.DarktableBin, opt.ExifToolBin = true, darktableBin, exifToolBin
		assert.Nil(t, result)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.ErrorContains(t, err, "(3 / 2 MP)")
	})
	t.Run("Stdout", func(t *testing.T) {
		// The PreviewImage extraction does not run after the JpgFromRaw output was refused.
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available")
		}
		mf := rawFile(t)
		opt.DisableDarktable = true
		opt.ExifToolBin = exifTool(t, largeName, smallName)
		result, err := convert.ToImage(mf, false)
		opt.ExifToolBin = exifToolBin
		assert.Nil(t, result)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.ErrorContains(t, err, "(3 / 2 MP)")
	})
	t.Run("LaterCandidateWithoutOutput", func(t *testing.T) {
		// The refusal of an earlier candidate is returned when the last one writes nothing.
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool must be available")
		}
		mf := rawFile(t)
		opt.DisableDarktable, opt.ResolutionLimit, fs.MaxImagePixels = true, -1, 100
		opt.ExifToolBin = exifTool(t, largeName, "")
		result, err := convert.ToImage(mf, false)
		opt.ExifToolBin, opt.ResolutionLimit, fs.MaxImagePixels = exifToolBin, 2, maxPixels
		assert.Nil(t, result)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
	})
}

// TestResolutionLimitError verifies the message of the error and that it wraps fs.ErrImageTooLarge.
func TestResolutionLimitError(t *testing.T) {
	err := error(resolutionLimitError{mp: 576, limit: 150})
	assert.ErrorIs(t, err, fs.ErrImageTooLarge)
	assert.Equal(t, fs.ErrImageTooLarge.Error()+" (576 / 150 MP)", err.Error())
	assert.True(t, errors.As(fmt.Errorf("convert: %w", err), &resolutionLimitError{}))
	assert.False(t, errors.As(fs.ErrImageTooLarge, &resolutionLimitError{}))
}

// TestConvert_ToImage_OutputLimits verifies that converter output outside the decode limits is discarded, so
// that no preview is created when every candidate exceeds them.
func TestConvert_ToImage_OutputLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	if !cnf.ExifToolEnabled() {
		t.Skip("ExifTool must be available")
	}

	srcName := filepath.Join(t.TempDir(), "canon_eos_6d.dng")
	require.NoError(t, fs.Copy(filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng"), srcName, false))

	mediaFile, err := NewMediaFile(srcName)
	require.NoError(t, err)

	maxPixels := fs.MaxImagePixels
	fs.MaxImagePixels = 100
	t.Cleanup(func() { fs.MaxImagePixels = maxPixels })

	imageFile, err := convert.ToImage(mediaFile, false)
	fs.MaxImagePixels = maxPixels

	assert.Error(t, err)
	assert.Nil(t, imageFile)

	previewName, _ := fs.FileName(srcName, cnf.SidecarPath(), cnf.OriginalsPath(), fs.ExtJpeg)
	assert.NoFileExists(t, previewName)
}

// TestConvert_ToImage_RemovesTempFolder checks that the folder a converter is given for its temporary
// files is removed with everything in it, also when the converter fails.
func TestConvert_ToImage_RemovesTempFolder(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cnf := config.TestConfig()
	convert := NewConvert(cnf)

	// The stub records the folder it was given, leaves a file there and fails.
	stubDir := t.TempDir()
	stubBin := filepath.Join(stubDir, "ffmpeg")
	record := filepath.Join(stubDir, "tmpdir.txt")
	written := filepath.Join(stubDir, "written.txt")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s' \"$TMPDIR\" > %s\n: > \"${TMPDIR:?}/leftover\" && : > %s\nexit 1\n", transportShellQuote(record), transportShellQuote(written))

	// #nosec G306 -- the script must be executable.
	require.NoError(t, os.WriteFile(stubBin, []byte(script), 0o700))

	orig := cnf.Options().FFmpegBin
	cnf.Options().FFmpegBin = stubBin
	t.Cleanup(func() { cnf.Options().FFmpegBin = orig })

	videoName := filepath.Join(t.TempDir(), "video.mp4")
	require.NoError(t, fs.Copy(filepath.Join(cnf.SamplesPath(), "gopher-video.mp4"), videoName, false))
	mediaFile, err := NewMediaFile(videoName)
	require.NoError(t, err)

	_, err = convert.ToImage(mediaFile, true)
	assert.Error(t, err)

	tempDir, readErr := os.ReadFile(record) //nolint:gosec // test temp directory
	require.NoError(t, readErr)
	require.NotEmpty(t, string(tempDir))
	assert.True(t, strings.HasPrefix(filepath.Base(string(tempDir)), "convert-"))
	assert.FileExists(t, written, "the stub wrote a file into the folder")
	assert.NoDirExists(t, string(tempDir))
}
