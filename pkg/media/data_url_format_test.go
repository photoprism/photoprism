package media

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/bmp"

	"github.com/photoprism/photoprism/pkg/fs"
)

// imageFormatSamples returns small images in the formats ReadUrlImage accepts and in others it refuses.
func imageFormatSamples(t *testing.T) (accepted, refused map[string][]byte) {
	t.Helper()

	img := image.NewGray(image.Rect(0, 0, 8, 8))
	encode := func(fn func(*bytes.Buffer) error) []byte {
		var buf bytes.Buffer
		require.NoError(t, fn(&buf))
		return buf.Bytes()
	}

	webp, err := os.ReadFile("../fs/testdata/decode-lossy.webp")
	require.NoError(t, err)

	noise := make([]byte, 256)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(noise)

	accepted = map[string][]byte{
		"Jpeg": encode(func(b *bytes.Buffer) error { return jpeg.Encode(b, img, nil) }),
		"Png":  encode(func(b *bytes.Buffer) error { return png.Encode(b, img) }),
	}
	refused = map[string][]byte{
		"Gif":    encode(func(b *bytes.Buffer) error { return gif.Encode(b, img, nil) }),
		"Bmp":    encode(func(b *bytes.Buffer) error { return bmp.Encode(b, img) }),
		"Webp":   webp,
		"Heic":   append([]byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"), make([]byte, 64)...),
		"Avif":   append([]byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1miaf"), make([]byte, 64)...),
		"Svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8"/></svg>`),
		"Random": noise,
		// A PNG whose header chunk has a wrong checksum, so its dimensions cannot be read.
		"PngBadChecksum": func() []byte {
			data := encode(func(b *bytes.Buffer) error { return png.Encode(b, image.NewGray(image.Rect(0, 0, 9000, 1))) })
			data = slices.Clone(data)
			data[29] ^= 0xff
			return data
		}(),
		// A JPEG signature followed by data that is not a JPEG.
		"JpegSignatureOnly": append([]byte("\xff\xd8"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)...),
	}

	return accepted, refused
}

// TestReadUrlImage_Formats checks that ReadUrlImage accepts JPEG and PNG data, judged by its content, and refuses others.
func TestReadUrlImage_Formats(t *testing.T) {
	accepted, refused := imageFormatSamples(t)

	for name, data := range accepted {
		t.Run(name, func(t *testing.T) {
			result, err := ReadUrlImage(DataUrl(bytes.NewReader(data)), []string{"data"})
			require.NoError(t, err)
			assert.Equal(t, data, result)
		})
	}
	for name, data := range refused {
		t.Run(name, func(t *testing.T) {
			_, err := ReadUrlImage(DataUrl(bytes.NewReader(data)), []string{"data"})
			assert.ErrorIs(t, err, ErrUnsupportedImage)
		})
	}
	t.Run("DeclaredTypeIgnored", func(t *testing.T) {
		// The media type stated in a data URL does not count, only the content does.
		_, err := ReadUrlImage("data:image/jpeg;base64,"+EncodeBase64String(accepted["Png"]), []string{"data"})
		assert.NoError(t, err)
		_, err = ReadUrlImage("data:image/png;base64,"+EncodeBase64String(refused["Gif"]), []string{"data"})
		assert.ErrorIs(t, err, ErrUnsupportedImage)
	})
	t.Run("BytesOnly", func(t *testing.T) {
		// The check sees only the bytes, which ReadUrlImage passes it for data and https URLs alike.
		for _, data := range [][]byte{refused["Webp"], refused["Gif"], refused["JpegSignatureOnly"]} {
			assert.ErrorIs(t, checkImageFormat(data), ErrUnsupportedImage)
		}
	})
}

// TestCheckImageFormat checks that the image data must be of one of the fs.PreviewImageTypes.
func TestCheckImageFormat(t *testing.T) {
	accepted, refused := imageFormatSamples(t)
	t.Run("Empty", func(t *testing.T) {
		assert.ErrorIs(t, checkImageFormat(nil), ErrUnsupportedImage)
	})
	t.Run("PreviewImageTypes", func(t *testing.T) {
		// A format added to the preview types is accepted as well.
		orig := fs.PreviewImageTypes
		t.Cleanup(func() { fs.PreviewImageTypes = orig })
		fs.PreviewImageTypes = append(slices.Clone(orig), fs.ImageWebp)
		assert.NoError(t, checkImageFormat(refused["Webp"]))
		assert.NoError(t, checkImageFormat(accepted["Png"]))
		assert.ErrorIs(t, checkImageFormat(refused["Gif"]), ErrUnsupportedImage)
	})
}

// TestImageAccept checks that the Accept header requests the fs.PreviewImageTypes.
func TestImageAccept(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		assert.Equal(t, "image/jpeg, image/png, */*;q=0.1", imageAccept())
		assert.Equal(t, "image/jpeg, image/png, */*;q=0.1", imageDownloadOptions().Accept)
	})
	t.Run("PreviewImageTypes", func(t *testing.T) {
		orig := fs.PreviewImageTypes
		t.Cleanup(func() { fs.PreviewImageTypes = orig })
		fs.PreviewImageTypes = append(slices.Clone(orig), fs.ImageWebp, fs.Type("unknown"))
		assert.Equal(t, "image/jpeg, image/png, image/webp, */*;q=0.1", imageAccept())
	})
}
