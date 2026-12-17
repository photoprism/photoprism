package avatar

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/safe"
)

func TestSetUserAvatarURL(t *testing.T) {
	thumbPath := t.TempDir()

	t.Run("PNG", func(t *testing.T) {
		admin := entity.UserFixtures.Get("alice")
		imageUrl := "https://dl.photoprism.app/icons/logo/256.png"
		err := SetUserImageURL(&admin, imageUrl, entity.SrcAuto, thumbPath)
		assert.NoError(t, err)
	})
	t.Run("JPEG", func(t *testing.T) {
		admin := entity.UserFixtures.Get("bob")
		imageUrl := "https://dl.photoprism.app/img/team/avatar.jpg"
		err := SetUserImageURL(&admin, imageUrl, entity.SrcOIDC, thumbPath)
		assert.NoError(t, err)
	})
	t.Run("NotFound", func(t *testing.T) {
		admin := entity.UserFixtures.Get("alice")
		imageUrl := "https://dl.photoprism.app/img/team/avatar-invalid.jpg"
		err := SetUserImageURL(&admin, imageUrl, entity.SrcAuto, thumbPath)
		assert.Error(t, err)
	})
	t.Run("AboveResolutionLimit", func(t *testing.T) {
		user := entity.UserFixtures.Get("friend")
		header, err := os.ReadFile(writeJpegHeader(t, 24000, 24000))
		require.NoError(t, err)
		var downloaded string
		download := downloadImage
		downloadImage = func(destPath, _ string, _ *safe.Options) error {
			downloaded = destPath
			return os.WriteFile(destPath, header, fs.ModeFile) //nolint:gosec // test file
		}
		t.Cleanup(func() { downloadImage = download })
		thumbPath := t.TempDir()
		err = SetUserImageURL(&user, "https://example.com/avatar.jpg", entity.SrcOIDC, thumbPath)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		require.NotEmpty(t, downloaded)
		assert.NoFileExists(t, downloaded)
		assert.NoFileExists(t, downloaded+fs.ExtJpeg)
		assert.True(t, fs.DirIsEmpty(thumbPath))
	})
	t.Run("InvalidType", func(t *testing.T) {
		user := entity.UserFixtures.Get("friend")
		var downloaded string
		download := downloadImage
		downloadImage = func(destPath, _ string, _ *safe.Options) error {
			downloaded = destPath
			return os.WriteFile(destPath, []byte("not an image"), fs.ModeFile) //nolint:gosec // test file
		}
		t.Cleanup(func() { downloadImage = download })
		err := SetUserImageURL(&user, "https://example.com/avatar.jpg", entity.SrcOIDC, t.TempDir())
		assert.ErrorContains(t, err, "invalid avatar image type")
		require.NotEmpty(t, downloaded)
		assert.NoFileExists(t, downloaded)
	})
	t.Run("EmptyUrl", func(t *testing.T) {
		admin := entity.UserFixtures.Get("alice")
		err := SetUserImageURL(&admin, "", entity.SrcAuto, thumbPath)
		assert.Nil(t, err)
	})
}

func TestSetUserAvatarImage(t *testing.T) {
	thumbPath := t.TempDir()

	t.Run("Admin", func(t *testing.T) {
		admin := entity.UserFixtures.Get("friend")
		fileName := fs.Abs("testdata/avatar.png")
		err := SetUserImage(&admin, fileName, entity.SrcAuto, thumbPath)
		assert.NoError(t, err)
		assert.False(t, fs.DirIsEmpty(thumbPath))
	})
	t.Run("FileNotFound", func(t *testing.T) {
		admin := entity.UserFixtures.Get("friend")
		fileName := fs.Abs("testdata/avatar-wrong.png")
		err := SetUserImage(&admin, fileName, entity.SrcAuto, thumbPath)
		assert.Error(t, err)
	})
	t.Run("ThumbPathEmpty", func(t *testing.T) {
		admin := entity.UserFixtures.Get("friend")
		fileName := fs.Abs("testdata/avatar-wrong.png")
		err := SetUserImage(&admin, fileName, entity.SrcAuto, "")
		assert.Error(t, err)
	})
	t.Run("AboveResolutionLimit", func(t *testing.T) {
		user := entity.UserFixtures.Get("friend")
		before := entity.FindUserByUID(user.UserUID).Thumb
		thumbPath := t.TempDir()
		err := SetUserImage(&user, writeJpegHeader(t, 24000, 24000), entity.SrcAuto, thumbPath)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.EqualError(t, err, fmt.Sprintf("image resolution exceeds the supported limit (576 / %d MP)", min(get.Config().ResolutionLimit(), ResolutionLimit)))
		assert.True(t, fs.DirIsEmpty(thumbPath))
		assert.Equal(t, before, entity.FindUserByUID(user.UserUID).Thumb)
	})
	t.Run("ConfiguredLimit", func(t *testing.T) {
		conf := get.Config()
		limit := conf.Options().ResolutionLimit
		user := entity.UserFixtures.Get("friend")
		before := *entity.FindUserByUID(user.UserUID)
		t.Cleanup(func() {
			conf.Options().ResolutionLimit = limit
			assert.NoError(t, entity.UnscopedDb().Model(&before).Updates(entity.Values{"thumb": before.Thumb, "thumb_src": before.ThumbSrc}).Error)
		})
		fileName := writeJpegHeader(t, 2000, 1500)
		conf.Options().ResolutionLimit = 2
		assert.ErrorIs(t, SetUserImage(&user, fileName, entity.SrcAuto, t.TempDir()), fs.ErrImageTooLarge)
		conf.Options().ResolutionLimit = 3
		assert.NoError(t, SetUserImage(&user, fileName, entity.SrcAuto, t.TempDir()))
	})
	t.Run("CameraPhotos", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping test in short mode: renders photos of up to 61 MP")
		}
		conf := get.Config()
		limit := conf.Options().ResolutionLimit
		user := entity.UserFixtures.Get("friend")
		before := *entity.FindUserByUID(user.UserUID)
		t.Cleanup(func() {
			conf.Options().ResolutionLimit = limit
			assert.NoError(t, entity.UnscopedDb().Model(&before).Updates(entity.Values{"thumb": before.Thumb, "thumb_src": before.ThumbSrc}).Error)
		})
		conf.Options().ResolutionLimit = 0
		for _, size := range []image.Point{{X: 4032, Y: 3024}, {X: 8064, Y: 6048}, {X: 9504, Y: 6336}} {
			fileName := writeJpegPhoto(t, size.X, size.Y)
			thumbPath := t.TempDir()
			require.NoError(t, SetUserImage(&user, fileName, entity.SrcAuto, thumbPath), size)
			assert.Equal(t, fs.Hash(fileName), entity.FindUserByUID(user.UserUID).Thumb, size)
			assert.False(t, fs.DirIsEmpty(thumbPath), size)
		}
	})
}

// TestCheckImage verifies that avatar images need a readable header, at most the given limit and at most
// ResolutionLimit, and a JPEG at most fs.MaxJpegScans scans.
func TestCheckImage(t *testing.T) {
	check := func(t *testing.T, fileName string, limit int) error {
		t.Helper()
		m, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		return checkImage(m, limit)
	}
	t.Run("Accepted", func(t *testing.T) {
		assert.NoError(t, check(t, fs.Abs("testdata/avatar.png"), 150))
		assert.NoError(t, check(t, writeJpegHeader(t, 6000, 4000), 150))
		assert.NoError(t, check(t, writeJpegHeader(t, 4032, 3024), 150))
		assert.NoError(t, check(t, writeJpegHeader(t, 8064, 6048), 150))
		assert.NoError(t, check(t, writeJpegHeader(t, 8640, 5760), 0))
		assert.NoError(t, check(t, writeJpegHeader(t, 9504, 6336), 0))
		assert.NoError(t, check(t, writeJpegHeader(t, 8256, 6192), 0))
		assert.NoError(t, check(t, writeJpegHeader(t, 8192, 7872), 0))
	})
	t.Run("AboveResolutionLimit", func(t *testing.T) {
		for _, limit := range []int{-1, 0, 150, 900} {
			err := check(t, writeJpegHeader(t, 8000, 8100), limit)
			assert.ErrorIs(t, err, fs.ErrImageTooLarge, limit)
			assert.ErrorContains(t, err, "(65 / 64 MP)", limit)
		}
		assert.ErrorContains(t, check(t, writeJpegHeader(t, 8000, 8070), 0), "(65 / 64 MP)")
	})
	t.Run("AboveLimit", func(t *testing.T) {
		err := check(t, writeJpegHeader(t, 6000, 4000), 20)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.EqualError(t, err, "image resolution exceeds the supported limit (24 / 20 MP)")
	})
	t.Run("LimitCapped", func(t *testing.T) {
		for _, limit := range []int{-1, 0, 900} {
			err := check(t, writeJpegHeader(t, 24000, 24000), limit)
			assert.ErrorIs(t, err, fs.ErrImageTooLarge, limit)
			assert.ErrorContains(t, err, "(576 / 64 MP)", limit)
		}
	})
	t.Run("UnreadableJpeg", func(t *testing.T) {
		fileName := writeJpegHeader(t, 24000, 24000)
		data, err := os.ReadFile(fileName) //nolint:gosec // test file
		require.NoError(t, err)
		sof := bytes.Index(data, []byte{0xFF, 0xC0})
		require.Positive(t, sof)
		// Replace the frame header with one of five components and a matching length.
		frame := []byte{0xFF, 0xC0, 0, 23, 8, 0x5D, 0xC0, 0x5D, 0xC0, 5}
		for id := byte(1); id <= 5; id++ {
			frame = append(frame, id, 0x11, 0)
		}
		length := int(data[sof+2])<<8 | int(data[sof+3])
		data = append(append(append([]byte{}, data[:sof]...), frame...), data[sof+2+length:]...)
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
		assert.ErrorIs(t, check(t, fileName, 150), ErrUnsupportedImage)
	})
	t.Run("UnreadablePng", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 16, 16))))
		data := buf.Bytes()
		data[29] ^= 0xFF // IHDR checksum
		fileName := filepath.Join(t.TempDir(), "avatar.png")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
		assert.ErrorIs(t, check(t, fileName, 150), ErrUnsupportedImage)
	})
	t.Run("TooManyScans", func(t *testing.T) {
		maxScans := fs.MaxJpegScans
		fs.MaxJpegScans = 1
		t.Cleanup(func() { fs.MaxJpegScans = maxScans })
		assert.ErrorIs(t, check(t, fs.Abs("../../../pkg/fs/testdata/progressive-444.jpg"), 150), fs.ErrImageTooComplex)
	})
}

// writeJpegPhoto writes a 4:2:0 JPEG of width x height pixels with a gradient, as phone cameras do.
func writeJpegPhoto(t *testing.T, width, height int) string {
	t.Helper()
	img := image.NewYCbCr(image.Rect(0, 0, width, height), image.YCbCrSubsampleRatio420)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Y[y*img.YStride+x] = uint8((x + y) % 256) //nolint:gosec // wraps on purpose
		}
	}
	for i := range img.Cb {
		img.Cb[i], img.Cr[i] = 96, 160
	}
	fileName := filepath.Join(t.TempDir(), "avatar.jpg")
	f, err := os.Create(fileName) //nolint:gosec // test file in a temporary directory
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(f, img, &jpeg.Options{Quality: 85}))
	require.NoError(t, f.Close())
	return fileName
}

// writeJpegHeader writes a small JPEG whose frame header declares width x height pixels.
func writeJpegHeader(t *testing.T, width, height int) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 16, 16)), nil))
	data := buf.Bytes()
	sof := bytes.Index(data, []byte{0xFF, 0xC0})
	require.Positive(t, sof)
	binary.BigEndian.PutUint16(data[sof+5:], uint16(height)) //nolint:gosec // test sizes
	binary.BigEndian.PutUint16(data[sof+7:], uint16(width))  //nolint:gosec // test sizes
	fileName := filepath.Join(t.TempDir(), "avatar.jpg")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
	return fileName
}
