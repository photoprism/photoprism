package photoprism

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/media/video"
	"github.com/photoprism/photoprism/pkg/time/tz"
)

func TestMediaFile_HasSidecarJson(t *testing.T) {
	c := config.TestConfig()

	t.Run("False", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, mediaFile.HasSidecarJson())
	})
	t.Run("True", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, mediaFile.HasSidecarJson())
	})
	t.Run("True", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4.json")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, mediaFile.HasSidecarJson())
	})
}

func TestMediaFile_SidecarJsonName(t *testing.T) {
	c := config.TestConfig()

	t.Run("False", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_sand.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", mediaFile.SidecarJsonName())
	})
	t.Run("True", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		assert.Contains(t, mediaFile.SidecarJsonName(), "blue-go-video.mp4.json")
	})
}

func TestMediaFile_NeedsExifToolJson(t *testing.T) {
	c := config.TestConfig()

	// needsJson reports the result for a sample after discarding any cached export.
	// Other tests in this package import the same samples and leave one behind, and
	// the result is derived from whether that file exists.
	needsJson := func(t *testing.T, sampleName string) bool {
		t.Helper()

		mediaFile, err := NewMediaFile(filepath.Join(c.SamplesPath(), sampleName))
		require.NoError(t, err)

		if jsonName, nameErr := mediaFile.ExifToolJsonName(); nameErr == nil {
			require.NoError(t, os.RemoveAll(jsonName))
		}

		return mediaFile.NeedsExifToolJson()
	}

	t.Run("Image", func(t *testing.T) {
		assert.True(t, needsJson(t, "beach_sand.jpg"))
	})
	t.Run("Video", func(t *testing.T) {
		assert.True(t, needsJson(t, "blue-go-video.mp4"))
	})
	t.Run("JsonSidecar", func(t *testing.T) {
		assert.False(t, needsJson(t, "blue-go-video.mp4.json"))
	})
	t.Run("Insta360LensNotVideo", func(t *testing.T) {
		if !c.FFmpegEnabled() {
			t.Skip("FFmpeg must be available to create synthetic capture files")
		}

		dir := t.TempDir()
		writeInsta360StackMedia(t, c, dir, insta360StackLeft)
		writeInsta360LensContent(t, c, filepath.Join(dir, insta360StackRight), "text")

		for name, want := range map[string]bool{insta360StackLeft: true, insta360StackRight: false} {
			mediaFile, err := NewMediaFile(filepath.Join(dir, name))
			require.NoError(t, err)
			if jsonName, nameErr := mediaFile.ExifToolJsonName(); nameErr == nil {
				require.NoError(t, os.RemoveAll(jsonName))
			}
			assert.Equal(t, want, mediaFile.NeedsExifToolJson(), name)
		}
	})
	t.Run("Cached", func(t *testing.T) {
		if !c.ExifToolEnabled() {
			t.Skip("ExifTool must be enabled")
		}

		mediaFile, err := NewMediaFile(filepath.Join(c.SamplesPath(), "beach_sand.jpg"))
		require.NoError(t, err)
		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(jsonName) })
		require.NoError(t, fs.MkdirAll(filepath.Dir(jsonName)))

		for data, needed := range map[string]bool{"": true, "[{\"SourceFile\":": true, "[{}]\n": false} {
			require.NoError(t, os.WriteFile(jsonName, []byte(data), fs.ModeFile))
			assert.Equal(t, needed, mediaFile.NeedsExifToolJson(), data)
		}
	})
}

func TestMediaFile_CreateExifToolJson(t *testing.T) {
	c := config.TestConfig()

	t.Run("BearM2ts", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(c.SamplesPath(), "bear.m2ts"))

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, fs.VideoM2TS, mediaFile.FileType())

		jsonName, err := mediaFile.ExifToolJsonName()

		if err != nil {
			t.Fatal(err)
		}

		if fs.FileExists(jsonName) {
			if err = os.Remove(jsonName); err != nil {
				t.Error(err)
			}
		}

		assert.True(t, mediaFile.NeedsExifToolJson())

		err = mediaFile.CreateExifToolJson(NewConvert(c))

		if err != nil {
			t.Fatal(err)
		}

		data := mediaFile.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, data)

		assert.Equal(t, "0001-01-01 00:00:00 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "0001-01-01 00:00:00 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, video.CodecM2TS, data.Codec)
		assert.Equal(t, 320, data.Width)
		assert.Equal(t, 192, data.Height)
		assert.Equal(t, false, data.Flash)
		assert.Equal(t, "", data.Caption)
		assert.True(t, mediaFile.IsM2TS())
		assert.True(t, mediaFile.IsVideo())
		assert.True(t, mediaFile.HasMediaType(media.Video))
		assert.True(t, mediaFile.HasMediaType(media.Video, media.Image))
		assert.False(t, mediaFile.HasMediaType(media.Image))
		assert.False(t, mediaFile.HasMediaType(media.Live))
		assert.False(t, mediaFile.HasMediaType())
		assert.Equal(t, media.Video, mediaFile.MediaType())
		assert.Equal(t, fs.VideoM2TS, mediaFile.FileType())
		assert.Equal(t, header.ContentTypeM2TS, mediaFile.MimeType())
		assert.Equal(t, header.ContentTypeM2TS, mediaFile.ContentType())

		if err = os.Remove(jsonName); err != nil {
			t.Error(err)
		}
	})
	t.Run("M2tsMp4", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(c.SamplesPath(), "m2ts.mp4"))

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, fs.VideoMp4, mediaFile.FileType())

		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)

		if fs.FileExists(jsonName) {
			if rmErr := os.Remove(jsonName); rmErr != nil {
				t.Error(rmErr)
			}
		}

		assert.True(t, mediaFile.NeedsExifToolJson())

		err = mediaFile.CreateExifToolJson(NewConvert(c))

		if err != nil {
			t.Fatal(err)
		}

		data := mediaFile.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, data)

		assert.Equal(t, "0001-01-01 00:00:00 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "0001-01-01 00:00:00 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, video.CodecM2TS, data.Codec)
		assert.Equal(t, 320, data.Width)
		assert.Equal(t, 192, data.Height)
		assert.Equal(t, false, data.Flash)
		assert.Equal(t, "", data.Caption)
		assert.True(t, mediaFile.IsM2TS())
		assert.True(t, mediaFile.IsVideo())
		assert.True(t, mediaFile.HasMediaType(media.Video))
		assert.Equal(t, fs.VideoMp4, mediaFile.FileType())
		assert.Equal(t, header.ContentTypeM2TS, mediaFile.MimeType())
		assert.Equal(t, header.ContentTypeM2TS, mediaFile.ContentType())

		if err = os.Remove(jsonName); err != nil {
			t.Error(err)
		}
	})
	t.Run("GopherVideoMp4", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/gopher-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		jsonName, err := mediaFile.ExifToolJsonName()

		if err != nil {
			t.Fatal(err)
		}

		if fs.FileExists(jsonName) {
			if rmErr := os.Remove(jsonName); rmErr != nil {
				t.Error(rmErr)
			}
		}

		assert.True(t, mediaFile.NeedsExifToolJson())

		err = mediaFile.CreateExifToolJson(NewConvert(c))

		if err != nil {
			t.Fatal(err)
		}

		data := mediaFile.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, data)

		assert.Equal(t, "2020-05-11 14:18:35 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "2020-05-11 14:18:35 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, time.Duration(2410000000), data.Duration)
		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, 270, data.Width)
		assert.Equal(t, 480, data.Height)
		assert.Equal(t, false, data.Flash)
		assert.Equal(t, "", data.Caption)

		if err = os.Remove(jsonName); err != nil {
			t.Error(err)
		}
	})
	t.Run("MetaDataReadFirst", func(t *testing.T) {
		// Checking the type reads the metadata of a video before its JSON exists, which the JSON then completes.
		mediaFile, err := NewMediaFile(uniqueGopherVideo(t))
		require.NoError(t, err)

		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		require.NoError(t, mediaFile.CheckType())
		require.Error(t, mediaFile.MetaData().Error)
		require.NoError(t, mediaFile.CreateExifToolJson(NewConvert(c)))

		data := mediaFile.MetaData()
		assert.NoError(t, data.Error)
		assert.Equal(t, time.Duration(2410000000), data.Duration)
		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, 270, data.Width)
	})
	t.Run("InvalidExportKeepsError", func(t *testing.T) {
		// A cached error stays when the ExifTool output cannot be read.
		bin := filepath.Join(t.TempDir(), "exiftool")
		require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\necho '[1]'\n"), 0o700)) //nolint:gosec // G306: test executable

		prevBin := c.Options().ExifToolBin
		c.Options().ExifToolBin = bin
		t.Cleanup(func() { c.Options().ExifToolBin = prevBin })

		mediaFile, err := NewMediaFile(uniqueGopherVideo(t))
		require.NoError(t, err)

		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		require.NoError(t, mediaFile.CheckType())
		assert.Error(t, mediaFile.CreateExifToolJson(NewConvert(c)))
		assert.Error(t, mediaFile.MetaData().Error)
	})
	t.Run("FailedExportKeepsError", func(t *testing.T) {
		// A cached error stays when the ExifTool export fails.
		prevBin := c.Options().ExifToolBin
		c.Options().ExifToolBin = "/bin/false"
		t.Cleanup(func() { c.Options().ExifToolBin = prevBin })

		mediaFile, err := NewMediaFile(uniqueGopherVideo(t))
		require.NoError(t, err)

		jsonName, err := mediaFile.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		t.Cleanup(func() { _ = os.Remove(jsonName) })

		require.NoError(t, mediaFile.CheckType())
		require.NoError(t, mediaFile.CreateExifToolJson(NewConvert(c)))
		assert.Error(t, mediaFile.MetaData().Error)
	})
}

func TestMediaFile_Exif_Jpeg(t *testing.T) {
	c := config.TestConfig()

	t.Run("ElephantsJpg", func(t *testing.T) {
		img, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")

		if err != nil {
			t.Fatal(err)
		}

		data := img.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, data)

		assert.Equal(t, "", data.DocumentID)
		assert.Equal(t, "2013-11-26 13:53:55 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "2013-11-26 15:53:55 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "Canon EOS 6D", data.CameraModel)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "EF70-200mm f/4L IS USM", data.LensModel)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "Africa/Johannesburg", data.TimeZone)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, 111, data.FocalLength)
		assert.Equal(t, "1/640", data.Exposure)
		assert.Equal(t, float32(6.644), data.Aperture)
		assert.Equal(t, float32(10), data.FNumber)
		assert.Equal(t, 200, data.Iso)
		assert.Equal(t, float32(-33.45347), float32(data.Lat))
		assert.Equal(t, float32(25.764645), float32(data.Lng))
		assert.Equal(t, 190.0, data.Altitude)
		assert.Equal(t, 497, data.Width)
		assert.Equal(t, 331, data.Height)
		assert.Equal(t, false, data.Flash)
		assert.Equal(t, "", data.Caption)
		t.Logf("UTC: %s", data.TakenAt.String())
		t.Logf("Local: %s", data.TakenAtLocal.String())
	})
	t.Run("FernGreenJpg", func(t *testing.T) {
		img, err := NewMediaFile(c.SamplesPath() + "/fern_green.jpg")

		if err != nil {
			t.Fatal(err)
		}

		info := img.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, info)

		assert.Equal(t, "", info.DocumentID)
		assert.Equal(t, 1, info.Orientation)
		assert.Equal(t, "Canon EOS 7D", info.CameraModel)
		assert.Equal(t, "Canon", info.CameraMake)
		assert.Equal(t, "EF100mm f/2.8L Macro IS USM", info.LensModel)
		assert.Equal(t, "", info.LensMake)
		assert.Equal(t, "Local", info.TimeZone)
		assert.Equal(t, tz.Local, info.TimeZone)
		assert.Equal(t, "", info.Artist)
		assert.Equal(t, 100, info.FocalLength)
		assert.Equal(t, "1/250", info.Exposure)
		assert.Equal(t, float32(6.644), info.Aperture)
		assert.Equal(t, float32(10), info.FNumber)
		assert.Equal(t, 200, info.Iso)
		assert.Equal(t, 0.0, info.Altitude)
		assert.Equal(t, 331, info.Width)
		assert.Equal(t, 331, info.Height)
		assert.Equal(t, true, info.Flash)
		assert.Equal(t, "", info.Caption)
		t.Logf("UTC: %s", info.TakenAt.String())
		t.Logf("Local: %s", info.TakenAtLocal.String())
	})
	t.Run("BlueGoVideoMp4", func(t *testing.T) {
		img, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		info := img.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, info)
	})
	t.Run("Panorama360Jpg", func(t *testing.T) {
		img, err := NewMediaFile("testdata/panorama360.jpg")

		if err != nil {
			t.Fatal(err)
		}

		data := img.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, data)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2020-05-24T08:55:21Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-05-24T11:55:21Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "panorama", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 3600, data.Height)
		assert.Equal(t, 7200, data.Width)
		assert.Equal(t, float32(59.84083), float32(data.Lat))
		assert.Equal(t, float32(30.51), float32(data.Lng))
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/1250", data.Exposure)
		assert.Equal(t, "SAMSUNG", data.CameraMake)
		assert.Equal(t, "SM-C200", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 6, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, projection.Equirectangular.String(), data.Projection)
	})
	t.Run("DigikamJpg", func(t *testing.T) {
		img, err := NewMediaFile("testdata/digikam.jpg")

		if err != nil {
			t.Fatal(err)
		}

		data := img.MetaData()

		assert.Empty(t, err)

		assert.IsType(t, meta.Data{}, data)

		assert.Equal(t, "jpeg", data.Codec)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2020-10-17T15:48:24Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-10-17T17:48:24Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "berlin, shop", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 375, data.Height)
		assert.Equal(t, 500, data.Width)
		assert.Equal(t, float32(52.46052), float32(data.Lat))
		assert.Equal(t, float32(13.331402), float32(data.Lng))
		assert.Equal(t, 84.0, data.Altitude)
		assert.Equal(t, "1/50", data.Exposure)
		assert.Equal(t, "HUAWEI", data.CameraMake)
		assert.Equal(t, "ELE-L29", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "", data.LensModel)
		assert.Equal(t, 27, data.FocalLength)
		assert.Equal(t, 1, int(data.Orientation))
	})
}

func TestMediaFile_Exif_Dng(t *testing.T) {
	c := config.TestConfig()

	img, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")

	assert.Nil(t, err)

	assert.True(t, img.Ok())
	assert.False(t, img.Empty())

	info := img.MetaData()

	assert.Empty(t, err)

	assert.IsType(t, meta.Data{}, info)

	assert.Equal(t, "", info.DocumentID)
	assert.Equal(t, "2019-06-06 07:29:51 +0000 UTC", info.TakenAt.String())
	assert.Equal(t, "2019-06-06 07:29:51 +0000 UTC", info.TakenAtLocal.String())
	assert.Equal(t, 1, info.Orientation)
	assert.Equal(t, "Canon EOS 6D", info.CameraModel)
	assert.Equal(t, "Canon", info.CameraMake)
	assert.Equal(t, "EF24-105mm f/4L IS USM", info.LensModel)
	assert.Equal(t, "", info.Artist)
	assert.Equal(t, 65, info.FocalLength)
	assert.Equal(t, "1/60", info.Exposure)
	assert.Equal(t, float32(4.971), info.Aperture)
	assert.Equal(t, 1000, info.Iso)
	assert.Equal(t, 0.0, info.Lat)
	assert.Equal(t, 0.0, info.Lng)
	assert.Equal(t, 0.0, info.Altitude)
	assert.Equal(t, false, info.Flash)
	assert.Equal(t, "", info.Caption)

	// TODO: Unstable results, depending on test order!
	// assert.Equal(t, 1224, info.Width)
	// assert.Equal(t, 816, info.Height)
	t.Logf("canon_eos_6d.dng width x height: %d x %d", info.Width, info.Height)
	// Workaround, remove when fixed:
	assert.NotEmpty(t, info.Width)
	assert.NotEmpty(t, info.Height)
}

func TestMediaFile_VideoInfo(t *testing.T) {
	c := config.TestConfig()
	t.Run(
		"samsung-motion-photo.jpg", func(t *testing.T) {
			fileName := filepath.Join(c.SamplesPath(), "samsung-motion-photo.jpg")

			mf, err := NewMediaFile(fileName)
			if err != nil {
				t.Fatal(err)
			}

			info := mf.VideoInfo()

			assert.Equal(t, video.Mp4, info.VideoType)
			assert.Equal(t, video.CodecAvc1, info.VideoCodec)
			assert.Equal(t, 1440, info.VideoWidth)
			assert.Equal(t, 1080, info.VideoHeight)
			assert.Equal(t, int64(2685814), info.VideoOffset)
			assert.Equal(t, int64(0), info.ThumbOffset)
			assert.Equal(t, "2.933s", info.Duration.String())
			assert.Equal(t, fs.ImageJpeg, info.FileType)
			assert.Equal(t, media.Live, info.MediaType)
		},
	)

	t.Run(
		"beach_sand.jpg", func(t *testing.T) {
			fileName := filepath.Join(conf.SamplesPath(), "beach_sand.jpg")

			mf, err := NewMediaFile(fileName)
			if err != nil {
				t.Fatal(err)
			}

			info := mf.VideoInfo()

			assert.Equal(t, video.Unknown, info.VideoType)
			assert.Equal(t, video.CodecUnknown, info.VideoCodec)
			assert.Equal(t, 0, info.VideoWidth)
			assert.Equal(t, 0, info.VideoHeight)
			assert.Equal(t, int64(-1), info.VideoOffset)
			assert.Equal(t, int64(-1), info.ThumbOffset)
			assert.Equal(t, time.Duration(0), info.Duration)
			assert.Equal(t, fs.ImageJpeg, info.FileType)
			assert.Equal(t, media.Image, info.MediaType)
		},
	)
}

// uniqueGopherVideo returns a copy of the gopher video sample with its own hash, so that its cached
// ExifTool JSON is not shared with other tests.
func uniqueGopherVideo(t *testing.T) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(Config().SamplesPath(), "gopher-video.mp4"))
	require.NoError(t, err)

	fileName := filepath.Join(t.TempDir(), "gopher-video.mp4")
	require.NoError(t, os.WriteFile(fileName, append(data, []byte(t.Name())...), 0o600)) //nolint:gosec // G703: test-owned path

	return fileName
}

func TestMediaFile_createExifToolJson(t *testing.T) {
	c := config.TestConfig()
	convert := NewConvert(c)

	if !c.ExifToolEnabled() {
		t.Skip("ExifTool must be enabled")
	}

	fileName := filepath.Join(t.TempDir(), "earth.mov")
	require.NoError(t, fs.Copy(filepath.Join(c.SamplesPath(), "earth.mov"), fileName, false))
	f, err := os.OpenFile(fileName, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // test file in a temporary directory
	require.NoError(t, err)
	_, err = f.WriteString("createExifToolJson")
	require.NoError(t, err)
	require.NoError(t, f.Close())

	t.Run("Budget", func(t *testing.T) {
		mf, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mf.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		t.Cleanup(func() { _ = os.Remove(jsonName) })
		require.NoError(t, mf.createExifToolJson(convert, NewConvertBudget(time.Minute)))
		assert.FileExists(t, jsonName)
		assert.Positive(t, mf.Duration())
	})
	t.Run("BudgetExhausted", func(t *testing.T) {
		mf, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := mf.ExifToolJsonName()
		require.NoError(t, err)
		_ = os.Remove(jsonName)
		budget := NewConvertBudget(time.Nanosecond)
		time.Sleep(time.Millisecond)
		_ = budget.Run(exec.Command("true"), nil)
		require.NoError(t, mf.createExifToolJson(convert, budget))
		assert.Zero(t, mf.Duration())
		assert.NoFileExists(t, jsonName)
	})
}
