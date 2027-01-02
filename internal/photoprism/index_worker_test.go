package photoprism

import (
	"errors"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// countMessages returns how many logged warnings contain s.
func countMessages(hook *test.Hook, s string) (n int) {
	for _, message := range loggedMessages(hook, logrus.WarnLevel) {
		if strings.Contains(message, s) {
			n++
		}
	}

	return n
}

func TestLogSkipped(t *testing.T) {
	t.Run("Skipped", func(t *testing.T) {
		hook := captureLog(t)
		logSkipped(IndexResult{Status: IndexFailed, Err: indexSkipped{errors.New("index: skipped log-skipped.jpg"), "/" + rnd.Base36(8) + "/a.jpg"}})
		assert.Equal(t, 1, countMessages(hook, "index: skipped log-skipped.jpg"))
	})
	t.Run("OtherError", func(t *testing.T) {
		hook := captureLog(t)
		logSkipped(IndexResult{Status: IndexFailed, Err: errors.New("index: could not create preview image for a.cr2")})
		assert.Empty(t, loggedMessages(hook, logrus.WarnLevel))
	})
	t.Run("NoError", func(t *testing.T) {
		hook := captureLog(t)
		logSkipped(IndexResult{Status: IndexAdded})
		assert.Empty(t, loggedMessages(hook, logrus.WarnLevel))
	})
}

func TestWarnSkipped(t *testing.T) {
	hook := captureLog(t)
	a, b := "/"+rnd.Base36(8)+"/a.jpg", "/"+rnd.Base36(8)+"/b.jpg"
	warnSkipped(a, errors.New("warn-skipped a"))
	warnSkipped(a, errors.New("warn-skipped a"))
	warnSkipped(b, errors.New("warn-skipped b"))
	assert.Equal(t, 1, countMessages(hook, "warn-skipped a"))
	assert.Equal(t, 1, countMessages(hook, "warn-skipped b"))
}

func TestFlushSkipped(t *testing.T) {
	hook := captureLog(t)
	saved := unsupportedPaths
	unsupportedPaths = &warnedPaths{limit: 1}
	t.Cleanup(func() { unsupportedPaths = saved })

	warnSkipped("/flush/a.jpg", errors.New("flush-skipped a"))
	warnSkipped("/flush/b.jpg", errors.New("flush-skipped b"))
	warnSkipped("/flush/c.jpg", errors.New("flush-skipped c"))
	flushSkipped()
	flushSkipped()

	assert.Equal(t, 1, countMessages(hook, "flush-skipped a"))
	assert.Zero(t, countMessages(hook, "flush-skipped b"))
	assert.Equal(t, 1, countMessages(hook, "index: skipped 2 more files"))
}

func TestIndexSkipped_Unwrap(t *testing.T) {
	err := indexSkipped{fs.ErrImageTooLarge, "/a.jpg"}
	assert.ErrorIs(t, err, fs.ErrImageTooLarge)
	assert.Equal(t, fs.ErrImageTooLarge.Error(), err.Error())
}

func TestIndexMain_Skipped(t *testing.T) {
	related := func(t *testing.T, fileName string) *RelatedFiles {
		t.Helper()
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		return &RelatedFiles{Main: f, Files: MediaFiles{f}}
	}
	skippedFile := func(t *testing.T, err error) string {
		t.Helper()
		var skipped indexSkipped
		require.True(t, errors.As(err, &skipped))
		return skipped.fileName
	}

	t.Run("Type", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "text.jpg")
		require.NoError(t, os.WriteFile(fileName, []byte("not an image"), fs.ModeFile))
		result := IndexMain(related(t, fileName), nil, IndexOptions{})
		assert.Equal(t, IndexFailed, result.Status)
		assert.Equal(t, fileName, skippedFile(t, result.Err))
		assert.Contains(t, result.Err.Error(), "index: skipped")
	})
	t.Run("RawContent", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "text.dng")
		require.NoError(t, os.WriteFile(fileName, []byte("not a raw file"), fs.ModeFile))
		result := IndexMain(related(t, fileName), nil, IndexOptions{Convert: true})
		assert.Equal(t, IndexFailed, result.Status)
		assert.Equal(t, fileName, skippedFile(t, result.Err))
		assert.Contains(t, result.Err.Error(), "because it has content that does not match its raw format")
	})
	t.Run("Bytes", func(t *testing.T) {
		fileName := filepath.Join("testdata", "flash.jpg")
		result := IndexMain(related(t, fileName), nil, IndexOptions{ByteLimit: 1})
		assert.Equal(t, IndexFailed, result.Status)
		assert.Equal(t, fileName, skippedFile(t, result.Err))
		assert.Contains(t, result.Err.Error(), "exceeds file size limit")
	})
	t.Run("Resolution", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "large.jpg")
		f, err := os.Create(fileName) //nolint:gosec // test file in a temporary directory
		require.NoError(t, err)
		require.NoError(t, jpeg.Encode(f, image.NewGray(image.Rect(0, 0, 2000, 1500)), nil))
		require.NoError(t, f.Close())
		result := IndexMain(related(t, fileName), nil, IndexOptions{ResolutionLimit: 1})
		assert.Equal(t, IndexFailed, result.Status)
		assert.Equal(t, fileName, skippedFile(t, result.Err))
		assert.Contains(t, result.Err.Error(), "exceeds resolution limit (3 / 1 MP)")
	})
}

func TestIndexWorker_Skipped(t *testing.T) {
	hook := captureLog(t)
	fileName := filepath.Join(t.TempDir(), "worker.jpg")
	require.NoError(t, os.WriteFile(fileName, []byte("not an image"), fs.ModeFile))
	f, err := NewMediaFile(fileName)
	require.NoError(t, err)

	jobs := make(chan IndexJob, 2)
	jobs <- IndexJob{FileName: fileName, Related: RelatedFiles{Main: f, Files: MediaFiles{f}}}
	jobs <- IndexJob{FileName: fileName, Related: RelatedFiles{Main: f, Files: MediaFiles{f}}}
	close(jobs)
	IndexWorker(jobs)

	assert.Equal(t, 1, countMessages(hook, "index: skipped "+f.RootRelName()+" because it has an invalid extension"))
}

func TestIndex_StartSkippedOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cfg := config.TestConfig()
	dir := "skipped-" + rnd.Base36(8)
	root := filepath.Join(cfg.OriginalsPath(), dir)
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	cleanupIndexed(t, dir)

	// A mislabeled JPEG, PNG and RAW file of the same name, and a mislabeled JPEG on its own.
	require.NoError(t, fs.MkdirAll(root))
	for name, data := range map[string]string{"DSC_0001.jpg": "jpg", "DSC_0001.png": "png", "DSC_0001.nef": "nef", "DSC_0002.jpg": "alone"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte("not an image: "+data), fs.ModeFile)) //nolint:gosec // G703: test-owned path
	}

	hook := captureLog(t)
	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
	opt := NewIndexOptions(dir, false, false, false, false, true, cfg)

	ind.Start(opt)

	for _, name := range []string{"DSC_0001.jpg", "DSC_0001.png", "DSC_0001.nef", "DSC_0002.jpg"} {
		assert.Equal(t, 1, countMessages(hook, "index: skipped "+dir+"/"+name+" because"), name)
	}

	ind.Start(opt)

	for _, name := range []string{"DSC_0001.jpg", "DSC_0001.png", "DSC_0001.nef", "DSC_0002.jpg"} {
		assert.Equal(t, 1, countMessages(hook, "index: skipped "+dir+"/"+name+" because"), "%s not logged again in the next run", name)
	}

	// A main file above the size limit is logged once as well.
	writeTestJpeg(t, filepath.Join(root, "large.jpg"), 7)
	opt.ByteLimit = 1
	ind.Start(opt)
	ind.Start(opt)
	assert.Equal(t, 1, countMessages(hook, dir+"/large.jpg exceeds file size limit"))
}

// TestIndexMain_RefusedPreview verifies that a RAW whose embedded preview is above the resolution limit is
// reported as skipped from the preview's header, before any decode.
func TestIndexMain_RefusedPreview(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cfg := config.TestConfig()

	if !cfg.ExifToolEnabled() {
		t.Skip("ExifTool must be available")
	}

	opt := cfg.Options()
	darktable, rawTherapee, limit := opt.DisableDarktable, opt.DisableRawTherapee, opt.ResolutionLimit
	t.Cleanup(func() {
		opt.DisableDarktable, opt.DisableRawTherapee, opt.ResolutionLimit = darktable, rawTherapee, limit
	})
	opt.DisableDarktable, opt.DisableRawTherapee, opt.ResolutionLimit = true, true, 2

	fileName := filepath.Join(t.TempDir(), "large-preview.dng")
	raw, err := os.ReadFile(filepath.Join(cfg.SamplesPath(), "canon_eos_6d.dng"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(fileName, raw, fs.ModeFile))
	// #nosec G204 -- arguments are the configured ExifTool binary and test file paths.
	out, err := exec.Command(cfg.ExifToolBin(), "-q", "-overwrite_original", "-PreviewImage<="+writeSizedJpeg(t, 2000, 1500), fileName).CombinedOutput()
	require.NoError(t, err, string(out))

	f, err := NewMediaFile(fileName)
	require.NoError(t, err)

	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
	result := IndexMain(&RelatedFiles{Main: f, Files: MediaFiles{f}}, ind, IndexOptions{Convert: true, ResolutionLimit: 2})

	assert.Equal(t, IndexFailed, result.Status)
	var skipped indexSkipped
	require.True(t, errors.As(result.Err, &skipped), "got %v", result.Err)
	assert.Equal(t, fileName, skipped.fileName)
	assert.ErrorIs(t, result.Err, fs.ErrImageTooLarge)
	assert.Contains(t, result.Err.Error(), "no preview for")
	assert.Contains(t, result.Err.Error(), "(3 / 2 MP)")
}

// TestIndexMain_BmpCompression checks that a BMP file with an unsupported compression is reported as skipped.
func TestIndexMain_BmpCompression(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cfg := config.TestConfig()
	fileName := filepath.Join(t.TempDir(), "compression.bmp")
	require.NoError(t, os.WriteFile(fileName, testPngBmp(t), fs.ModeFile))

	f, err := NewMediaFile(fileName)
	require.NoError(t, err)

	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
	result := IndexMain(&RelatedFiles{Main: f, Files: MediaFiles{f}}, ind, IndexOptions{Convert: true})

	assert.Equal(t, IndexFailed, result.Status)
	var skipped indexSkipped
	require.True(t, errors.As(result.Err, &skipped), "got %v", result.Err)
	assert.Equal(t, fileName, skipped.fileName)
	assert.ErrorIs(t, result.Err, fs.ErrBmpCompression)
}
