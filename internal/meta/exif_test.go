package meta

import (
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// TestExifGpsZeroDenominator covers a GPS rational whose denominator is zero, which divides to a
// non-finite coordinate. The position is reported as unknown and the remaining tags still parse.
func TestExifGpsZeroDenominator(t *testing.T) {
	type result struct {
		data Data
		err  error
	}

	done := make(chan result, 1)

	go func() {
		data, err := Exif("testdata/gps_zero_denominator.jpg", fs.ImageJpeg, false)
		done <- result{data, err}
	}()

	select {
	case r := <-done:
		assert.NoError(t, r.err)
		assert.Equal(t, float64(0), r.data.Lat)
		assert.Equal(t, float64(0), r.data.Lng)
		// The remaining GPS tags still parse.
		assert.Equal(t, float64(120), r.data.Altitude)
	case <-time.After(30 * time.Second):
		t.Fatal("metadata parsing did not return")
	}
}

// TestExifGpsNonFiniteWarns covers that a coordinate which is not a finite number is reported to
// the operator, rather than being dropped silently by the range normalization further down.
func TestExifGpsNonFiniteWarns(t *testing.T) {
	logger, ok := log.(*logrus.Logger)
	require.True(t, ok)

	saved := make(logrus.LevelHooks, len(logger.Hooks))
	for level, hooks := range logger.Hooks {
		saved[level] = append([]logrus.Hook(nil), hooks...)
	}
	hook := test.NewLocal(logger)
	t.Cleanup(func() { logger.ReplaceHooks(saved) })

	if _, err := Exif("testdata/gps_zero_denominator.jpg", fs.ImageJpeg, false); err != nil {
		t.Fatal(err)
	}

	var warned bool

	for _, e := range hook.AllEntries() {
		if e.Level == logrus.WarnLevel && strings.Contains(e.Message, "invalid exif gps coordinates") {
			warned = true
		}
	}

	assert.True(t, warned, "expected a warning naming the file")
}

func TestExif(t *testing.T) {
	t.Run("IptcNum2014Jpg", func(t *testing.T) {
		data, err := Exif("testdata/iptc-2014.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Creator1 (ref2014)", data.Artist)
		assert.Equal(t, "2011-10-28T12:00:00Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2011-10-28T12:00:00Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, "The description aka caption (ref2014)", data.Caption)
		assert.Equal(t, "Copyright (Notice) 2014 IPTC - www.iptc.org  (ref2014)", data.Copyright)
		assert.Equal(t, "Adobe Photoshop CC 2014 (Windows)", data.Software)
		assert.Equal(t, 1050, data.Height)
		assert.Equal(t, 2100, data.Width)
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
	})
	t.Run("IptcNum2016Jpg", func(t *testing.T) {
		data, err := Exif("testdata/iptc-2016.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Creator1 (ref2016)", data.Artist)
		assert.Equal(t, "2011-10-28T12:00:00Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2011-10-28T12:00:00Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 0, data.TakenNs)
		assert.Equal(t, "The description aka caption (ref2016)", data.Caption)
		assert.Equal(t, "Copyright (Notice) 2016 IPTC - www.iptc.org  (ref2016)", data.Copyright)
		assert.Equal(t, "Adobe Photoshop CC 2017 (Windows)", data.Software)
		assert.Equal(t, 1050, data.Height)
		assert.Equal(t, 2100, data.Width)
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
	})
	t.Run("PhotoshopJpg", func(t *testing.T) {
		data, err := Exif("testdata/photoshop.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.exif)

		assert.Equal(t, "Michael Mayer", data.Artist)
		assert.Equal(t, "2020-01-01T16:28:23Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-01-01T17:28:23Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 899614000, data.TakenNs)
		assert.Equal(t, "Example file for development", data.Caption)
		assert.Equal(t, "This is a legal notice", data.Copyright)
		assert.Equal(t, "Adobe Photoshop 21.0 (Macintosh)", data.Software)
		assert.Equal(t, 540, data.Height)
		assert.Equal(t, 720, data.Width)
		assert.InEpsilon(t, 52.45969, data.Lat, 0.00001)
		assert.InEpsilon(t, 13.321832, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/50", data.Exposure)
		assert.Equal(t, "HUAWEI", data.CameraMake)
		assert.Equal(t, "ELE-L29", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 27, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)

		// TODO: Values are empty - why?
		// assert.Equal(t, "HUAWEI P30 Rear Main Camera", data.LensModel)
	})
	t.Run("LadybugJpg", func(t *testing.T) {
		data, err := Exif("testdata/ladybug.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		//  t.Logf("all: %+v", data.exif)

		assert.Equal(t, "Photographer: TMB", data.Artist)
		assert.Equal(t, "2011-07-10T17:34:28Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2011-07-10T19:34:28Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 150000000, data.TakenNs)
		assert.Equal(t, "", data.Title)             // Should be "Ladybug"
		assert.Equal(t, "", data.Keywords.String()) // Should be "Ladybug"
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 540, data.Height)
		assert.Equal(t, 720, data.Width)
		assert.InEpsilon(t, 51.254852, data.Lat, 0.00001)
		assert.InEpsilon(t, 7.389468, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/125", data.Exposure)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS 50D", data.CameraModel)
		assert.Equal(t, "Thomas Meyer-Boudnik", data.CameraOwner)
		assert.Equal(t, "2260716910", data.CameraSerial)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "EF100mm f/2.8 Macro USM", data.LensModel)
		assert.Equal(t, 100, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("GoproHd2Jpg", func(t *testing.T) {
		data, err := Exif("testdata/gopro_hd2.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.exif)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2017-12-21T05:17:28Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2017-12-21T05:17:28Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 180, data.Height)
		assert.Equal(t, 240, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/2462", data.Exposure)
		assert.Equal(t, "GoPro", data.CameraMake)
		assert.Equal(t, "HD2", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 16, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("TweethogPng", func(t *testing.T) {
		_, err := Exif("testdata/tweethog.png", fs.ImagePng, true)

		if err == nil {
			t.Fatal("err should NOT be nil")
		}

		assert.Equal(t, "found no exif header", err.Error())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		data, err := Exif("testdata/iphone_7.heic", fs.ImageHeic, true)
		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2018-09-10T03:16:13Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2018-09-10T12:16:13Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.InEpsilon(t, 34.79745, data.Lat, 0.00001)
		assert.InEpsilon(t, 134.76463, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/4000", data.Exposure)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 7", data.CameraModel)
		assert.Equal(t, 74, data.FocalLength)
		assert.Equal(t, 6, data.Orientation)
		assert.Equal(t, "Apple", data.LensMake)
		assert.Equal(t, "iPhone 7 back camera 3.99mm f/1.8", data.LensModel)
		assert.Equal(t, "", data.ColorProfile)
	})
	t.Run("GpsNum2000Jpg", func(t *testing.T) {
		data, err := Exif("testdata/gps-2000.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("GPS 2000: %+v", data.exif)

		assert.Equal(t, "", data.Artist)
		assert.True(t, data.TakenAt.IsZero())
		assert.True(t, data.TakenAtLocal.IsZero())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 0, data.Height)
		assert.Equal(t, 0, data.Width)
		assert.InEpsilon(t, -38.405193, data.Lat, 0.00001)
		assert.InEpsilon(t, 144.18896, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "", data.Exposure)
		assert.Equal(t, "", data.CameraMake)
		assert.Equal(t, "", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 0, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("ImageNum2011Jpg", func(t *testing.T) {
		data, err := Exif("testdata/image-2011.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("ALL: %+v", data.exif)

		/*
		  Exiftool date information:

		  File Modification Date/Time     : 2020:05:15 08:25:46+00:00
		  File Access Date/Time           : 2020:05:15 08:25:47+00:00
		  File Inode Change Date/Time     : 2020:05:15 08:25:46+00:00
		  Modify Date                     : 2020:05:15 10:25:45
		  Create Date                     : 2011:07:19 11:36:38
		  Metadata Date                   : 2020:05:15 10:25:45+02:00

		*/

		t.Logf("TakenGps: %s", data.TakenGps)

		// The file has no capture time in Exif, only the time it was modified.
		assert.True(t, data.TakenAt.IsZero())
		assert.Equal(t, "2020-05-15 10:25:45", data.ModifiedAt.Format(time.DateTime))
		utc, local, _, modified := data.TakenOrModified()
		assert.True(t, modified)
		assert.Equal(t, "2020-05-15T10:25:45Z", utc.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-05-15T10:25:45Z", local.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/1100", data.Exposure)
		assert.Equal(t, "SAMSUNG", data.CameraMake)
		assert.Equal(t, "GT-I9000", data.CameraModel)
		assert.Equal(t, 3, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("ShipJpg", func(t *testing.T) {
		data, err := Exif("testdata/ship.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2019-05-12T15:13:53Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2019-05-12T17:13:53Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 955677000, data.TakenNs)
		assert.InEpsilon(t, 53.12349, data.Lat, 0.00001)
		assert.InEpsilon(t, 18.00152, data.Lng, 0.00001)
		assert.Equal(t, 63, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/100", data.Exposure)
		assert.Equal(t, "Xiaomi", data.CameraMake)
		assert.Equal(t, "Mi A1", data.CameraModel)
		assert.Equal(t, 52, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("NoExifDataJpg", func(t *testing.T) {
		_, err := Exif("testdata/no-exif-data.jpg", fs.ImageJpeg, false)

		if err == nil {
			t.Fatal("err should NOT be nil")
		}

		assert.Equal(t, "found no exif header", err.Error())
	})
	t.Run("NoExifDataJpgBruteForce", func(t *testing.T) {
		_, err := Exif("testdata/no-exif-data.jpg", fs.ImageJpeg, true)

		if err == nil {
			t.Fatal("err should NOT be nil")
		}

		assert.Equal(t, "found no exif data", err.Error())
	})
	t.Run("ScreenshotPng", func(t *testing.T) {
		data, err := Exif("testdata/screenshot.png", fs.ImagePng, true)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "721", data.exif["PixelXDimension"])
		assert.Equal(t, "332", data.exif["PixelYDimension"])
	})
	t.Run("OrientationJpg", func(t *testing.T) {
		data, err := Exif("testdata/orientation.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "3264", data.exif["PixelXDimension"])
		assert.Equal(t, "1836", data.exif["PixelYDimension"])
		assert.Equal(t, 3264, data.Width)
		assert.Equal(t, 1836, data.Height)
		assert.Equal(t, 1, data.Orientation) // TODO: Should be 1

		if err := data.JSON("testdata/orientation.json", "orientation.jpg"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 326, data.Width)
		assert.Equal(t, 184, data.Height)
		assert.Equal(t, 1, data.Orientation)

		if err := data.JSON("testdata/orientation.json", "foo.jpg"); err != nil {
			assert.EqualError(t, err, "metadata: original name foo.jpg does not match orientation.jpg (exiftool)")
		} else {
			t.Error("error expected when providing wrong original name")
		}
	})
	t.Run("GopherPreviewJpg", func(t *testing.T) {
		_, err := Exif("testdata/gopher-preview.jpg", fs.ImageJpeg, false)

		assert.EqualError(t, err, "found no exif header")
	})
	t.Run("GopherPreviewJpgBruteForce", func(t *testing.T) {
		_, err := Exif("testdata/gopher-preview.jpg", fs.ImageJpeg, true)

		assert.EqualError(t, err, "found no exif data")
	})
	t.Run("HuaweiGpsErrorJpg", func(t *testing.T) {
		data, err := Exif("testdata/huawei-gps-error.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2020-06-16T16:52:46Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-06-16T18:52:46Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, 695326000, data.TakenNs)
		assert.InEpsilon(t, 48.302776, data.Lat, 0.00001)
		assert.InEpsilon(t, 8.9275, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/110", data.Exposure)
		assert.Equal(t, "HUAWEI", data.CameraMake)
		assert.Equal(t, "ELE-L29", data.CameraModel)
		assert.Equal(t, 27, data.FocalLength)
		assert.Equal(t, 0, data.Orientation)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "", data.LensModel)
	})
	t.Run("Panorama360Jpg", func(t *testing.T) {
		data, err := Exif("testdata/panorama360.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.exif)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2020-05-24T08:55:21Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-05-24T11:55:21Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 3600, data.Height)
		assert.Equal(t, 7200, data.Width)
		assert.InEpsilon(t, 59.84083, data.Lat, 0.00001)
		assert.InEpsilon(t, 30.51, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/1250", data.Exposure)
		assert.Equal(t, "SAMSUNG", data.CameraMake)
		assert.Equal(t, "SM-C200", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 6, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "", data.ColorProfile)
	})
	t.Run("ExifExampleTiff", func(t *testing.T) {
		data, err := Exif("testdata/exif-example.tiff", fs.ImageTiff, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.exif)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "0001-01-01T00:00:00Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "0001-01-01T00:00:00Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 43, data.Height)
		assert.Equal(t, 65, data.Width)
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
	t.Run("OutOfRangeNum500Jpg", func(t *testing.T) {
		data, err := Exif("testdata/out-of-range-500.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.exif)

		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2017-04-09T18:33:44Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2017-04-09T18:33:44Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 2448, data.Height)
		assert.Equal(t, 3264, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/387", data.Exposure)
		assert.Equal(t, "Apple", data.CameraMake)
		assert.Equal(t, "iPhone 5s", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 29, data.FocalLength)
		assert.Equal(t, 3, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "", data.ColorProfile)
	})
	t.Run("DigikamJpg", func(t *testing.T) {
		data, err := Exif("testdata/digikam.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		//  t.Logf("all: %+v", data.exif)

		assert.Equal(t, "", data.Codec)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, "2020-10-17T15:48:24Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2020-10-17T17:48:24Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, 2736, data.Height)
		assert.Equal(t, 3648, data.Width)
		assert.InEpsilon(t, 52.46052, data.Lat, 0.00001)
		assert.InEpsilon(t, 13.331402, data.Lng, 0.00001)
		assert.Equal(t, 84, clean.Altitude(data.Altitude))
		assert.Equal(t, "1/50", data.Exposure)
		assert.Equal(t, "HUAWEI", data.CameraMake)
		assert.Equal(t, "ELE-L29", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "", data.LensModel)
		assert.Equal(t, 27, data.FocalLength)
		assert.Equal(t, 0, data.Orientation)
		assert.Equal(t, "", data.ColorProfile)
	})
	t.Run("NotebookJpg", func(t *testing.T) {
		data, err := Exif("testdata/notebook.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		//  t.Logf("all: %+v", data.exif)

		assert.Equal(t, 3000, data.Height)
		assert.Equal(t, 4000, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/25", data.Exposure)
		assert.Equal(t, "HMD Global", data.CameraMake)
		assert.Equal(t, "Nokia X71", data.CameraModel)
		assert.Equal(t, 26, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("SnowJpg", func(t *testing.T) {
		data, err := Exif("testdata/snow.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		//  t.Logf("all: %+v", data.exif)

		assert.Equal(t, 3072, data.Height)
		assert.Equal(t, 4608, data.Width)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/1600", data.Exposure)
		assert.Equal(t, "OLYMPUS IMAGING CORP.", data.CameraMake)
		assert.Equal(t, "TG-830", data.CameraModel)
		assert.Equal(t, 28, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("KeywordsJpg", func(t *testing.T) {
		data, err := Exif("testdata/keywords.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, CodecUnknown, data.Codec)
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Artist)
		assert.Equal(t, Keywords{"flash"}, data.Keywords)
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "", data.Copyright)
		assert.Equal(t, "Canon", data.CameraMake)
		assert.Equal(t, "Canon EOS 7D", data.CameraModel)
		assert.Equal(t, "", data.LensMake)
		assert.Equal(t, "EF70-200mm f/4L IS USM", data.LensModel)
		assert.Equal(t, 1, data.Orientation)
	})
	t.Run("IcelandPThreeJpg", func(t *testing.T) {
		data, err := Exif("testdata/Iceland-P3.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.exif)

		assert.Equal(t, "Nicolas Cornet", data.Artist)
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "Nicolas Cornet", data.Copyright)
		assert.Equal(t, 400, data.Height)
		assert.Equal(t, 600, data.Width)
		assert.InEpsilon(t, 65.05558, data.Lat, 0.00001)
		assert.InEpsilon(t, -16.625702, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/8", data.Exposure)
		assert.Equal(t, "NIKON CORPORATION", data.CameraMake)
		assert.Equal(t, "NIKON D800E", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 16, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "", data.ColorProfile)
	})
	t.Run("IcelandSRgbJpg", func(t *testing.T) {
		data, err := Exif("testdata/Iceland-sRGB.jpg", fs.ImageJpeg, true)

		if err != nil {
			t.Fatal(err)
		}

		// t.Logf("all: %+v", data.exif)

		assert.Equal(t, "Nicolas Cornet", data.Artist)
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAt.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "2012-08-08T22:07:18Z", data.TakenAtLocal.Format("2006-01-02T15:04:05Z"))
		assert.Equal(t, "", data.Title)
		assert.Equal(t, "", data.Keywords.String())
		assert.Equal(t, "", data.Caption)
		assert.Equal(t, "Nicolas Cornet", data.Copyright)
		assert.Equal(t, 400, data.Height)
		assert.Equal(t, 600, data.Width)
		assert.InEpsilon(t, 65.05558, data.Lat, 0.00001)
		assert.InEpsilon(t, -16.625702, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
		assert.Equal(t, "1/8", data.Exposure)
		assert.Equal(t, "NIKON CORPORATION", data.CameraMake)
		assert.Equal(t, "NIKON D800E", data.CameraModel)
		assert.Equal(t, "", data.CameraOwner)
		assert.Equal(t, "", data.CameraSerial)
		assert.Equal(t, 16, data.FocalLength)
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, "", data.Projection)
		assert.Equal(t, "", data.ColorProfile)
	})
	t.Run("AnimatedGif", func(t *testing.T) {
		_, err := Exif("testdata/animated.gif", fs.ImageGif, true)

		if err == nil {
			t.Fatal("error expected")
		} else {
			assert.Equal(t, "found no exif data", err.Error())
		}
	})
	t.Run("AuroraJpg", func(t *testing.T) {
		data, err := Exif("testdata/aurora.jpg", fs.ImageJpeg, false)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, data.TakenAt.IsZero())
		assert.Equal(t, "2021-10-29 13:42:00", data.ModifiedAt.Format(time.DateTime))
		utc, local, _, _ := data.TakenOrModified()
		assert.Equal(t, "2021-10-29 13:42:00 +0000 UTC", local.String())
		assert.Equal(t, "2021-10-29 13:42:00 +0000 UTC", utc.String())
		assert.Equal(t, "Local", data.TimeZone) // Local Time
		assert.Equal(t, 1, data.Orientation)
		assert.Equal(t, 0.0, data.Lat)
		assert.Equal(t, 0.0, data.Lng)
	})
	t.Run("BuggyPanoramaJpg", func(t *testing.T) {
		data, err := Exif("testdata/buggy_panorama.jpg", fs.ImageJpeg, false)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2022-04-24 10:35:53.358 +0000 UTC", data.TakenAtLocal.String())
		assert.Equal(t, "2022-04-24 02:35:53.358 +0000 UTC", data.TakenAt.String())
		assert.Equal(t, "Asia/Shanghai", data.TimeZone) // Local Time
		assert.Equal(t, 1, data.Orientation)
		assert.InEpsilon(t, 33.640007, data.Lat, 0.00001)
		assert.InEpsilon(t, 103.48, data.Lng, 0.00001)
		assert.Equal(t, 0.0, data.Altitude)
	})
	t.Run("AltitudeJpg", func(t *testing.T) {
		data, err := Exif("testdata/altitude.jpg", fs.ImageJpeg, false)

		if err != nil {
			t.Fatal(err)
		}

		assert.InEpsilon(t, 45.75285, data.Lat, 0.00001)
		assert.InEpsilon(t, 33.221977, data.Lng, 0.00001)
		assert.InEpsilon(t, 4294967284, data.Altitude, 1000)
		assert.Equal(t, 0, clean.Altitude(data.Altitude))
	})
}

// TestExif_ModifiedAt verifies that the Exif modify time is kept apart from the time a picture was taken.
func TestExif_ModifiedAt(t *testing.T) {
	t.Run("ModifiedOnly", func(t *testing.T) {
		data, err := Exif("testdata/write-time-only.jpg", fs.ImageJpeg, false)
		require.NoError(t, err)
		assert.True(t, data.TakenAt.IsZero())
		assert.Equal(t, "2020-10-26 15:46:31", data.ModifiedAt.Format(time.DateTime))

		utc, local, _, modified := data.TakenOrModified()
		assert.True(t, modified)
		assert.Equal(t, "2020-10-26T15:46:31Z", utc.Format(time.RFC3339))
		assert.Equal(t, "2020-10-26 15:46:31", local.Format(time.DateTime))
	})
	t.Run("CaptureTime", func(t *testing.T) {
		data, err := Exif("testdata/photoshop.jpg", fs.ImageJpeg, false)
		require.NoError(t, err)
		require.False(t, data.TakenAt.IsZero())
		assert.Equal(t, "2020-01-07 10:56:29", data.ModifiedAt.Format(time.DateTime))

		utc, _, _, modified := data.TakenOrModified()
		assert.False(t, modified)
		assert.Equal(t, data.TakenAt, utc)
	})
	t.Run("GpsTime", func(t *testing.T) {
		// The GPS time is a capture time in UTC, so the local time follows the time zone of the position.
		data, err := Exif("testdata/write-time-gps.jpg", fs.ImageJpeg, false)
		require.NoError(t, err)
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, "2020-10-26T14:46:31Z", data.TakenAt.Format(time.RFC3339))
		assert.Equal(t, "2020-10-26 15:46:31", data.TakenAtLocal.Format(time.DateTime))
		assert.Equal(t, "2020-10-26 15:46:31", data.ModifiedAt.Format(time.DateTime))

		_, _, _, modified := data.TakenOrModified()
		assert.False(t, modified)
	})
	t.Run("GpsTimeWithoutPosition", func(t *testing.T) {
		// Without a position or time zone, the local time is derived from UTC once a position is known.
		data, err := Exif("testdata/write-time-gps-only.jpg", fs.ImageJpeg, false)
		require.NoError(t, err)
		assert.Equal(t, "2020-10-26T14:46:31Z", data.TakenAt.Format(time.RFC3339))
		assert.True(t, data.TakenAtLocal.IsZero())

		data.Lat, data.Lng = 52.52, 13.405
		data.ResolveTimeZone("write-time-gps-only.jpg")
		assert.Equal(t, "Europe/Berlin", data.TimeZone)
		assert.Equal(t, "2020-10-26T14:46:31Z", data.TakenAt.Format(time.RFC3339))
		assert.Equal(t, "2020-10-26 15:46:31", data.TakenAtLocal.Format(time.DateTime))
	})
}
