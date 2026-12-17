package api

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/bmp"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/pkg/http/scheme"
	"github.com/photoprism/photoprism/pkg/media"
)

// pngDataUrl returns a data URL of a uniform gray PNG image with the dimensions.
func pngDataUrl(t *testing.T, width, height int) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height))))

	return media.DataUrl(&buf)
}

// headerOnlyPngDataUrl returns a data URL of a PNG that has a valid header declaring the dimensions but no pixel data,
// so only a check of the header can tell its size; a decoder fails on it.
func headerOnlyPngDataUrl(width, height int) string {
	ihdr := make([]byte, 17)
	copy(ihdr, "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:], uint32(width))
	binary.BigEndian.PutUint32(ihdr[8:], uint32(height))
	ihdr[12] = 8 // 8-bit grayscale

	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")
	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.Write(ihdr)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(ihdr))

	return media.DataUrl(&buf)
}

// visionImageRequest returns the JSON body of a Vision API request for the image references.
func visionImageRequest(t *testing.T, images ...string) string {
	t.Helper()

	body, err := json.Marshal(vision.ApiRequest{Id: "3487da77-246e-4b4d-b1b2-2b5d5ee7b5a8", Images: images})
	require.NoError(t, err)

	return string(body)
}

// TestVisionImageLimit checks that the Vision API refuses caller images whose dimensions exceed the limits.
func TestVisionImageLimit(t *testing.T) {
	app, router, _ := NewApiTest()
	PostVisionLabels(router)
	PostVisionNsfw(router)
	PostVisionFace(router)

	tooWide := pngDataUrl(t, MaxVisionImageSide+1, 1)
	tooManyPixels := pngDataUrl(t, 6400, 6400)
	require.Greater(t, 6400*6400, MaxVisionImagePixels)

	// A decoder fails on headerOnly, so the 413 shows the size was checked before any decode.
	headerOnly := headerOnlyPngDataUrl(MaxVisionImageSide+1, 1)

	for name, endpoint := range map[string]string{"Labels": "/api/v1/vision/labels", "Nsfw": "/api/v1/vision/nsfw", "Face": "/api/v1/vision/face"} {
		t.Run(name, func(t *testing.T) {
			for _, img := range []string{tooWide, tooManyPixels, headerOnly} {
				r := PerformRequestWithBody(app, http.MethodPost, endpoint, visionImageRequest(t, img))
				assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
			}
		})
	}
	t.Run("Caption", func(t *testing.T) {
		// Captions need a configured service, so the stub reads the images as the service request builders do.
		vision.SetCaptionFunc(func(images vision.Files, _ media.Src) (*vision.CaptionResult, *vision.Model, error) {
			for _, img := range images {
				if _, err := media.ReadUrlImage(img, scheme.HttpsData); err != nil {
					return nil, nil, err
				}
			}

			return &vision.CaptionResult{Text: "caption"}, &vision.Model{}, nil
		})
		t.Cleanup(func() { vision.SetCaptionFunc(nil) })
		PostVisionCaption(router)

		for _, img := range []string{tooWide, tooManyPixels, headerOnly} {
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/caption", visionImageRequest(t, img))
			assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
		}
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/caption", visionImageRequest(t, pngDataUrl(t, 1080, 1080)))
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("AtLimit", func(t *testing.T) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/labels", visionImageRequest(t, pngDataUrl(t, MaxVisionImageSide, 1)))
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("RegularImage", func(t *testing.T) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/labels", visionImageRequest(t, pngDataUrl(t, 1080, 1080)))
		assert.Equal(t, http.StatusOK, r.Code)
	})
}

// TestVisionImageLimits checks that the image check reads MaxVisionImageSide and MaxVisionImagePixels at call time.
func TestVisionImageLimits(t *testing.T) {
	origSide, origPixels := MaxVisionImageSide, MaxVisionImagePixels
	t.Cleanup(func() { MaxVisionImageSide, MaxVisionImagePixels = origSide, origPixels })

	// The limits are read when an image is checked, so a changed value applies at once.
	MaxVisionImageSide, MaxVisionImagePixels = 100, 5000
	side, pixels := media.ImageLimits()
	assert.Equal(t, 100, side)
	assert.Equal(t, 5000, pixels)

	_, err := media.ReadUrlImage(pngDataUrl(t, 101, 1), scheme.HttpsData)
	assert.ErrorIs(t, err, media.ErrImageTooLarge)
	_, err = media.ReadUrlImage(pngDataUrl(t, 100, 50), scheme.HttpsData)
	assert.NoError(t, err)
}

// TestAbortVisionRequest checks the status and log level of a failed Vision API request.
func TestAbortVisionRequest(t *testing.T) {
	t.Run("ImageTooLarge", func(t *testing.T) {
		hook := captureLog(t)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		abortVisionRequest(c, "id", "labels", fmt.Errorf("%w (9000x1 pixels)", media.ErrImageTooLarge))
		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
		require.NotEmpty(t, hook.AllEntries())

		for _, e := range hook.AllEntries() {
			assert.Equal(t, logrus.DebugLevel, e.Level, e.Message)
		}
	})
	t.Run("OtherError", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		abortVisionRequest(c, "id", "labels", errors.New("decode failed"))
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

// visionFormatSamples returns data URLs of small images in the formats the Vision API accepts and in others.
func visionFormatSamples(t *testing.T) (accepted, refused map[string]string) {
	t.Helper()

	img := image.NewGray(image.Rect(0, 0, 8, 8))
	encode := func(fn func(*bytes.Buffer) error) string {
		var buf bytes.Buffer
		require.NoError(t, fn(&buf))
		return media.DataUrl(&buf)
	}
	raw := func(data []byte) string { return media.DataUrl(bytes.NewReader(data)) }

	webp, err := os.ReadFile("../../pkg/fs/testdata/decode-lossy.webp")
	require.NoError(t, err)

	noise := make([]byte, 256)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(noise)

	accepted = map[string]string{
		"Jpeg": encode(func(b *bytes.Buffer) error { return jpeg.Encode(b, img, nil) }),
		"Png":  encode(func(b *bytes.Buffer) error { return png.Encode(b, img) }),
	}
	refused = map[string]string{
		"Gif":    encode(func(b *bytes.Buffer) error { return gif.Encode(b, img, nil) }),
		"Bmp":    encode(func(b *bytes.Buffer) error { return bmp.Encode(b, img) }),
		"Webp":   raw(webp),
		"Heic":   raw(append([]byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"), make([]byte, 64)...)),
		"Svg":    raw([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8"/></svg>`)),
		"Random": raw(noise),
		// A JPEG signature followed by data that is not a JPEG.
		"JpegSignatureOnly": raw(append([]byte("\xff\xd8"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)...)),
	}

	return accepted, refused
}

// TestVisionImageFormats checks that the Vision API accepts JPEG and PNG caller images and answers others with 400.
func TestVisionImageFormats(t *testing.T) {
	app, router, _ := NewApiTest()
	PostVisionLabels(router)
	PostVisionNsfw(router)
	PostVisionFace(router)
	PostVisionCaption(router)

	// Captions need a configured service, so the stub reads the images as the service request builders do.
	vision.SetCaptionFunc(func(images vision.Files, _ media.Src) (*vision.CaptionResult, *vision.Model, error) {
		for _, img := range images {
			if _, err := media.ReadUrlImage(img, scheme.HttpsData); err != nil {
				return nil, nil, err
			}
		}

		return &vision.CaptionResult{Text: "caption"}, &vision.Model{}, nil
	})
	t.Cleanup(func() { vision.SetCaptionFunc(nil) })

	accepted, refused := visionFormatSamples(t)

	for _, endpoint := range []string{"labels", "nsfw", "face", "caption"} {
		t.Run(endpoint, func(t *testing.T) {
			for name, img := range accepted {
				r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/"+endpoint, visionImageRequest(t, img))
				assert.Equal(t, http.StatusOK, r.Code, name)
			}
			for name, img := range refused {
				r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/"+endpoint, visionImageRequest(t, img))
				assert.Equal(t, http.StatusBadRequest, r.Code, name)
			}
		})
	}
	t.Run("FormatBeforeSize", func(t *testing.T) {
		// A GIF over the dimension limits is refused for its format, before its size is checked.
		var buf bytes.Buffer
		require.NoError(t, gif.Encode(&buf, image.NewPaletted(image.Rect(0, 0, MaxVisionImageSide+1, 1), []color.Color{color.Black}), nil))
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/labels", visionImageRequest(t, media.DataUrl(&buf)))
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("DeclaredTypeIgnored", func(t *testing.T) {
		// A PNG declared as JPEG is judged by its content, and so is a GIF declared as PNG.
		png := strings.Replace(accepted["Png"], "data:image/png;", "data:image/jpeg;", 1)
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/labels", visionImageRequest(t, png))
		assert.Equal(t, http.StatusOK, r.Code)
		gif := strings.Replace(refused["Gif"], "data:image/gif;", "data:image/png;", 1)
		r = PerformRequestWithBody(app, http.MethodPost, "/api/v1/vision/labels", visionImageRequest(t, gif))
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}
