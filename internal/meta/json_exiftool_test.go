package meta

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// TestData_ExiftoolJpegFrames verifies that JPEG capture frames are not animation frames.
func TestData_ExiftoolJpegFrames(t *testing.T) {
	t.Run("PixelHDR", func(t *testing.T) {
		data, err := JSON("testdata/pixel-hdr.jpg.json", "")
		require.NoError(t, err)
		assert.Zero(t, data.Frames)
		assert.Zero(t, data.FPS)
		assert.Zero(t, data.Duration)
		assert.False(t, data.HasVideoEmbedded)
	})
	t.Run("FileTypeWithoutMime", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"FileType":"JPEG","FrameCount":6}]`), ""))
		assert.Zero(t, data.Frames)
	})
	t.Run("MotionPhoto", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"image/jpeg","FrameCount":6,"MotionPhoto":1,"Duration":2,"VideoFrameRate":24}]`), ""))
		assert.Zero(t, data.Frames)
		assert.True(t, data.HasVideoEmbedded)
		assert.Equal(t, 2*time.Second, data.Duration)
		assert.Equal(t, float64(24), data.FPS)
	})
	t.Run("AnimationAndVideo", func(t *testing.T) {
		for _, mime := range []string{"image/gif", "image/png", "image/webp", "image/avif", "video/mp4"} {
			var data Data
			require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"`+mime+`","FrameCount":6}]`), ""))
			assert.Equal(t, 6, data.Frames, mime)
		}
	})
}

func TestJsonText(t *testing.T) {
	t.Run("Array", func(t *testing.T) {
		assert.Equal(t, "cat\x00dog, sea", jsonText(gjson.Parse(`["cat\u0000dog","sea"]`)))
		assert.Equal(t, "say \"hi\", a\\b, x/y", jsonText(gjson.Parse(`["say \"hi\"","a\\b","x\/y"]`)))
		assert.Equal(t, "a, 7", jsonText(gjson.Parse(`["a","",7]`)))
		assert.Equal(t, "", jsonText(gjson.Parse(`[]`)))
	})
	t.Run("Value", func(t *testing.T) {
		assert.Equal(t, "cat\x00dog", jsonText(gjson.Parse(`"cat\u0000dog"`)))
		assert.Equal(t, "42", jsonText(gjson.Parse(`42`)))
	})
}

func TestData_ExiftoolKeywordEscapes(t *testing.T) {
	var data Data

	body := `[{"SourceFile":"x.jpg","ExifToolVersion":13.0,"Keywords":["cat\u0000dog","sea\nside","\"quoted\""]}]`

	require.NoError(t, data.Exiftool([]byte(body), ""))
	assert.Equal(t, "catdog, quoted, sea, side", data.Keywords.String())
}

func TestData_ExiftoolFrameRate(t *testing.T) {
	t.Run("GoProFraction", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"video/mp4","Duration":6,"VideoFrameRate":"50000 1000"}]`), ""))
		assert.Equal(t, 50.0, data.FPS)
		assert.Equal(t, 6*time.Second, data.Duration)
	})
	t.Run("NtscFraction", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"video/mp4","Duration":8,"VideoFrameRate":"30000 1001"}]`), ""))
		assert.InDelta(t, 29.97003, data.FPS, 0.0001)
		assert.Equal(t, 8*time.Second, data.Duration)
	})
	t.Run("SingleNumberAndOtherFields", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"video/mp4","Duration":"2.41 s","VideoFrameRate":59.94,"GPSPosition":"52.5035 N, 13.4098 E"}]`), ""))
		assert.Equal(t, 59.94, data.FPS)
		assert.Equal(t, 2410*time.Millisecond, data.Duration)
		assert.InDelta(t, 52.5035, data.Lat, 0.0001)
		assert.InDelta(t, 13.4098, data.Lng, 0.0001)
	})
	t.Run("FallbackToAvgFrameRate", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"video/mp4","VideoFrameRate":"50000 0","VideoAvgFrameRate":"30000 1001"}]`), ""))
		assert.InDelta(t, 29.97003, data.FPS, 0.0001)

		var zeroPrimary Data
		require.NoError(t, zeroPrimary.Exiftool([]byte(`[{"MIMEType":"video/mp4","VideoFrameRate":0,"VideoAvgFrameRate":25}]`), ""))
		assert.Equal(t, 25.0, zeroPrimary.FPS)
	})
	t.Run("PreservesExistingFPS", func(t *testing.T) {
		data := Data{FPS: 60}
		require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"video/mp4","VideoFrameRate":"50000 1000"}]`), ""))
		assert.Equal(t, 60.0, data.FPS)
	})
	t.Run("ImplausibleIgnored", func(t *testing.T) {
		var data Data
		require.NoError(t, data.Exiftool([]byte(`[{"MIMEType":"video/mp4","Duration":6,"VideoFrameRate":"500001000"}]`), ""))
		assert.Zero(t, data.FPS)
		assert.Equal(t, 6*time.Second, data.Duration)
	})
}
