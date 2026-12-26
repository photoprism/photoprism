package meta

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/media/video"
	"github.com/photoprism/photoprism/pkg/time/tz"
)

func TestJSON(t *testing.T) {
	t.Run("AviVideoCodec", func(t *testing.T) {
		data, err := JSON("testdata/avi-magicyuv.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// The codec is read from the AVI VideoCodec tag (no CompressorID/VideoCodecID
		// is present) and normalized to its canonical name.
		assert.Equal(t, video.CodecMagicYUV, data.Codec)
		assert.Equal(t, 160, data.Width)
		assert.Equal(t, 120, data.Height)
	})
	t.Run("MkvVfwWrapper", func(t *testing.T) {
		data, err := JSON("testdata/mkv-vfw.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// The Matroska VFW wrapper codec ID normalizes to the canonical VFW name.
		assert.Equal(t, video.CodecVFW, data.Codec)
	})
	t.Run("MovJson", func(t *testing.T) {
		data, err := JSON("testdata/mov.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %#v", data)

		assert.Equal(t, "20230602_100151_361985AB.mov", data.FileName)
		assert.Equal(t, video.CodecHvc1, data.Codec)
		assert.Equal(t, int64(1420), data.Duration.Milliseconds())
		assert.Equal(t, "1.42s", data.Duration.String())
		assert.Equal(t, "2023-06-02 12:01:51 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2023-06-02 10:01:51 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, "", data.TimeOffset)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1440, data.Height)
		assert.Equal(t, 1920, data.ActualWidth())
		assert.Equal(t, 1440, data.ActualHeight())
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 52.5035, data.Lat, 0.00001)
		assert.InDelta(t, 13.4098, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 12 mini", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("IphoneMovJson", func(t *testing.T) {
		data, err := JSON("testdata/iphone-mov.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %#v", data)

		assert.Equal(t, "20170323-083538-Berlin-Zoologischer-Garten-2017-2u4.mov", data.FileName)
		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, int64(3540), data.Duration.Milliseconds())
		assert.Equal(t, "3.54s", data.Duration.String())
		assert.Equal(t, "2018-09-08 19:20:14 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2018-09-08 17:20:14 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, "", data.TimeOffset)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1080, data.ActualWidth())
		assert.Equal(t, 1920, data.ActualHeight())
		assert.Equal(t, 6, data.Orientation)
		assert.InDelta(t, 52.4587, data.Lat, 0.00001)
		assert.InDelta(t, 13.4593, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone SE", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("YogaAv1WebmJson", func(t *testing.T) {
		data, err := JSON("testdata/yoga-av1.webm.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "yoga-av1.webm", data.FileName)
		assert.Equal(t, "", data.Codec)
		assert.Equal(t, "20.3s", data.Duration.String())
		assert.Equal(t, 854, data.Width)
		assert.Equal(t, 480, data.Height)
		assert.Equal(t, 854, data.ActualWidth())
		assert.Equal(t, 480, data.ActualHeight())
	})
	t.Run("StreamWebmJson", func(t *testing.T) {
		data, err := JSON("testdata/stream.webm.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "stream.webm", data.FileName)
		assert.Equal(t, video.CodecAv01, data.Codec)
		assert.Equal(t, "2m24.12s", data.Duration.String())
		assert.Equal(t, 1280, data.Width)
		assert.Equal(t, 720, data.Height)
		assert.Equal(t, 1280, data.ActualWidth())
		assert.Equal(t, 720, data.ActualHeight())
	})
	t.Run("EarthOgvJson", func(t *testing.T) {
		data, err := JSON("testdata/earth.ogv.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "earth.ogv", data.FileName)
		assert.Equal(t, video.CodecTheora, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, 1280, data.Width)
		assert.Equal(t, 720, data.Height)
		assert.Equal(t, 1280, data.ActualWidth())
		assert.Equal(t, 720, data.ActualHeight())
	})
	t.Run("WebmVp8Json", func(t *testing.T) {
		data, err := JSON("testdata/webm-vp8.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "earth.vp8.webm", data.FileName)
		assert.Equal(t, video.CodecVp08, data.Codec)
		assert.Equal(t, "30s", data.Duration.String())
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1920, data.ActualWidth())
		assert.Equal(t, 1080, data.ActualHeight())
	})
	t.Run("WebmVp9Json", func(t *testing.T) {
		data, err := JSON("testdata/webm-vp9.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "earth-animation.ogv.720p.vp9.webm", data.FileName)
		assert.Equal(t, video.CodecVp09, data.Codec)
		assert.Equal(t, "8.03s", data.Duration.String())
		assert.Equal(t, 1280, data.Width)
		assert.Equal(t, 720, data.Height)
		assert.Equal(t, 1280, data.ActualWidth())
		assert.Equal(t, 720, data.ActualHeight())
	})
	t.Run("GopherTelegramJson", func(t *testing.T) {
		data, err := JSON("testdata/gopher-telegram.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "2.41s", data.Duration.String())
		assert.Equal(t, "2020-05-11 14:18:35 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2020-05-11 14:18:35 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, tz.UTC, data.TimeZone)
		assert.Equal(t, "", data.TimeOffset)
		assert.Equal(t, 270, data.Width)
		assert.Equal(t, 480, data.Height)
		assert.Equal(t, 270, data.ActualWidth())
		assert.Equal(t, 480, data.ActualHeight())
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("GopherOriginalJson", func(t *testing.T) {
		data, err := JSON("testdata/gopher-original.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "2.42s", data.Duration.String())
		assert.Equal(t, "2020-05-11 16:16:48 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2020-05-11 14:16:48 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1080, data.ActualWidth())
		assert.Equal(t, 1920, data.ActualHeight())
		assert.Equal(t, float32(0.56), data.AspectRatio())
		assert.Equal(t, 6, data.Orientation)
		assert.InDelta(t, 52.4596, data.Lat, 0.00001)
		assert.InDelta(t, 13.3218, data.Lng, 0.00001)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("BerlinLandscapeJson", func(t *testing.T) {
		data, err := JSON("testdata/berlin-landscape.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "4.3s", data.Duration.String())
		assert.Equal(t, "2020-05-14 13:34:41 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2020-05-14 11:34:41 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 52.4649, data.Lat, 0.00001)
		assert.InDelta(t, 13.3148, data.Lng, 0.00001)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("Mp4Json", func(t *testing.T) {
		data, err := JSON("testdata/mp4.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "4m25s", data.Duration.String())
		assert.Equal(t, "2019-11-23 13:51:49 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, 848, data.Width)
		assert.Equal(t, 480, data.Height)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("PhotoshopJson", func(t *testing.T) {
		data, err := JSON("testdata/photoshop.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)
		assert.Equal(t, "photoshop.xmp", data.FileName)
		assert.Equal(t, CodecXMP, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.InDelta(t, 52.45969, data.Lat, 0.00001)
		assert.InDelta(t, 13.321831, data.Lng, 0.00001)
		assert.Equal(t, "2020-01-01 16:28:23.899614 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "2020-01-01 17:28:23.899614 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, 899614000, data.TakenNs)
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, "Night Shift / Berlin / 2020", data.Title)
		assert.Equal(t, "Michael Mayer", data.Artist)
		assert.Equal(t, "Example file for development", data.Caption)
		assert.Equal(t, "This is an (edited) legal notice", data.Copyright)
		assert.Equal(t, "HUAWEI", data.CameraMake)
		assert.Equal(t, "ELE-L29", data.CameraModel)
		assert.Equal(t, "HUAWEI P30 Rear Main Camera", data.LensModel)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("CanonEosSixDJson", func(t *testing.T) {
		data, err := JSON("testdata/canon_eos_6d.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, CodecXMP, data.Codec)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS 6D", data.CameraModel)
		assert.Equal(t, "EF24-105mm f/4L IS USM", data.LensModel)
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("GpsNum2000Json", func(t *testing.T) {
		data, err := JSON("testdata/gps-2000.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, CodecUnknown, data.Codec)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "", data.LensModel)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("LadybugJson", func(t *testing.T) {
		data, err := JSON("testdata/ladybug.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, CodecUnknown, data.Codec)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "", data.LensModel)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("IphoneSevenJson", func(t *testing.T) {
		data, err := JSON("testdata/iphone_7.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, CodecHeic, data.Codec)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 6, data.Orientation)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 7", data.CameraModel)
		assert.Equal(t, "Apple", data.LensMake)
		assert.Equal(t, "iPhone 7 back camera 3.99mm f/1.8", data.LensModel)
	})
	t.Run("UuidOriginalJson", func(t *testing.T) {
		data, err := JSON("testdata/uuid-original.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, "9bafc58c-6c82-4e66-a45f-c13f915f99c5", data.DocumentID)
		assert.Equal(t, "", data.InstanceID)
		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2018-12-06 12:32:26.6 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2018-12-06 11:32:26.6 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, 3024, data.Width)
		assert.Equal(t, 4032, data.Height)
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 48.300003, data.Lat, 0.00001)
		assert.InDelta(t, 8.929067, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone SE", data.CameraModel)
		assert.Equal(t, "iPhone SE back camera 4.15mm f/2.2", data.LensModel)
	})
	t.Run("UuidCopyJson", func(t *testing.T) {
		data, err := JSON("testdata/uuid-copy.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, "", data.DocumentID)
		assert.Equal(t, "dafbfeb8-a129-4e7c-9cf0-e7996a701cdb", data.InstanceID)
		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2018-12-06 12:32:26.6 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2018-12-06 11:32:26.6 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, 1024, data.Width)
		assert.Equal(t, 1365, data.Height)
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 48.300003, data.Lat, 0.00001)
		assert.InDelta(t, 8.929067, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone SE", data.CameraModel)
		assert.Equal(t, "iPhone SE back camera 4.15mm f/2.2", data.LensModel)
	})
	t.Run("UuidImagemagickJson", func(t *testing.T) {
		data, err := JSON("testdata/uuid-imagemagick.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, "9bafc58c-6c82-4e66-a45f-c13f915f99c5", data.DocumentID)
		assert.Equal(t, "", data.InstanceID)
		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2018-12-06 12:32:26.6 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2018-12-06 11:32:26.6 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, 1125, data.Width)
		assert.Equal(t, 1500, data.Height)
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 48.300003, data.Lat, 0.00001)
		assert.InDelta(t, 8.929067, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone SE", data.CameraModel)
		assert.Equal(t, "iPhone SE back camera 4.15mm f/2.2", data.LensModel)
	})
	t.Run("OrientationJson", func(t *testing.T) {
		data, err := JSON("testdata/orientation.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 326, data.Width)
		assert.Equal(t, 184, data.Height)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("GphotosOneJson", func(t *testing.T) {
		data, err := JSON("testdata/gphotos-1.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "2015-12-06 16:18:30 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2015-12-06 15:18:30 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.InDelta(t, 52.508522, data.Lat, 0.00001)
		assert.InDelta(t, 13.443206, data.Lng, 0.00001)
		assert.Equal(t, 40, clean.Altitude(data.Altitude))
		assert.Equal(t, 0, data.Views)

		assert.Equal(t, "", data.DocumentID)
		assert.Equal(t, "", data.InstanceID)
		assert.Equal(t, CodecUnknown, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, 0, data.Width)
		assert.Equal(t, 0, data.Height)
		assert.Equal(t, 0, data.Orientation)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("GphotosTwoJson", func(t *testing.T) {
		data, err := JSON("testdata/gphotos-2.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", data.Title)
		assert.Equal(t, "A photo description", data.Caption)
		assert.Equal(t, "2019-05-18 12:06:45 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2019-05-18 10:06:45 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.InDelta(t, 52.510796, data.Lat, 0.00001)
		assert.InDelta(t, 13.456387, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, 1118, data.Views)
	})
	t.Run("GphotosThreeJson", func(t *testing.T) {
		data, err := JSON("testdata/gphotos-3.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Bei den Landungsbrücken", data.Title)
		assert.Equal(t, "In Hamburg", data.Caption)
		assert.Equal(t, "2011-11-07 21:34:34 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2011-11-07 21:34:34 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Local", data.TimeZone)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, 177, data.Views)
	})
	t.Run("GphotosFourJson", func(t *testing.T) {
		data, err := JSON("testdata/gphotos-4.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "2012-12-11 00:07:15 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2012-12-10 23:07:15 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.InDelta(t, 52.49967, data.Lat, 0.00001)
		assert.InDelta(t, 13.422334, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, 0, data.Views)
	})
	t.Run("GphotosAlbumJson", func(t *testing.T) {
		data, err := JSON("testdata/gphotos-album.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, data.TakenAtLocal.IsZero())
		assert.True(t, data.TakenAt.IsZero())
		assert.Equal(t, 0, data.Views)

		if len(data.Albums) == 1 {
			assert.Equal(t, "iPhone", data.Albums[0])
		} else {
			assert.Len(t, data.Albums, 1)
		}
	})
	t.Run("GphotosInvalidCoordinatesJson", func(t *testing.T) {
		var data Data
		err := data.GPhoto([]byte(`{
			"geoData": {
				"latitude": 22542883,
				"longitude": 540,
				"altitude": 0
			}
		}`))

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 90.0, data.Lat)
		assert.Equal(t, 180.0, data.Lng)
	})
	t.Run("Panorama360Json", func(t *testing.T) {
		data, err := JSON("testdata/panorama360.json", "panorama360.jpg")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.json)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2020-05-24T08:55:21Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-05-24T11:55:21Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "panorama", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 3600, data.Height)
		assert.Equal(t, 7200, data.Width)
		assert.InDelta(t, 59.84083, data.Lat, 0.00001)
		assert.Equal(t, 30.51, data.Lng)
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
	t.Run("PanoramaUsePanoramaViewer", func(t *testing.T) {
		data, err := JSON("testdata/panorama_usepanoramaviewer.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, projection.Equirectangular.String(), data.Projection)
		assert.Contains(t, data.Keywords.String(), "panorama")
	})
	t.Run("PanoramaIsPhotosphere", func(t *testing.T) {
		data, err := JSON("testdata/panorama_isphotosphere.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, projection.Equirectangular.String(), data.Projection)
		assert.Contains(t, data.Keywords.String(), "panorama")
	})
	t.Run("PanoramaCubemap", func(t *testing.T) {
		data, err := JSON("testdata/panorama_cubemap.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.NotEqual(t, projection.Equirectangular.String(), data.Projection)
		assert.NotContains(t, data.Keywords.String(), "panorama")
	})
	t.Run("PanoramaVideoMp4", func(t *testing.T) {
		data, err := JSON("testdata/panorama360_video.json", "panorama360_video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, projection.Equirectangular.String(), data.Projection)
		assert.Contains(t, data.Keywords.String(), "panorama")
	})
	t.Run("PNum7250006Json", func(t *testing.T) {
		data, err := JSON("testdata/P7250006.json", "P7250006.MOV")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.json)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2018-07-25T11:18:42Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2018-07-25T11:18:42Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "", data.Exposure)
		assert.Equal(t, "OLYMPUS DIGITAL CAMERA", data.CameraMake)
		assert.Equal(t, "E-PL7", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 0, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
	})
	t.Run("PNum9150300Json", func(t *testing.T) {
		data, err := JSON("testdata/P9150300.json", "P9150300.MOV")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.json)

		assert.Equal(t, "OLYMPUS DIGITAL CAMERA", data.CameraMake)
		assert.Equal(t, "E-M10MarkII", data.CameraModel)
	})
	t.Run("GoprNum0533Json", func(t *testing.T) {
		data, err := JSON("testdata/GOPR0533.json", "GOPR0533.MP4")

		if err != nil {
			t.Fatal(err)
		}

		// No make or model in this file...
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
	})
	t.Run("DigikamJson", func(t *testing.T) {
		data, err := JSON("testdata/digikam.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, CodecJpeg, data.Codec)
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
		assert.InDelta(t, 52.46052, data.Lat, 0.00001)
		assert.InDelta(t, 13.331403, data.Lng, 0.00001)
		assert.Equal(t, 84, clean.Altitude(data.Altitude))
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
	t.Run("DateMovJson", func(t *testing.T) {
		data, err := JSON("testdata/date.mov.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "6.83s", data.Duration.String())
		assert.Equal(t, "2015-06-10 14:06:09 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2015-06-10 11:06:09 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Moscow", data.TimeZone)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1080, data.ActualWidth())
		assert.Equal(t, 1920, data.ActualHeight())
		assert.Equal(t, 6, data.Orientation)
		assert.InDelta(t, 55.5636, data.Lat, 0.00001)
		assert.InDelta(t, 37.9824, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 6 Plus", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("DateCreationMovJson", func(t *testing.T) {
		data, err := JSON("testdata/date-creation.mov.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "10.67s", data.Duration.String())
		assert.Equal(t, "2015-12-06 18:22:29 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2015-12-06 15:22:29 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Moscow", data.TimeZone)
		assert.Equal(t, "", data.TimeOffset)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1920, data.ActualWidth())
		assert.Equal(t, 1080, data.ActualHeight())
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 55.7579, data.Lat, 0.00001)
		assert.InDelta(t, 37.6197, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 6 Plus", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("DateIphone8MovJson", func(t *testing.T) {
		data, err := JSON("testdata/date-iphone8.mov.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecHvc1, data.Codec)
		assert.Equal(t, "6.83s", data.Duration.String())
		assert.Equal(t, "2020-12-22 02:45:43 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2020-12-22 01:45:43 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "UTC+1", data.TimeZone)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1080, data.ActualWidth())
		assert.Equal(t, 1920, data.ActualHeight())
		assert.Equal(t, 6, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 8", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("DateIphonexMovJson", func(t *testing.T) {
		data, err := JSON("testdata/date-iphonex.mov.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecHvc1, data.Codec)
		assert.Equal(t, "2.15s", data.Duration.String())
		assert.Equal(t, "2019-12-12 20:47:21 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2019-12-13 01:47:21 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "America/New_York", data.TimeZone)
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 40.7696, data.Lat, 0.00001)
		assert.InDelta(t, -73.9964, data.Lng, 0.00001)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone X", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
		assert.Equal(t, "ca20385d-6106-49c9-acf5-2f8098f4b390", data.DocumentID)
	})
	t.Run("AuroraJpgJson", func(t *testing.T) {
		data, err := JSON("testdata/aurora.jpg.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "jpeg", data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2021-10-27 10:43:46 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2021-10-27 08:43:46 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "UTC+2", data.TimeZone) // UTC Offset
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
	})
	t.Run("MviNum1724MovJson", func(t *testing.T) {
		data, err := JSON("testdata/MVI_1724.MOV.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "6.09s", data.Duration.String())
		assert.Equal(t, "2022-06-25 06:50:58 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2022-06-25 04:50:58 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "UTC+2", data.TimeZone) // Local Time
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon PowerShot G15", data.CameraModel)
		assert.Equal(t, "6.1", data.LensModel)
	})
	t.Run("SnowJson", func(t *testing.T) {
		data, err := JSON("testdata/snow.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2015-03-20 12:07:53 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2015-03-20 12:07:53 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, "Local", data.TimeZone)
		assert.Equal(t, 4608, data.Width)
		assert.Equal(t, 3072, data.Height)
		assert.Equal(t, 4608, data.ActualWidth())
		assert.Equal(t, 3072, data.ActualHeight())
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "OLYMPUS IMAGING CORP.", data.CameraMake)
		assert.Equal(t, "TG-830", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
		assert.Equal(t, "Bad PrintIM data", data.Warning)
	})
	t.Run("DatetimeZeroJson", func(t *testing.T) {
		data, err := JSON("testdata/datetime-zero.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2015-03-20 12:07:53 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2015-03-20 12:07:53 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, "Local", data.TimeZone)
		assert.Equal(t, 4608, data.Width)
		assert.Equal(t, 3072, data.Height)
		assert.Equal(t, 4608, data.ActualWidth())
		assert.Equal(t, 3072, data.ActualHeight())
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "OLYMPUS IMAGING CORP.", data.CameraMake)
		assert.Equal(t, "TG-830", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("SubjectOneJson", func(t *testing.T) {
		data, err := JSON("testdata/subject-1.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2016-09-07 12:49:23.373 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2016-09-07 12:49:23.373 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 373000000, data.TakenNs)
		assert.Equal(t, "Local", data.TimeZone)
		assert.Equal(t, 4032, data.Width)
		assert.Equal(t, 3024, data.Height)
		assert.Equal(t, 4032, data.ActualWidth())
		assert.Equal(t, 3024, data.ActualHeight())
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 6s", data.CameraModel)
		assert.Equal(t, "iPhone 6s back camera 4.15mm f/2.2", data.LensModel)
		assert.Equal(t, "holiday", data.Subject)
		assert.Equal(t, "holiday", data.Keywords.String())
	})
	t.Run("SubjectTwoJson", func(t *testing.T) {
		data, err := JSON("testdata/subject-2.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2016-09-07 12:49:23.373 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2016-09-07 12:49:23.373 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Local", data.TimeZone)
		assert.Equal(t, 4032, data.Width)
		assert.Equal(t, 3024, data.Height)
		assert.Equal(t, 4032, data.ActualWidth())
		assert.Equal(t, 3024, data.ActualHeight())
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 6s", data.CameraModel)
		assert.Equal(t, "iPhone 6s back camera 4.15mm f/2.2", data.LensModel)
		assert.Equal(t, "holiday, greetings", data.Subject)
		assert.Equal(t, "greetings, holiday", data.Keywords.String())
	})
	t.Run("NewlineJson", func(t *testing.T) {
		data, err := JSON("testdata/newline.json", "newline.jpg")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.json)

		assert.Equal(t, "Jens\n\tMander", data.Artist)
		// DateTimeOriginal takes precedence over the later Photoshop CreateDate.
		assert.Equal(t, "Local", data.TimeZone)
		assert.Equal(t, "2004-09-23 10:57:57 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "2004-09-23 10:57:57 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "This is the title", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "This is a\n\ndescription!", data.Caption)
		assert.Equal(t, "This is the world.", data.Subject)
		assert.Equal(t, "© 2011 PhotoPrism", data.Copyright)
		assert.Equal(t, 567, data.Height)
		assert.Equal(t, 850, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 30, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/6", data.Exposure)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS-1DS", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "123456", data.CameraSerial)
		assert.Equal(t, 17, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
	})
	t.Run("KeywordsJson", func(t *testing.T) {
		data, err := JSON("testdata/keywords.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, Keywords{"alo", "cactus", "ever", "lang", "sonne"}, data.Keywords)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS 7D", data.CameraModel)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "EF70-200mm f/4L IS USM", data.LensModel)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("QuicktimeutcOnJson", func(t *testing.T) {
		data, err := JSON("testdata/quicktimeutc_on.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "1.03s", data.Duration.String())
		assert.Equal(t, "2012-07-11 07:16:01 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2012-07-11 05:16:01 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Paris", data.TimeZone)
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 43.5683, data.Lat, 0.00001)
		assert.InDelta(t, 4.5645, data.Lng, 0.00001)
	})
	t.Run("QuicktimeutcOffJson", func(t *testing.T) {
		data, err := JSON("testdata/quicktimeutc_off.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "1.03s", data.Duration.String())
		assert.Equal(t, "2012-07-11 07:16:01 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2012-07-11 05:16:01 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Paris", data.TimeZone)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, float32(43.5683), float32(data.Lat))
		assert.Equal(t, float32(4.5645), float32(data.Lng))
	})
	t.Run("VideoNumOnJson", func(t *testing.T) {
		data, err := JSON("testdata/video_num_on.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, video.CodecAvc1, data.Codec)
		assert.Equal(t, "1.03s", data.Duration.String())
		assert.Equal(t, "2012-07-11 07:16:01 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2012-07-11 05:16:01 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Europe/Paris", data.TimeZone)
		assert.Equal(t, 6, data.Orientation)
		assert.Equal(t, float32(43.5683), float32(data.Lat))
		assert.Equal(t, float32(4.5645), float32(data.Lng))
	})
	t.Run("Cr2NumOffJson", func(t *testing.T) {
		data, err := JSON("testdata/cr2_num_off.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2015-02-14T02:14:40Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2015-02-13T18:14:40Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2015-02-13T16:14:11Z", data.TakenGps.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2015-02-13 16:14:11.91", data.TakenGps.Format("2006-01-02 15:04:05.999999999"))
		assert.Equal(t, 3648, data.Height)
		assert.Equal(t, 5472, data.Width)
		assert.Equal(t, float32(32.843544), float32(data.Lat))
		assert.Equal(t, float32(-117.28025), float32(data.Lng))
		assert.Equal(t, 18, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/500", data.Exposure)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS 6D", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "012324001432", data.CameraSerial)
		assert.Equal(t, 35, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
	})
	t.Run("Cr2NumOnJson", func(t *testing.T) {
		data, err := JSON("testdata/cr2_num_on.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2015-02-14T02:14:40Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2015-02-13T18:14:40Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 3648, data.Height)
		assert.Equal(t, 5472, data.Width)
		assert.Equal(t, float32(32.843544), float32(data.Lat))
		assert.Equal(t, float32(-117.28025), float32(data.Lng))
		assert.Equal(t, 18, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/500", data.Exposure)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS 6D", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "012324001432", data.CameraSerial)
		assert.Equal(t, 35, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
	})
	t.Run("PxlMp4Json", func(t *testing.T) {
		data, err := JSON("testdata/pxl-mp4.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2021-07-12T22:56:37Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2021-07-12T22:56:37Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, tz.UTC, data.TimeZone)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("SonyMp4ExiftoolJson", func(t *testing.T) {
		data, err := JSON("testdata/sony_mp4_exiftool.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2021-07-06T13:51:36Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2021-07-06T13:51:36Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, tz.UTC, data.TimeZone)
		assert.Equal(t, 1080, data.Height)
		assert.Equal(t, 1920, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("IcelandPThreeJpg", func(t *testing.T) {
		data, err := JSON("testdata/Iceland-P3.json", "")

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("Iceland-P3.jpg: %#v", data.json["HyperfocalDistance"])

		assert.Equal(t, "Nicolas Cornet", data.Artist)
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "Nicolas Cornet", data.Copyright)
		assert.Equal(t, 400, data.Height)
		assert.Equal(t, 600, data.Width)
		assert.Equal(t, float32(65.05558), float32(data.Lat))
		assert.Equal(t, float32(-16.625702), float32(data.Lng))
		assert.Equal(t, 30, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/8", data.Exposure)
		assert.Equal(t, "NIKON CORPORATION", data.CameraMake)
		assert.Equal(t, "NIKON D800E", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "6001440", data.CameraSerial)
		assert.Equal(t, 16, data.FocalLength)
		assert.InDelta(t, 1.0650, data.FocalDistance, 0.01)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "Display P3", data.ColorProfile)
	})
	t.Run("IcelandPThreeNJpg", func(t *testing.T) {
		data, err := JSON("testdata/Iceland-P3-n.json", "")

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("Iceland-P3-n.jpg: %#v", data.json["HyperfocalDistance"])

		assert.Equal(t, "Nicolas Cornet", data.Artist)
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "Nicolas Cornet", data.Copyright)
		assert.Equal(t, 400, data.Height)
		assert.Equal(t, 600, data.Width)
		assert.Equal(t, float32(65.05558), float32(data.Lat))
		assert.Equal(t, float32(-16.625702), float32(data.Lng))
		assert.Equal(t, 30, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/8", data.Exposure)
		assert.Equal(t, "NIKON CORPORATION", data.CameraMake)
		assert.Equal(t, "NIKON D800E", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "6001440", data.CameraSerial)
		assert.Equal(t, 16, data.FocalLength)
		assert.InDelta(t, 1.0650, data.FocalDistance, 0.01)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "Display P3", data.ColorProfile)
	})
	t.Run("IcelandSRgbJpg", func(t *testing.T) {
		data, err := JSON("testdata/Iceland-sRGB.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.json)

		assert.Equal(t, "Nicolas Cornet", data.Artist)
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "Nicolas Cornet", data.Copyright)
		assert.Equal(t, 400, data.Height)
		assert.Equal(t, 600, data.Width)
		assert.Equal(t, float32(65.05558), float32(data.Lat))
		assert.Equal(t, float32(-16.625702), float32(data.Lng))
		assert.Equal(t, 30, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/8", data.Exposure)
		assert.Equal(t, "NIKON CORPORATION", data.CameraMake)
		assert.Equal(t, "NIKON D800E", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "6001440", data.CameraSerial)
		assert.Equal(t, 16, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "Display P3", data.ColorProfile)
	})
	t.Run("GifJson", func(t *testing.T) {
		data, err := JSON("testdata/gif.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.json)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "0001-01-01T00:00:00Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "0001-01-01T00:00:00Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 1533, data.Height)
		assert.Equal(t, 1917, data.Width)
		assert.Equal(t, 34, data.Frames)
		assert.Equal(t, "49.5s", data.Duration.String())
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "", data.Exposure)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 0, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "", data.ColorProfile)
	})
	t.Run("IptcFieldsNum500", func(t *testing.T) {
		data, err := JSON("testdata/iptc-fields-500.json", "")

		if err != nil {
			t.Fatal(err)
		}
		// t.Logf("all: %+v", data.json)

		assert.Equal(t, "creator A, creator B", data.Artist)
		assert.Equal(t, "my image headline", data.Title)
		assert.Equal(t, "my iptc description", data.Caption)
		assert.Equal(t, "my iptc copyright", data.Copyright)
		// TODO
		// assert.Equal(t, "zqdtcxt1q9wrxnur", data.DocumentID)
	})
	t.Run("IPhoneSixSJson", func(t *testing.T) {
		data, err := JSON("testdata/iPhone_6s.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2022-11-02 12:54:16.698 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2022-11-02 11:54:16.698 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 698000000, data.TakenNs)
		assert.Equal(t, "UTC+1", data.TimeZone)
		assert.Equal(t, 4032, data.Width)
		assert.Equal(t, 3024, data.Height)
		assert.Equal(t, 6, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 6s", data.CameraModel)
		assert.Equal(t, "iPhone 6s back camera 4.15mm f/2.2", data.LensModel)
	})
	t.Run("IPhoneFourteenProJson", func(t *testing.T) {
		data, err := JSON("testdata/iPhone_14_Pro.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "2022-09-23 13:30:04.63 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2022-09-23 12:30:04.63 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 630000000, data.TakenNs)
		assert.Equal(t, "UTC+1", data.TimeZone)
		assert.Equal(t, 4032, data.Width)
		assert.Equal(t, 3024, data.Height)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 14 Pro Max", data.CameraModel)
		assert.Equal(t, "iPhone 14 Pro Max back triple camera 9mm f/2.8", data.LensModel)
		assert.Equal(t, "e5f10d35-06c3-4f75-a00c-50b793a6c325", data.DocumentID)
	})
	t.Run("BuggyPanoramaJson", func(t *testing.T) {
		data, err := JSON("testdata/buggy_panorama.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "2022-04-24 10:35:53.358 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2022-04-24 02:35:53.358 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Asia/Shanghai", data.TimeZone) // Local Time
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, float32(33.640007), float32(data.Lat))
		assert.Equal(t, float32(103.48), float32(data.Lng))
		assert.Equal(t, 0.0, data.Altitude)
	})
	t.Run("AltitudeJson", func(t *testing.T) {
		data, err := JSON("testdata/altitude.json", "")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", data.LensModel)
		assert.Equal(t, float32(45.75285), float32(data.Lat))
		assert.Equal(t, float32(33.221977), float32(data.Lng))
		assert.InDelta(t, 4294967284, data.Altitude, 1000)
		assert.Equal(t, 0, clean.Altitude(data.Altitude))
	})
	t.Run("TimeoffsetJson", func(t *testing.T) {
		data, err := JSON("testdata/timeoffset.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %#v", data)

		assert.Equal(t, "IMG_9395.heic", data.FileName)
		assert.Equal(t, "2023-10-02 13:20:17.568 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2023-10-02 11:20:17.568 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, 568000000, data.TakenNs)
		assert.Equal(t, "UTC+2", data.TimeZone)
		assert.Equal(t, "+02:00", data.TimeOffset)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 13", data.CameraModel)
		assert.Equal(t, "iPhone 13 back dual wide camera 5.1mm f/1.6", data.LensModel)
	})
	t.Run("KodakSlideNScanJson", func(t *testing.T) {
		data, err := JSON("testdata/kodak-slide-n-scan.json", "")

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("DATA: %+v", data)

		assert.Equal(t, "", data.DocumentID)
		assert.Equal(t, "", data.InstanceID)
		assert.Equal(t, CodecJpeg, data.Codec)
		assert.Equal(t, "0s", data.Duration.String())
		assert.Equal(t, "1990-08-01 12:11:50 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "1990-08-01 12:11:50 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Local", data.TimeZone)
		assert.Equal(t, 5728, data.Width)
		assert.Equal(t, 3824, data.Height)
		assert.Equal(t, 1, data.Orientation)
		assert.InDelta(t, 0, data.Lat, 0.0001)
		assert.InDelta(t, 0, data.Lng, 0.0001)
		assert.Equal(t, "GCMC", data.CameraMake)
		assert.Equal(t, "RODFS50", data.CameraModel)
		assert.Equal(t, "", data.LensModel)
	})
}

func TestData_Exiftool_Software(t *testing.T) {
	// exiftoolSoftware parses a minimal ExifTool result and returns the mapped values.
	exiftoolSoftware := func(t *testing.T, tags string) Data {
		t.Helper()
		var data Data
		if err := data.Exiftool([]byte(`[{"SourceFile":"test.jpg",`+tags+`}]`), ""); err != nil {
			t.Fatal(err)
		}
		return data
	}

	t.Run("CreatorIsNotSoftware", func(t *testing.T) {
		// dc:creator names the author of a picture, not the software that wrote it,
		// so it must not end up in Software and block a real value.
		data := exiftoolSoftware(t, `"Creator":"Jane Doe"`)
		assert.Equal(t, "", data.Software)
		assert.Equal(t, "Jane Doe", data.Artist)
	})
	t.Run("CreatorToolWinsOverCreator", func(t *testing.T) {
		data := exiftoolSoftware(t, `"Creator":"Jane Doe","CreatorTool":"Adobe Lightroom 14.2"`)
		assert.Equal(t, "Adobe Lightroom 14.2", data.Software)
		assert.Equal(t, "Jane Doe", data.Artist)
	})
	t.Run("EmbeddedSoftwareWins", func(t *testing.T) {
		data := exiftoolSoftware(t, `"Software":"Adobe Photoshop 24.0","CreatorTool":"Adobe Lightroom 14.2"`)
		assert.Equal(t, "Adobe Photoshop 24.0", data.Software)
	})
}

// TestData_Exiftool_ModifiedAt verifies that the modify time keys are read into ModifiedAt only.
func TestData_Exiftool_ModifiedAt(t *testing.T) {
	for name, tc := range map[string]struct {
		json       string
		takenAt    string
		modifiedAt string
	}{
		"XmpTiffDateTime":   {`[{"DateTime":"2020:01:01 10:00:06"}]`, "", "2020-01-01 10:00:06"},
		"ModifyDate":        {`[{"ModifyDate":"2020:01:01 10:00:03","DateTime":"2020:01:01 10:00:06"}]`, "", "2020-01-01 10:00:03"},
		"DateTimeOriginal":  {`[{"DateTime":"2020:01:01 10:00:06","DateTimeOriginal":"2020:01:01 10:00:01"}]`, "2020-01-01 10:00:01", "2020-01-01 10:00:06"},
		"DateTimeDigitized": {`[{"ModifyDate":"2020:01:01 10:00:03","DateTimeDigitized":"2020:01:01 10:00:05"}]`, "2020-01-01 10:00:05", "2020-01-01 10:00:03"},
		"CreateDate":        {`[{"ModifyDate":"2020:01:01 10:00:03","CreateDate":"2020:01:01 10:00:02"}]`, "2020-01-01 10:00:02", "2020-01-01 10:00:03"},
	} {
		t.Run(name, func(t *testing.T) {
			var data Data
			require.NoError(t, data.Exiftool([]byte(tc.json), ""))

			if tc.takenAt == "" {
				assert.True(t, data.TakenAt.IsZero())
			} else {
				assert.Equal(t, tc.takenAt, data.TakenAt.UTC().Format(time.DateTime))
			}

			assert.Equal(t, tc.modifiedAt, data.ModifiedAt.Format(time.DateTime))
		})
	}
}

// TestData_Exiftool_CreateDatePriority verifies DateTimeOriginal vs. CreateDate precedence across image, video, and audio MIME types.
func TestData_Exiftool_CreateDatePriority(t *testing.T) {
	cases := []struct {
		name     string
		initial  Data
		json     string
		takenAt  string
		local    string
		timeZone string
	}{
		{
			name:     "ScanBothDatesFarApart",
			json:     `[{"MIMEType":"image/jpeg","DateTimeOriginal":"1985:06:15 14:30:00","CreateDate":"2024:03:01 09:00:00+01:00"}]`,
			takenAt:  "1985-06-15 14:30:00",
			local:    "1985-06-15 14:30:00",
			timeZone: "Local",
		},
		{
			name:     "ImageBothDatesWithinDay",
			json:     `[{"MIMEType":"image/jpeg","DateTimeOriginal":"2024:06:15 14:30:00","CreateDate":"2024:06:15 16:30:00"}]`,
			takenAt:  "2024-06-15 14:30:00",
			local:    "2024-06-15 14:30:00",
			timeZone: "Local",
		},
		{
			name:     "ImageCreateDateOnly",
			json:     `[{"MIMEType":"image/jpeg","CreateDate":"2024:03:01 09:00:00+02:00"}]`,
			takenAt:  "2024-03-01 07:00:00",
			local:    "2024-03-01 09:00:00",
			timeZone: "UTC+2",
		},
		{
			name:     "ImageZeroDateTimeOriginalFallsBackToCreateDate",
			json:     `[{"MIMEType":"image/jpeg","DateTimeOriginal":"0000:00:00 00:00:00","CreateDate":"2024:03:01 09:00:00"}]`,
			takenAt:  "2024-03-01 09:00:00",
			local:    "2024-03-01 09:00:00",
			timeZone: "Local",
		},
		{
			name:     "QuicktimeWithDateTimeOriginalAndCreateDate",
			json:     `[{"MIMEType":"video/quicktime","DateTimeOriginal":"2022:06:25 06:50:58","CreateDate":"2022:06:25 04:50:58"}]`,
			takenAt:  "2022-06-25 04:50:58",
			local:    "2022-06-25 06:50:58",
			timeZone: "UTC+2",
		},
		{
			name:     "Mp4CreateDateOnly",
			json:     `[{"MIMEType":"video/mp4","CreateDate":"2021:07:12 22:56:37"}]`,
			takenAt:  "2021-07-12 22:56:37",
			local:    "2021-07-12 22:56:37",
			timeZone: "UTC",
		},
		{
			name:     "MatroskaPrefersCreateDate",
			json:     `[{"MIMEType":"video/x-matroska","DateTimeOriginal":"2024:06:15 14:30:00","CreateDate":"2024:06:15 12:30:00"}]`,
			takenAt:  "2024-06-15 12:30:00",
			local:    "2024-06-15 14:30:00",
			timeZone: "UTC+2",
		},
		{
			name:     "AudioPrefersCreateDate",
			json:     `[{"MIMEType":"audio/mp4","DateTimeOriginal":"2024:06:15 14:30:00","CreateDate":"2024:06:15 12:30:00"}]`,
			takenAt:  "2024-06-15 12:30:00",
			local:    "2024-06-15 14:30:00",
			timeZone: "UTC+2",
		},
		{
			name:     "MxfPrefersCreateDate",
			json:     `[{"MIMEType":"application/mxf","DateTimeOriginal":"2024:06:15 14:30:00","CreateDate":"2024:06:15 12:30:00"}]`,
			takenAt:  "2024-06-15 12:30:00",
			local:    "2024-06-15 14:30:00",
			timeZone: "UTC+2",
		},
		{
			name: "ExifMergedWithExiftool",
			initial: Data{
				TakenAt:      time.Date(1985, 6, 15, 14, 30, 0, 0, time.UTC),
				TakenAtLocal: time.Date(1985, 6, 15, 14, 30, 0, 0, time.UTC),
			},
			json:     `[{"MIMEType":"image/jpeg","CreateDate":"2024:03:01 09:00:00+01:00"}]`,
			takenAt:  "1985-06-15 14:30:00",
			local:    "1985-06-15 14:30:00",
			timeZone: "Local",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.initial
			require.NoError(t, data.Exiftool([]byte(tc.json), ""))
			assert.Equal(t, tc.takenAt, data.TakenAt.UTC().Format(time.DateTime))
			assert.Equal(t, tc.local, data.TakenAtLocal.UTC().Format(time.DateTime))
			assert.Equal(t, tc.timeZone, data.TimeZone)
		})
	}
}

func TestJSON_ControlCharacters(t *testing.T) {
	t.Run("ExifTool", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "control.json")
		require.NoError(t, os.WriteFile(fileName, []byte(`[{
  "SourceFile": "control.jpg",
  "ExifToolVersion": 12.76,
  "FileName": "control.jpg",
  "MIMEType": "image/jpeg",
  "Title": "Sea\u0000side \u001bSunset",
  "ImageDescription": "First line\u0000\r\nSecond line",
  "Artist": "Jane\u0007 Doe",
  "Copyright": "© 2026\u007f Jane Doe",
  "Make": "Canon\u0000",
  "Model": "Canon EOS 5D\u0001",
  "LensModel": "EF50mm\u0000 f/1.8",
  "Software": "Soft\u0000ware",
  "Subject": ["beach\u0000", "sun"],
  "Keywords": ["sea\u0000", "sand"]
}]`), fs.ModeFile))

		data, err := JSON(fileName, "control.jpg")
		require.NoError(t, err)
		assert.Equal(t, "Seaside Sunset", data.Title)
		assert.Equal(t, "First line\nSecond line", data.Caption)
		assert.Equal(t, "Jane Doe", data.Artist)
		assert.Equal(t, "© 2026 Jane Doe", data.Copyright)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS 5D", data.CameraModel)
		assert.Equal(t, "EF50mm f/1.8", data.LensModel)
		assert.Equal(t, "Software", data.Software)
		assert.Equal(t, "beach, sun", data.Subject)
		assert.NotContains(t, data.Keywords.String(), "\x00")
	})
	t.Run("GooglePhotos", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "control.jpg.json")
		require.NoError(t, os.WriteFile(fileName, []byte(`{
  "title": "Sea\u0000side \u001bSunset",
  "description": "First line\u0000\r\nSecond line",
  "photoTakenTime": {"timestamp": "1449418710"}
}`), fs.ModeFile))

		data, err := JSON(fileName, "")
		require.NoError(t, err)
		assert.Equal(t, "Seaside Sunset", data.Title)
		assert.Equal(t, "First line\nSecond line", data.Caption)
	})
	t.Run("TextKept", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "kept.json")
		require.NoError(t, os.WriteFile(fileName, []byte(`[{
  "SourceFile": "kept.jpg",
  "ExifToolVersion": 12.76,
  "FileName": "kept.jpg",
  "MIMEType": "image/jpeg",
  "Title": "شاطئ البحر",
  "ImageDescription": "日本語の説明\nשורה שנייה 👩\u200D👩\u200D👧",
  "Artist": "می\u200Cخواهم"
}]`), fs.ModeFile))

		data, err := JSON(fileName, "kept.jpg")
		require.NoError(t, err)
		assert.Equal(t, "شاطئ البحر", data.Title)
		assert.Equal(t, "日本語の説明\nשורה שנייה 👩\u200D👩\u200D👧", data.Caption)
		assert.Equal(t, "می\u200Cخواهم", data.Artist)
	})
}
