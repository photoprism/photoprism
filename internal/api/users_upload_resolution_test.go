package api

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/media"
)

// testJpeg returns a JPEG with the given dimensions.
func testJpeg(t *testing.T, width, height int) []byte {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height)), &jpeg.Options{Quality: 10}))

	return buf.Bytes()
}

// testTiffHeader returns the header of a gray TIFF with the given dimensions and bits per sample;
// the Go decoder rejects 12 bits.
func testTiffHeader(width, height, bits uint32) []byte {
	le := binary.LittleEndian
	data := []byte{'I', 'I', 42, 0}
	data = le.AppendUint32(data, 8)
	data = le.AppendUint16(data, 9)

	for _, entry := range []struct {
		tag   uint16
		value uint32
	}{{256, width}, {257, height}, {258, bits}, {259, 1}, {262, 1}, {273, 8}, {277, 1}, {278, height}, {279, 1}} {
		data = le.AppendUint16(data, entry.tag)
		data = le.AppendUint16(data, 4)
		data = le.AppendUint32(data, 1)
		data = le.AppendUint32(data, entry.value)
	}

	return le.AppendUint32(data, 0)
}

// copyUploadSample copies a sample file to a new temporary directory with the given name.
func copyUploadSample(t *testing.T, src, name string) string {
	t.Helper()

	data, err := os.ReadFile(src) //nolint:gosec // test reads a fixed sample path
	require.NoError(t, err)
	fileName := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test writes to a temp path

	return fileName
}

// TestUploadCheckFile_ResolutionLimit verifies that images above the resolution limit are rejected.
func TestUploadCheckFile_ResolutionLimit(t *testing.T) {
	data := testJpeg(t, 3000, 2000)

	t.Run("HeicExceeds", func(t *testing.T) {
		fileName := copyUploadSample(t, "../../assets/samples/iphone_15_pro.heic", "image.heic")
		_, err := UploadCheckFile(fileName, false, 11, 1<<24)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolution limit (12 / 11 MP)")
		assert.NoFileExists(t, fileName)
	})
	t.Run("HeicWithinLimit", func(t *testing.T) {
		fileName := copyUploadSample(t, "../../assets/samples/iphone_15_pro.heic", "image.heic")
		_, err := UploadCheckFile(fileName, false, 12, 1<<24)
		require.NoError(t, err)
		assert.FileExists(t, fileName)
	})
	t.Run("TiffHeaderExceeds", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "image.tif")
		require.NoError(t, os.WriteFile(fileName, testTiffHeader(4000, 3000, 12), fs.ModeFile)) //nolint:gosec // test writes to a temp path
		_, err := UploadCheckFile(fileName, false, 11, 1<<24)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolution limit (12 / 11 MP)")
		assert.NoFileExists(t, fileName)
	})
	t.Run("RawIgnored", func(t *testing.T) {
		fileName := copyUploadSample(t, "../../assets/samples/canon_eos_6d.dng", "image.dng")
		_, err := UploadCheckFile(fileName, false, 1, 1<<24)
		require.NoError(t, err)
		assert.FileExists(t, fileName)
	})

	t.Run("Exceeds", func(t *testing.T) {
		dir := t.TempDir()
		fileName := filepath.Join(dir, "large.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		remaining, err := UploadCheckFile(fileName, false, 5, 1<<20)
		require.Error(t, err)
		assert.Equal(t, int64(1<<20), remaining)
		assert.Contains(t, err.Error(), "large.jpg")
		assert.Contains(t, err.Error(), "resolution limit (6 / 5 MP)")
		assert.NotContains(t, clean.Error(err), dir)
		assert.NoFileExists(t, fileName)
	})
	t.Run("WithinLimit", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "large.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		remaining, err := UploadCheckFile(fileName, false, 6, 1<<20)
		require.NoError(t, err)
		assert.Equal(t, int64(1<<20-len(data)), remaining)
		assert.FileExists(t, fileName)
	})
	t.Run("Disabled", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "large.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		_, err := UploadCheckFile(fileName, false, -1, 1<<20)
		require.NoError(t, err)
		assert.FileExists(t, fileName)
	})
	t.Run("Rounded", func(t *testing.T) {
		// 3000x1900 is 5.7 MP, which rounds to 6 like the resolution of indexed files.
		rounded := testJpeg(t, 3000, 1900)
		fileName := filepath.Join(t.TempDir(), "rounded.jpg")
		require.NoError(t, os.WriteFile(fileName, rounded, fs.ModeFile))
		_, err := UploadCheckFile(fileName, false, 6, 1<<24)
		require.NoError(t, err)
		_, err = UploadCheckFile(fileName, false, 5, 1<<24)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolution limit (6 / 5 MP)")
	})
	t.Run("FrameHeader", func(t *testing.T) {
		// The size of a JPEG the Go decoder does not support is read from its frame header.
		src, err := os.ReadFile(filepath.Join("testdata", "arithmetic.jpg"))
		require.NoError(t, err)
		fileName := filepath.Join(t.TempDir(), "arithmetic.jpg")
		require.NoError(t, os.WriteFile(fileName, src, fs.ModeFile)) //nolint:gosec // G703: test-owned path
		_, err = UploadCheckFile(fileName, false, 5, 1<<20)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolution limit (6 / 5 MP)")
		assert.NoFileExists(t, fileName)
	})
	t.Run("ContentNotExtension", func(t *testing.T) {
		for _, name := range []string{"large.mpo", "large.insp"} {
			t.Run(name, func(t *testing.T) {
				fileName := filepath.Join(t.TempDir(), name)
				require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
				_, err := UploadCheckFile(fileName, false, 5, 1<<20)
				require.Error(t, err)
				assert.Contains(t, err.Error(), "resolution limit (6 / 5 MP)")
				assert.NoFileExists(t, fileName)
			})
		}
	})
	t.Run("ContentMismatch", func(t *testing.T) {
		for _, name := range []string{"large.bmp", "large.mp4"} {
			t.Run(name, func(t *testing.T) {
				fileName := filepath.Join(t.TempDir(), name)
				require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
				_, err := UploadCheckFile(fileName, false, 150, 1<<20)
				require.Error(t, err)
				assert.Contains(t, err.Error(), "invalid extension")
				assert.NoFileExists(t, fileName)
			})
		}
	})
	t.Run("Video", func(t *testing.T) {
		src, err := os.ReadFile(filepath.Join("..", "..", "assets", "samples", "blue-go-video.mp4"))
		if err != nil {
			t.Skip("video sample is not available")
		}
		fileName := filepath.Join(t.TempDir(), "video.mp4")
		require.NoError(t, os.WriteFile(fileName, src, fs.ModeFile)) //nolint:gosec // test writes to a temp path
		_, err = UploadCheckFile(fileName, false, 1, 1<<30)
		require.NoError(t, err)
		assert.FileExists(t, fileName)
	})
	t.Run("NotAnImage", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "notes.txt")
		require.NoError(t, os.WriteFile(fileName, []byte("text"), fs.ModeFile))
		_, err := UploadCheckFile(fileName, false, 1, 1<<20)
		require.NoError(t, err)
		assert.FileExists(t, fileName)
	})
}

// TestUploadUserFilesResolutionLimit verifies that the upload handler rejects images above the
// configured resolution limit before they are screened.
func TestUploadUserFilesResolutionLimit(t *testing.T) {
	app, router, conf := NewApiTest()
	previousStorage, previousAllow, previousNSFW, previousLimit := conf.Options().StoragePath, conf.Options().UploadAllow, conf.Options().UploadNSFW, conf.Options().ResolutionLimit
	t.Cleanup(func() {
		conf.Options().StoragePath, conf.Options().UploadAllow, conf.Options().UploadNSFW, conf.Options().ResolutionLimit = previousStorage, previousAllow, previousNSFW, previousLimit
	})
	conf.Options().StoragePath = t.TempDir()
	conf.Options().UploadAllow = "jpg"
	conf.Options().UploadNSFW = false
	UploadUserFiles(router)
	authToken := AuthenticateAdmin(app, router)
	stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil)

	screened := 0
	vision.SetNSFWUploadFunc(func(files vision.Files, _ media.Src) ([]nsfw.Result, error) {
		screened += len(files)
		return []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil
	})

	data := testJpeg(t, 3000, 2000)

	for _, tc := range []struct {
		name     string
		limit    int
		token    string
		accepted bool
	}{
		{"Exceeds", 5, "resolution-exceeds", false},
		{"WithinLimit", 6, "resolution-within", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conf.Options().ResolutionLimit = tc.limit
			screened = 0
			body, contentType, err := buildMultipart(map[string][]byte{"large.jpg": data})
			require.NoError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+tc.token, body)
			req.Header.Set("Content-Type", contentType)
			header.SetAuthorization(req, authToken)
			out := httptest.NewRecorder()
			app.ServeHTTP(out, req)

			uploadBase := filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), "upload")
			if tc.accepted {
				require.Equal(t, http.StatusOK, out.Code, out.Body.String())
				assert.NotEmpty(t, findUploadedFilesForToken(t, uploadBase, tc.token))
				assert.Equal(t, 1, screened)
			} else {
				assert.Empty(t, findUploadedFilesForToken(t, uploadBase, tc.token))
				assert.Zero(t, screened, "rejected files must not be screened")
			}
		})
	}
}

// TestUploadCheckFile_JpegScans verifies that JPEG files with more scans than supported are rejected.
func TestUploadCheckFile_JpegScans(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive.jpg"))
	require.NoError(t, err)

	t.Run("Progressive", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "progressive.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test writes to a temp path
		_, err := UploadCheckFile(fileName, false, 150, 1<<20)
		require.NoError(t, err)
		assert.FileExists(t, fileName)
	})
	t.Run("AboveLimit", func(t *testing.T) {
		previous := fs.MaxJpegScans
		fs.MaxJpegScans = 9
		t.Cleanup(func() { fs.MaxJpegScans = previous })
		dir := t.TempDir()
		fileName := filepath.Join(dir, "progressive.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test writes to a temp path
		remaining, err := UploadCheckFile(fileName, false, 150, 1<<20)
		require.Error(t, err)
		assert.Equal(t, int64(1<<20), remaining)
		assert.Contains(t, err.Error(), "progressive.jpg")
		assert.NotContains(t, clean.Error(err), dir)
		assert.NoFileExists(t, fileName)
	})
}

// TestUploadMegapixels verifies that the resolution is read from the file header, and is 0 for videos and RAW files.
func TestUploadMegapixels(t *testing.T) {
	data := testJpeg(t, 3000, 2000)

	t.Run("Jpeg", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "image.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		assert.Equal(t, 6, uploadMegapixels(mediaFile))
	})
	t.Run("JpegContent", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "image.mpo")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		assert.Equal(t, 6, uploadMegapixels(mediaFile))
	})
	t.Run("Heic", func(t *testing.T) {
		mediaFile, err := photoprism.NewMediaFile(copyUploadSample(t, "../../assets/samples/iphone_15_pro.heic", "image.heic"))
		require.NoError(t, err)
		assert.Equal(t, 12, uploadMegapixels(mediaFile))
	})
	t.Run("Avif", func(t *testing.T) {
		mediaFile, err := photoprism.NewMediaFile(copyUploadSample(t, "../../assets/samples/fox.profile0.8bpc.yuv420.avif", "image.avif"))
		require.NoError(t, err)
		assert.Equal(t, 1, uploadMegapixels(mediaFile))
	})
	t.Run("TiffHeader", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "image.tif")
		require.NoError(t, os.WriteFile(fileName, testTiffHeader(4000, 3000, 12), fs.ModeFile)) //nolint:gosec // test writes to a temp path
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		assert.Equal(t, 12, uploadMegapixels(mediaFile))
	})
	t.Run("Raw", func(t *testing.T) {
		mediaFile, err := photoprism.NewMediaFile(copyUploadSample(t, "../../assets/samples/canon_eos_6d.dng", "image.dng"))
		require.NoError(t, err)
		assert.Zero(t, uploadMegapixels(mediaFile))
	})
	t.Run("RawTiffContent", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "image.nef")
		require.NoError(t, os.WriteFile(fileName, testTiffHeader(4000, 3000, 8), fs.ModeFile)) //nolint:gosec // test writes to a temp path
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		require.True(t, mediaFile.IsRaw())
		assert.Zero(t, uploadMegapixels(mediaFile))
	})
	t.Run("RawJpegContent", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "image.raw")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		require.True(t, mediaFile.IsRaw())
		assert.Zero(t, uploadMegapixels(mediaFile))
	})
	t.Run("RawPngContent", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 3000, 2000))))
		fileName := filepath.Join(t.TempDir(), "image.nef")
		require.NoError(t, os.WriteFile(fileName, buf.Bytes(), fs.ModeFile))
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		require.True(t, mediaFile.IsRaw())
		assert.Equal(t, 6, uploadMegapixels(mediaFile))
	})
	t.Run("VideoJpegContent", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "video.mjpeg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		require.True(t, mediaFile.IsVideo())
		assert.Zero(t, uploadMegapixels(mediaFile))
	})
	t.Run("VectorJpegContent", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "image.eps")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		assert.Equal(t, 6, uploadMegapixels(mediaFile))
	})
	t.Run("Video", func(t *testing.T) {
		mediaFile, err := photoprism.NewMediaFile(copyUploadSample(t, "../../pkg/media/video/testdata/isom-avc1.mp4", "video.mp4"))
		require.NoError(t, err)
		assert.Zero(t, uploadMegapixels(mediaFile))
	})
	t.Run("Text", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "notes.txt")
		require.NoError(t, os.WriteFile(fileName, []byte("text"), fs.ModeFile))
		mediaFile, err := photoprism.NewMediaFile(fileName)
		require.NoError(t, err)
		assert.Zero(t, uploadMegapixels(mediaFile))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.Zero(t, uploadMegapixels(nil))
	})
}

// TestUploadUserFilesResolutionLimitZip verifies that archive entries above the limit are rejected.
func TestUploadUserFilesResolutionLimitZip(t *testing.T) {
	app, router, conf := NewApiTest()
	previousStorage, previousAllow, previousNSFW, previousLimit, previousArchives := conf.Options().StoragePath, conf.Options().UploadAllow, conf.Options().UploadNSFW, conf.Options().ResolutionLimit, conf.Options().UploadArchives
	t.Cleanup(func() {
		conf.Options().StoragePath, conf.Options().UploadAllow, conf.Options().UploadNSFW, conf.Options().ResolutionLimit, conf.Options().UploadArchives = previousStorage, previousAllow, previousNSFW, previousLimit, previousArchives
	})
	conf.Options().StoragePath = t.TempDir()
	conf.Options().UploadAllow = "jpg,zip"
	conf.Options().UploadArchives = true
	conf.Options().UploadNSFW = true
	conf.Options().ResolutionLimit = 5
	UploadUserFiles(router)
	authToken := AuthenticateAdmin(app, router)

	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	for name, data := range map[string][]byte{"large.jpg": testJpeg(t, 3000, 2000), "small.jpg": testJpeg(t, 300, 200)} {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())

	const uploadToken = "resolution-zip"
	body, contentType, err := buildMultipart(map[string][]byte{"upload.zip": zbuf.Bytes()})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+uploadToken, body)
	req.Header.Set("Content-Type", contentType)
	header.SetAuthorization(req, authToken)
	out := httptest.NewRecorder()
	app.ServeHTTP(out, req)
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())

	var names []string
	for _, fileName := range findUploadedFilesForToken(t, filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), "upload"), uploadToken) {
		names = append(names, filepath.Base(fileName))
	}
	assert.Contains(t, names, "small.jpg")
	assert.NotContains(t, names, "large.jpg")
}
