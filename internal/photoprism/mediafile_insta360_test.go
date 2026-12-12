package photoprism

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/video"
)

// writeInsta360CaptureFile copies a square image fixture to an INSV capture filename for geometry tests.
func writeInsta360CaptureFile(t *testing.T, dir, name, fixture string) string {
	t.Helper()
	require.NoError(t, fs.MkdirAll(dir))

	// #nosec G304 -- the fixture path is controlled by the test.
	payload, err := os.ReadFile(fixture)
	require.NoError(t, err)

	fileName := filepath.Join(dir, name)
	// #nosec G703 -- the destination directory and filename are controlled by the test.
	require.NoError(t, os.WriteFile(fileName, payload, fs.ModeFile))

	return fileName
}

// TestFindInsta360Capture verifies exact capture grouping and incomplete-pair fallback.
func TestFindInsta360Capture(t *testing.T) {
	t.Run("CompleteWithProxy", func(t *testing.T) {
		dir := t.TempDir()
		leftName := writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/flash.jpg")
		writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.insv", "testdata/flash.jpg")
		writeInsta360CaptureFile(t, dir, "LRV_20220625_140410_11_008.insv", "testdata/flash.jpg")

		left, err := NewMediaFile(leftName)
		require.NoError(t, err)
		capture := FindInsta360Capture(left)
		require.NotNil(t, capture)
		assert.True(t, capture.ValidPair())
		assert.Len(t, capture.Files(), 3)
		assert.Equal(t, media.Insta360VideoLeft, capture.Name.Role)
	})
	t.Run("Incomplete", func(t *testing.T) {
		dir := t.TempDir()
		left, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/flash.jpg"))
		require.NoError(t, err)
		capture := FindInsta360Capture(left)
		require.NotNil(t, capture)
		assert.False(t, capture.ValidPair())
		assert.Len(t, capture.Files(), 1)
	})
	t.Run("Unrelated", func(t *testing.T) {
		file, err := NewMediaFile("testdata/insta360.insv")
		require.NoError(t, err)
		assert.Nil(t, FindInsta360Capture(file))
	})
	t.Run("Photo", func(t *testing.T) {
		// Photos are never split by lens, so photo files with lens codes are not captures.
		dir := t.TempDir()
		left, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_00_008.insp", "testdata/flash.jpg"))
		require.NoError(t, err)
		right, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_10_008.insp", "testdata/flash.jpg"))
		require.NoError(t, err)

		assert.Nil(t, FindInsta360Capture(left))
		assert.Nil(t, FindInsta360Capture(right))
	})
	t.Run("PhotoSingleFileCaptureName", func(t *testing.T) {
		dir := t.TempDir()
		fileName := writeInsta360CaptureFile(t, dir, "IMG_20231015_101112_00_123.insp", "testdata/insta360.insp")
		file, err := NewMediaFile(fileName)
		require.NoError(t, err)

		assert.Nil(t, FindInsta360Capture(file))

		related, err := file.RelatedFiles(false)
		require.NoError(t, err)
		assert.Len(t, related.Files, 1)
		assert.Equal(t, fileName, related.Main.FileName())
	})
	t.Run("CaseVariant", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/flash.jpg")
		writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.insv", "testdata/flash.jpg")
		variant, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "vid_20220625_140410_00_008.insv", "testdata/flash.jpg"))
		require.NoError(t, err)
		upperExt, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.INSV", "testdata/flash.jpg"))
		require.NoError(t, err)

		assert.Nil(t, FindInsta360Capture(variant))
		assert.Nil(t, FindInsta360Capture(upperExt))
	})
	t.Run("PhotoSingleFile", func(t *testing.T) {
		file, err := NewMediaFile("testdata/insta360.insp")
		require.NoError(t, err)
		assert.Nil(t, FindInsta360Capture(file))
	})
}

// TestInsta360SkipConvert verifies that only the right lens and proxy of a video capture are skipped.
func TestInsta360SkipConvert(t *testing.T) {
	dir := t.TempDir()
	names := map[string]bool{
		"VID_20220625_140410_00_008.insv": false,
		"VID_20220625_140410_10_008.insv": true,
		"LRV_20220625_140410_11_008.insv": true,
		"IMG_20220625_140410_00_008.insp": false,
		"IMG_20220625_140410_10_008.insp": false,
	}

	for name := range names {
		writeInsta360CaptureFile(t, dir, name, "testdata/flash.jpg")
	}

	for name, skip := range names {
		f, err := NewMediaFile(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, skip, insta360SkipConvert(f), name)
	}

	single, err := NewMediaFile("testdata/insta360.insp")
	require.NoError(t, err)
	assert.False(t, insta360SkipConvert(single))
	assert.False(t, insta360SkipConvert(nil))

	t.Run("Proxy", func(t *testing.T) {
		proxyDir := t.TempDir()
		proxy, proxyErr := NewMediaFile(writeInsta360CaptureFile(t, proxyDir, "LRV_20240415_213145_01_035.lrv", "testdata/flash.jpg"))
		require.NoError(t, proxyErr)
		assert.True(t, insta360SkipConvert(proxy))

		left, leftErr := NewMediaFile(writeInsta360CaptureFile(t, proxyDir, "VID_20240415_213145_00_035.insv", "testdata/flash.jpg"))
		require.NoError(t, leftErr)
		assert.True(t, insta360SkipConvert(proxy))
		assert.False(t, insta360SkipConvert(left))

		other, otherErr := NewMediaFile(writeInsta360CaptureFile(t, proxyDir, "GL010123.LRV", "testdata/flash.jpg"))
		require.NoError(t, otherErr)
		assert.True(t, insta360SkipConvert(other))
	})
}

// TestInsta360ProxyPartner verifies that a left lens and its LRV proxy find each other by name.
func TestInsta360ProxyPartner(t *testing.T) {
	dir := t.TempDir()
	leftName := writeInsta360CaptureFile(t, dir, "VID_20240415_213145_00_035.insv", "testdata/flash.jpg")
	proxyName := writeInsta360CaptureFile(t, dir, "LRV_20240415_213145_01_035.lrv", "testdata/flash.jpg")

	left, err := NewMediaFile(leftName)
	require.NoError(t, err)
	proxy, err := NewMediaFile(proxyName)
	require.NoError(t, err)

	assert.Equal(t, proxyName, insta360ProxyPartner(left))
	assert.Equal(t, leftName, insta360ProxyPartner(proxy))

	for _, name := range []string{
		"VID_20240415_213145_10_035.insv",
		"LRV_20240415_213145_11_035.insv",
		"lrv_20240415_213145_01_036.lrv",
		"LRV_20240415_213145_01_037.LRV",
		"LRV_20240415_213145_01_038.lrv",
		"vid_20240415_213145_00_039.insv",
	} {
		f, fileErr := NewMediaFile(writeInsta360CaptureFile(t, dir, name, "testdata/flash.jpg"))
		require.NoError(t, fileErr)
		assert.Equal(t, "", insta360ProxyPartner(f), name)
	}

	assert.Equal(t, "", insta360ProxyPartner(nil))
}

// TestForceDewarpPreview verifies that only forced runs replace recognized 360° previews.
func TestForceDewarpPreview(t *testing.T) {
	dir := t.TempDir()
	leftName := writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/flash.jpg")
	writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.insv", "testdata/flash.jpg")

	left, err := NewMediaFile(leftName)
	if err != nil {
		t.Fatal(err)
	}

	ordinary, err := NewMediaFile("testdata/flash.jpg")
	if err != nil {
		t.Fatal(err)
	}

	assert.True(t, forceDewarpPreview(left, true))
	assert.False(t, forceDewarpPreview(left, false))
	assert.False(t, forceDewarpPreview(ordinary, true))
	assert.False(t, forceDewarpPreview(nil, true))
}

// newInsta360PreviewFixture writes a complete capture below the originals path and returns its left
// lens and the sidecar directory for its previews.
func newInsta360PreviewFixture(t *testing.T, dir string) (*MediaFile, string) {
	t.Helper()
	conf := config.TestConfig()
	originals := filepath.Join(conf.OriginalsPath(), dir)
	sidecars := filepath.Join(conf.SidecarPath(), dir)
	t.Cleanup(func() {
		_ = os.RemoveAll(originals)
		_ = os.RemoveAll(sidecars)
	})

	if !conf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to create synthetic capture files")
	}

	// The lens files are square videos, as the content of both lenses must match their type.
	writeInsta360StackMedia(t, conf, originals, "VID_20220625_140410_00_008.insv")
	writeInsta360StackMedia(t, conf, originals, "VID_20220625_140410_10_008.insv")
	writeInsta360StackMedia(t, conf, originals, "LRV_20220625_140410_11_008.insv")
	left, err := NewMediaFile(filepath.Join(originals, "VID_20220625_140410_00_008.insv"))
	require.NoError(t, err)

	return left, sidecars
}

// TestInsta360PairPreview verifies that only the preview of a complete capture's left lens is recognized.
func TestInsta360PairPreview(t *testing.T) {
	left, sidecars := newInsta360PreviewFixture(t, "pair-preview")

	for name, expected := range map[string]bool{
		"VID_20220625_140410_00_008.insv.jpg": true,
		"VID_20220625_140410_10_008.insv.jpg": false,
		"LRV_20220625_140410_11_008.insv.jpg": false,
		"VID_20220625_140410_00_008.insv.avc": false,
	} {
		preview, err := NewMediaFile(writeInsta360CaptureFile(t, sidecars, name, "testdata/insta360.insp.jpg"))
		require.NoError(t, err)
		capture := insta360PairPreview(preview)
		assert.Equal(t, expected, capture != nil, name)
		if capture != nil {
			assert.Equal(t, left.FileName(), capture.Left.FileName())
		}
	}

	t.Run("IncompleteCapture", func(t *testing.T) {
		_, sidecars := newInsta360PreviewFixture(t, "pair-preview-incomplete")
		require.NoError(t, os.Remove(filepath.Join(Config().OriginalsPath(), "pair-preview-incomplete", "VID_20220625_140410_10_008.insv")))
		preview, err := NewMediaFile(writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_00_008.insv.jpg", "testdata/insta360.insp.jpg"))
		require.NoError(t, err)
		assert.Nil(t, insta360PairPreview(preview))
	})
	t.Run("Ordinary", func(t *testing.T) {
		ordinary, err := NewMediaFile("testdata/flash.jpg")
		require.NoError(t, err)
		assert.Nil(t, insta360PairPreview(ordinary))
		assert.Nil(t, insta360PairPreview(nil))
	})
}

// TestInsta360RightLensSidecar verifies that only sidecars of a complete capture's right lens are recognized.
func TestInsta360RightLensSidecar(t *testing.T) {
	_, sidecars := newInsta360PreviewFixture(t, "right-lens-sidecar")

	for name, expected := range map[string]bool{
		"VID_20220625_140410_00_008.insv.jpg": false,
		"VID_20220625_140410_10_008.insv.jpg": true,
		"VID_20220625_140410_10_008.insv.avc": true,
		"LRV_20220625_140410_11_008.insv.jpg": false,
	} {
		sidecar, err := NewMediaFile(writeInsta360CaptureFile(t, sidecars, name, "testdata/flash.jpg"))
		require.NoError(t, err)
		assert.Equal(t, expected, insta360RightLensSidecar(sidecar), name)
	}

	ordinary, err := NewMediaFile("testdata/flash.jpg")
	require.NoError(t, err)
	assert.False(t, insta360RightLensSidecar(ordinary))
	assert.False(t, insta360RightLensSidecar(nil))
}

// TestInsta360StalePreview verifies that a left lens preview is stale while the right lens is pending,
// unless the preview has a 2:1 aspect ratio.
func TestInsta360StalePreview(t *testing.T) {
	rightLens := func(t *testing.T, dir string) MediaFiles {
		right, err := NewMediaFile(filepath.Join(Config().OriginalsPath(), dir, "VID_20220625_140410_10_008.insv"))
		require.NoError(t, err)
		return MediaFiles{right}
	}

	t.Run("Square", func(t *testing.T) {
		left, sidecars := newInsta360PreviewFixture(t, "stale-preview-square")
		writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_00_008.insv.jpg", "testdata/flash.jpg")
		assert.True(t, insta360StalePreview(left, rightLens(t, "stale-preview-square")))
	})
	t.Run("SidecarVariant", func(t *testing.T) {
		// Only the names PhotoPrism generates are previews in the sidecar folder.
		left, sidecars := newInsta360PreviewFixture(t, "stale-preview-variant")
		writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_00_008.insv.JPG", "testdata/flash.jpg")
		assert.False(t, insta360StalePreview(left, rightLens(t, "stale-preview-variant")))
	})
	t.Run("RightLensTypeMismatch", func(t *testing.T) {
		left, sidecars := newInsta360PreviewFixture(t, "stale-preview-mismatch")
		writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_00_008.insv.jpg", "testdata/flash.jpg")
		writeInsta360Photo(t, Config(), filepath.Join(Config().OriginalsPath(), "stale-preview-mismatch", "VID_20220625_140410_10_008.insv"), "320x320")
		assert.False(t, insta360StalePreview(left, rightLens(t, "stale-preview-mismatch")))
	})
	t.Run("RightLensIndexed", func(t *testing.T) {
		left, sidecars := newInsta360PreviewFixture(t, "stale-preview-indexed")
		writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_00_008.insv.jpg", "testdata/flash.jpg")
		assert.False(t, insta360StalePreview(left, MediaFiles{left}))
		assert.False(t, insta360StalePreview(left, nil))
	})
	t.Run("Combined", func(t *testing.T) {
		left, sidecars := newInsta360PreviewFixture(t, "stale-preview-combined")
		writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_00_008.insv.jpg", "testdata/insta360.insp.jpg")
		assert.False(t, insta360StalePreview(left, rightLens(t, "stale-preview-combined")))
	})
	t.Run("NoPreview", func(t *testing.T) {
		left, _ := newInsta360PreviewFixture(t, "stale-preview-none")
		assert.False(t, insta360StalePreview(left, rightLens(t, "stale-preview-none")))
	})
	t.Run("RightLens", func(t *testing.T) {
		_, sidecars := newInsta360PreviewFixture(t, "stale-preview-right")
		writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_10_008.insv.jpg", "testdata/flash.jpg")
		pending := rightLens(t, "stale-preview-right")
		assert.False(t, insta360StalePreview(pending[0], pending))
	})
	t.Run("Ordinary", func(t *testing.T) {
		ordinary, err := NewMediaFile("testdata/flash.jpg")
		require.NoError(t, err)
		assert.False(t, insta360StalePreview(ordinary, MediaFiles{ordinary}))
		assert.False(t, insta360StalePreview(nil, nil))
	})
}

// TestInsta360RelatedPreviews verifies that the existing previews of capture files are grouped by their generated names.
func TestInsta360RelatedPreviews(t *testing.T) {
	left, sidecars := newInsta360PreviewFixture(t, "related-previews")
	generated := writeInsta360CaptureFile(t, sidecars, "VID_20220625_140410_10_008.insv.jpg", "testdata/flash.jpg")
	variant := writeInsta360CaptureFile(t, sidecars, "LRV_20220625_140410_11_008.insv.JPG", "testdata/flash.jpg")

	related, err := left.RelatedFiles(false)
	require.NoError(t, err)

	var names []string
	for _, f := range related.Files {
		names = append(names, f.FileName())
	}

	assert.Contains(t, names, generated)
	assert.NotContains(t, names, variant)
}

// TestInsta360Capture_MemberPreview verifies that only previews of the right lens and proxy match.
func TestInsta360Capture_MemberPreview(t *testing.T) {
	left, _ := newInsta360PreviewFixture(t, "member-preview")
	capture := FindInsta360Capture(left)
	require.NotNil(t, capture)

	assert.True(t, capture.MemberPreview("member-preview/VID_20220625_140410_10_008.insv.jpg"))
	assert.True(t, capture.MemberPreview("member-preview/LRV_20220625_140410_11_008.insv.jpg"))
	assert.False(t, capture.MemberPreview("member-preview/VID_20220625_140410_00_008.insv.jpg"))
	assert.False(t, capture.MemberPreview("other/VID_20220625_140410_10_008.insv.jpg"))
	assert.False(t, capture.MemberPreview(""))
	assert.False(t, (*Insta360Capture)(nil).MemberPreview("member-preview/VID_20220625_140410_10_008.insv.jpg"))
}

// TestDewarpedVideoFile verifies direct AVC selection, LRV fallback, and fail-closed behavior.
func TestDewarpedVideoFile(t *testing.T) {
	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	conf := config.TestConfig()
	dir := t.TempDir()
	leftName := writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/flash.jpg")
	writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.insv", "testdata/flash.jpg")
	proxyName := writeInsta360CaptureFile(t, dir, "LRV_20220625_140410_11_008.insv", "testdata/flash.jpg")

	left, err := NewMediaFile(leftName)
	require.NoError(t, err)
	proxy, err := NewMediaFile(proxyName)
	require.NoError(t, err)
	assert.Nil(t, DewarpedVideoFile(left))

	proxyAvcName, err := fs.FileName(proxy.FileName(), conf.SidecarPath(), conf.OriginalsPath(), fs.ExtAvc)
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Remove(proxyAvcName) })
	videoFixture, err := NewMediaFile(conf.SamplesPath() + "/blue-go-video.mp4")
	require.NoError(t, err)
	require.NoError(t, videoFixture.Copy(proxyAvcName, false))
	proxyAvc := DewarpedVideoFile(left)
	require.NotNil(t, proxyAvc)
	assert.Equal(t, proxyAvcName, proxyAvc.FileName())

	leftAvcName, err := fs.FileName(left.FileName(), conf.SidecarPath(), conf.OriginalsPath(), fs.ExtAvc)
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Remove(leftAvcName) })
	require.NoError(t, videoFixture.Copy(leftAvcName, false))
	leftAvc := DewarpedVideoFile(left)
	require.NotNil(t, leftAvc)
	assert.Equal(t, leftAvcName, leftAvc.FileName())

	ordinary, err := NewMediaFile("testdata/flash.jpg")
	require.NoError(t, err)
	assert.Nil(t, DewarpedVideoFile(ordinary))
	assert.Nil(t, DewarpedVideoFile(nil))
}

func TestInsta360PlaybackFile(t *testing.T) {
	conf := config.TestConfig()
	if !conf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to create synthetic capture files")
	}
	testconfig.CleanupTestRemoveOriginalsSidecar(t)

	// newCapture returns the left lens of a square capture, with a right lens that holds JPEG bytes
	// unless dewarpable is set.
	newCapture := func(t *testing.T, dewarpable bool) *MediaFile {
		dir := t.TempDir()
		writeInsta360StackMedia(t, conf, dir, insta360StackLeft)
		if dewarpable {
			writeInsta360StackMedia(t, conf, dir, insta360StackRight)
		} else {
			writeInsta360Photo(t, conf, filepath.Join(dir, insta360StackRight), "320x320")
		}
		left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
		require.NoError(t, err)
		return left
	}

	// addAvc copies a video fixture to the AVC sidecar name of m.
	addAvc := func(t *testing.T, m *MediaFile) string {
		avcName, err := fs.FileName(m.FileName(), conf.SidecarPath(), conf.OriginalsPath(), fs.ExtAvc)
		require.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(avcName) })
		require.NoError(t, fs.Copy(filepath.Join(conf.SamplesPath(), "blue-go-video.mp4"), avcName, false))
		return avcName
	}

	t.Run("NotReady", func(t *testing.T) {
		left := newCapture(t, true)
		playable, ready := Insta360PlaybackFile(left)
		assert.False(t, ready)
		assert.Nil(t, playable)
	})
	t.Run("Dewarped", func(t *testing.T) {
		left := newCapture(t, true)
		avcName := addAvc(t, left)
		playable, ready := Insta360PlaybackFile(left)
		require.True(t, ready)
		assert.Equal(t, avcName, playable.FileName())
	})
	t.Run("NotDewarpable", func(t *testing.T) {
		left := newCapture(t, false)
		assert.True(t, left.Insta360Fisheye())
		assert.False(t, left.DewarpableInsv())
		playable, ready := Insta360PlaybackFile(left)
		require.True(t, ready)
		assert.Same(t, left, playable, "the lens is played as it is")
	})
	t.Run("NotMp4Lens", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360StackMedia(t, conf, dir, insta360StackLeft)
		writeInsta360LensContent(t, conf, filepath.Join(dir, insta360StackRight), "matroska")
		left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
		require.NoError(t, err)
		playable, ready := Insta360PlaybackFile(left)
		require.True(t, ready)
		assert.Same(t, left, playable, "the lens is played as it is")
	})
	t.Run("NotDewarpableWithDerivative", func(t *testing.T) {
		left := newCapture(t, false)
		avcName := addAvc(t, left)
		playable, ready := Insta360PlaybackFile(left)
		require.True(t, ready)
		assert.Equal(t, avcName, playable.FileName(), "an existing derivative is played")
	})
	t.Run("Ordinary", func(t *testing.T) {
		mf, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "blue-go-video.mp4"))
		require.NoError(t, err)
		playable, ready := Insta360PlaybackFile(mf)
		require.True(t, ready)
		assert.Same(t, mf, playable)
	})
	t.Run("Nil", func(t *testing.T) {
		playable, ready := Insta360PlaybackFile(nil)
		assert.False(t, ready)
		assert.Nil(t, playable)
	})
}

func TestMediaFile_Insta360Fisheye(t *testing.T) {
	conf := config.TestConfig()
	if !conf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to create synthetic capture files")
	}

	t.Run("Pair", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360StackMedia(t, conf, dir, insta360StackLeft)
		writeInsta360StackMedia(t, conf, dir, insta360StackRight)
		left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
		require.NoError(t, err)
		assert.True(t, left.Insta360Fisheye())
	})
	t.Run("RightLensTypeMismatch", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360StackMedia(t, conf, dir, insta360StackLeft)
		writeInsta360Photo(t, conf, filepath.Join(dir, insta360StackRight), "320x320")
		left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
		require.NoError(t, err)
		assert.True(t, left.Insta360Fisheye())
	})
	t.Run("LoneLens", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360StackMedia(t, conf, dir, insta360StackLeft)
		left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
		require.NoError(t, err)
		assert.False(t, left.Insta360Fisheye())
	})
	t.Run("DualFisheyeFrame", func(t *testing.T) {
		mf, err := NewMediaFile("testdata/insta360.insv")
		require.NoError(t, err)
		assert.True(t, mf.Insta360Fisheye())
	})
	t.Run("DualStream", func(t *testing.T) {
		mf := newInsta360StreamFile(t, t.TempDir(), "dual.insv")
		mf.width, mf.height = 64, 64
		assert.True(t, mf.Insta360Fisheye())
	})
	t.Run("Ordinary", func(t *testing.T) {
		mf, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "blue-go-video.mp4"))
		require.NoError(t, err)
		assert.False(t, mf.Insta360Fisheye())
		assert.False(t, (*MediaFile)(nil).Insta360Fisheye())
	})
}

// TestInsta360Capture_ValidPair verifies geometry and timing safeguards.
func TestInsta360Capture_ValidPair(t *testing.T) {
	dir := t.TempDir()
	left, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/flash.jpg"))
	require.NoError(t, err)
	right, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.insv", "testdata/flash.jpg"))
	require.NoError(t, err)
	left.width, left.height = 3072, 3072
	right.width, right.height = 3072, 3072
	capture := &Insta360Capture{Left: left, Right: right}

	assert.True(t, capture.ValidPair())
	invalidRight, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_009.insv", "testdata/2015-02-04.jpg"))
	require.NoError(t, err)
	invalidRight.width, invalidRight.height = 1920, 1080
	assert.False(t, (&Insta360Capture{Left: left, Right: invalidRight}).ValidPair())
	assert.False(t, (*Insta360Capture)(nil).ValidPair())

	// Only video lens files can form a pair.
	photo, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_10_008.insp", "testdata/flash.jpg"))
	require.NoError(t, err)
	photo.width, photo.height = 3072, 3072
	assert.False(t, (&Insta360Capture{Left: left, Right: photo}).ValidPair())
}

func TestInsta360LensContainer(t *testing.T) {
	cnf := config.TestConfig()
	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to create synthetic capture files")
	}

	dir := t.TempDir()

	t.Run("Mp4", func(t *testing.T) {
		writeInsta360StackMedia(t, cnf, dir, insta360StackLeft)
		assert.True(t, insta360LensContainer(filepath.Join(dir, insta360StackLeft)))
		assert.True(t, insta360LensContainer("testdata/insta360.insv"))
	})
	t.Run("QuickTime", func(t *testing.T) {
		fileName := filepath.Join(dir, "quicktime.insv")
		writeInsta360LensContent(t, cnf, fileName, "mov")
		assert.True(t, insta360LensContainer(fileName))
	})
	t.Run("Matroska", func(t *testing.T) {
		fileName := filepath.Join(dir, "matroska.insv")
		writeInsta360LensContent(t, cnf, fileName, "matroska")
		assert.False(t, insta360LensContainer(fileName))
	})
	t.Run("Text", func(t *testing.T) {
		fileName := filepath.Join(dir, "text.insv")
		writeInsta360LensContent(t, cnf, fileName, "text")
		assert.False(t, insta360LensContainer(fileName))
	})
	t.Run("Other", func(t *testing.T) {
		assert.False(t, insta360LensContainer("testdata/flash.jpg"))
		assert.False(t, insta360LensContainer(filepath.Join(dir, "missing.insv")))
	})
}

func TestInsta360Capture_Dewarpable(t *testing.T) {
	cnf := config.TestConfig()
	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to create synthetic capture files")
	}

	t.Run("Pair", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360StackMedia(t, cnf, dir, insta360StackLeft)
		writeInsta360StackMedia(t, cnf, dir, insta360StackRight)
		left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
		require.NoError(t, err)
		capture := FindInsta360Capture(left)
		assert.True(t, capture.Dewarpable())
		assert.True(t, left.DewarpableInsv())
	})
	t.Run("RightLensTypeMismatch", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360StackMedia(t, cnf, dir, insta360StackLeft)
		writeInsta360Photo(t, cnf, filepath.Join(dir, insta360StackRight), "320x320")
		left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
		require.NoError(t, err)
		capture := FindInsta360Capture(left)
		assert.True(t, capture.ValidPair(), "the capture stays grouped")
		assert.False(t, capture.Dewarpable())
		assert.False(t, left.DewarpableInsv())
	})
	t.Run("RightLensNotMp4", func(t *testing.T) {
		for _, content := range []string{"matroska", "text"} {
			dir := t.TempDir()
			writeInsta360StackMedia(t, cnf, dir, insta360StackLeft)
			writeInsta360LensContent(t, cnf, filepath.Join(dir, insta360StackRight), content)
			left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
			require.NoError(t, err)
			capture := FindInsta360Capture(left)
			require.NoError(t, capture.Right.CheckType(), content)
			assert.True(t, capture.ValidPair(), content)
			assert.False(t, capture.Dewarpable(), content)
			assert.False(t, left.DewarpableInsv(), content)
		}
	})
	t.Run("LeftLensTypeMismatch", func(t *testing.T) {
		dir := t.TempDir()
		writeInsta360Photo(t, cnf, filepath.Join(dir, insta360StackLeft), "320x320")
		writeInsta360StackMedia(t, cnf, dir, insta360StackRight)
		right, err := NewMediaFile(filepath.Join(dir, insta360StackRight))
		require.NoError(t, err)
		capture := FindInsta360Capture(right)
		assert.True(t, capture.ValidPair(), "the capture stays grouped")
		assert.False(t, capture.Dewarpable())
	})
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, (*Insta360Capture)(nil).Dewarpable())
	})
}

// TestAbsDuration verifies duration normalization.
func TestAbsDuration(t *testing.T) {
	assert.Equal(t, absDuration(-5), absDuration(5))
}

// newInsta360StreamFile copies the two-stream video fixture to name below dir and returns it with
// unknown dimensions, as an .insv without readable metadata.
func newInsta360StreamFile(t *testing.T, dir, name string) *MediaFile {
	t.Helper()
	require.NoError(t, fs.MkdirAll(dir))
	fileName := filepath.Join(dir, name)
	require.NoError(t, fs.Copy("../../pkg/media/video/testdata/two-stream.mp4", fileName, false))

	m, err := NewMediaFile(fileName)
	require.NoError(t, err)
	m.width, m.height = 0, 0

	return m
}

// TestMediaFile_Insta360DualStream verifies that only an .insv with two equal square streams matches.
func TestMediaFile_Insta360DualStream(t *testing.T) {
	dir := t.TempDir()

	assert.True(t, newInsta360StreamFile(t, dir, "dual.insv").Insta360DualStream())
	assert.False(t, newInsta360StreamFile(t, dir, "dual.mp4").Insta360DualStream())

	single := newInsta360StreamFile(t, dir, "single.insv")
	single.videoOnce.Do(func() {})
	single.videoInfo.TrackSizes = []video.TrackSize{{Width: 64, Height: 64}}
	assert.False(t, single.Insta360DualStream())

	unequal := newInsta360StreamFile(t, dir, "unequal.insv")
	unequal.videoOnce.Do(func() {})
	unequal.videoInfo.TrackSizes = []video.TrackSize{{Width: 64, Height: 64}, {Width: 32, Height: 32}}
	assert.False(t, unequal.Insta360DualStream())

	wide := newInsta360StreamFile(t, dir, "wide.insv")
	wide.videoOnce.Do(func() {})
	wide.videoInfo.TrackSizes = []video.TrackSize{{Width: 128, Height: 64}, {Width: 128, Height: 64}}
	assert.False(t, wide.Insta360DualStream())

	assert.False(t, (*MediaFile)(nil).Insta360DualStream())
}

// TestMediaFile_DualFisheyeLayoutTrackSize verifies that an .insv without known dimensions uses the
// size of its first video track.
func TestMediaFile_DualFisheyeLayoutTrackSize(t *testing.T) {
	dir := t.TempDir()

	assert.False(t, newInsta360StreamFile(t, dir, "square.insv").DualFisheyeLayout())

	wide := newInsta360StreamFile(t, dir, "wide.insv")
	wide.videoOnce.Do(func() {})
	wide.videoInfo.TrackSizes = []video.TrackSize{{Width: 768, Height: 384}}
	assert.True(t, wide.DualFisheyeLayout())

	unknown := newInsta360StreamFile(t, dir, "unknown.insv")
	unknown.videoOnce.Do(func() {})
	assert.True(t, unknown.DualFisheyeLayout())
}

// TestInsta360ExpectsDewarp verifies which Insta360 originals are expected to get a dewarped preview.
func TestInsta360ExpectsDewarp(t *testing.T) {
	dir := t.TempDir()

	assert.True(t, insta360ExpectsDewarp(newInsta360StreamFile(t, dir, "dual.insv")))

	single := newInsta360StreamFile(t, dir, "single.insv")
	single.videoOnce.Do(func() {})
	single.videoInfo.TrackSizes = []video.TrackSize{{Width: 64, Height: 64}}
	assert.False(t, insta360ExpectsDewarp(single))

	insp, err := NewMediaFile("testdata/insta360.insp")
	require.NoError(t, err)
	assert.True(t, insta360ExpectsDewarp(insp))

	ordinary, err := NewMediaFile("testdata/flash.jpg")
	require.NoError(t, err)
	assert.False(t, insta360ExpectsDewarp(ordinary))
	assert.False(t, insta360ExpectsDewarp(nil))
}

// TestInsta360OriginalName verifies that only canonical capture names of .insv files are parsed.
func TestInsta360OriginalName(t *testing.T) {
	for original, ok := range map[string]bool{
		"VID_20220625_140410_10_008.insv":        true,
		"upload/VID_20220625_140410_00_008.insv": true,
		"LRV_20220625_140410_11_008.insv":        true,
		"vid_20220625_140410_10_008.insv":        false,
		"VID_20220625_140410_10_008.mp4":         false,
		"IMG_20220625_140410_10_008.insp":        false,
		"":                                       false,
	} {
		_, parsed := insta360OriginalName(entity.File{FileName: "2022/06/20220625_140410_ABCD1234.insv", OriginalName: original})
		assert.Equal(t, ok, parsed, original)
	}

	_, parsed := insta360OriginalName(entity.File{FileName: "2022/06/20220625_140410_ABCD1234.mp4", OriginalName: "VID_20220625_140410_10_008.insv"})
	assert.False(t, parsed)
}

// TestFindImportedInsta360Capture verifies that renamed capture files are found by their original names
// among the files of the same photo in the same folder.
func TestFindImportedInsta360Capture(t *testing.T) {
	folder := "insta360importedcapture"
	cfg := config.NewMinimalTestConfigWithDb(folder, filepath.Join(t.TempDir(), "storage"))
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	photo := entity.NewPhoto(true)
	require.NoError(t, photo.Create())
	other := entity.NewPhoto(true)
	require.NoError(t, other.Create())

	add := func(photo entity.Photo, fileName, originalName string) *MediaFile {
		t.Helper()
		m, err := NewMediaFile(writeInsta360CaptureFile(t, filepath.Join(cfg.OriginalsPath(), filepath.Dir(fileName)), filepath.Base(fileName), "testdata/flash.jpg"))
		require.NoError(t, err)
		require.NoError(t, (&entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals,
			FileName: fileName, FileHash: m.Hash(), FileType: fs.VideoInsv.String(), OriginalName: originalName}).Create())
		return m
	}

	left := add(photo, folder+"/20220625_140410_AAAA0001.insv", "VID_20220625_140410_00_008.insv")
	add(photo, folder+"/20220625_140410_AAAA0001.00002.insv", "VID_20220625_140410_10_009.insv")
	add(photo, folder+"/20220625_140410_BBBB0009.insv", "VID_20220625_140410_10_008.insv")
	right := add(photo, folder+"/20220625_140410_AAAA0001.00001.insv", "VID_20220625_140410_10_008.insv")
	add(photo, folder+"/other/20220625_140410_AAAA0001.00003.insv", "LRV_20220625_140410_11_008.insv")
	add(other, folder+"/20220625_140410_AAAA0001.00004.insv", "LRV_20220625_140410_11_008.insv")
	add(photo, folder+"/20220625_140410_AAAA0001.00005.insv", "upload/LRV_20220625_140410_11_008.insv")

	for _, f := range []*MediaFile{left, right} {
		capture := FindInsta360Capture(f)
		require.NotNil(t, capture)
		require.NotNil(t, capture.Left)
		require.NotNil(t, capture.Right)
		assert.Equal(t, left.FileName(), capture.Left.FileName())
		assert.Equal(t, right.FileName(), capture.Right.FileName())
		assert.Nil(t, capture.Proxy)
	}

	unindexed, err := NewMediaFile(writeInsta360CaptureFile(t, filepath.Join(cfg.OriginalsPath(), folder), "unindexed.insv", "testdata/flash.jpg"))
	require.NoError(t, err)
	assert.Nil(t, FindInsta360Capture(unindexed))

	outside, err := NewMediaFile(writeInsta360CaptureFile(t, t.TempDir(), "20220625_140410_AAAA0001.insv", "testdata/flash.jpg"))
	require.NoError(t, err)
	assert.Nil(t, FindInsta360Capture(outside))
}

// TestParseInsta360OriginalName verifies that only canonical capture names are accepted.
func TestParseInsta360OriginalName(t *testing.T) {
	for original, ok := range map[string]bool{
		"VID_20220625_140410_00_008.insv":        true,
		"upload/LRV_20220625_140410_11_008.insv": true,
		"VID_20220625_140410_00_008.INSV":        false,
		"VID_20220625_140410_00_008.jpg":         false,
		"":                                       false,
	} {
		_, parsed := parseInsta360OriginalName(original)
		assert.Equal(t, ok, parsed, original)
	}
}

// TestInsta360ImportedMember verifies that only the right lens and proxy of the main file's capture match.
func TestInsta360ImportedMember(t *testing.T) {
	main := "upload/VID_20220625_140410_00_008.insv"

	assert.True(t, insta360ImportedMember(main, "upload/VID_20220625_140410_10_008.insv"))
	assert.True(t, insta360ImportedMember(main, "upload/LRV_20220625_140410_11_008.insv"))
	assert.False(t, insta360ImportedMember(main, main))
	assert.False(t, insta360ImportedMember(main, "upload/VID_20220625_140410_10_009.insv"))
	assert.False(t, insta360ImportedMember(main, "other/VID_20220625_140410_10_008.insv"))
	assert.False(t, insta360ImportedMember(main, "upload/VID_20220625_140411_10_008.insv"))
	assert.False(t, insta360ImportedMember(main, "upload/IMG_1234.jpg"))
	assert.False(t, insta360ImportedMember(main, ""))
	assert.False(t, insta360ImportedMember("upload/VID_20220625_140410_10_008.insv", "upload/LRV_20220625_140410_11_008.insv"))
	assert.False(t, insta360ImportedMember("IMG_1234.jpg", "upload/VID_20220625_140410_10_008.insv"))
}

// TestInsta360ImportOrder verifies that only the left lens of a complete capture is moved to the front.
func TestInsta360ImportOrder(t *testing.T) {
	dir := t.TempDir()
	left, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/flash.jpg"))
	require.NoError(t, err)
	right, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.insv", "testdata/flash.jpg"))
	require.NoError(t, err)
	proxy, err := NewMediaFile(writeInsta360CaptureFile(t, dir, "LRV_20220625_140410_11_008.insv", "testdata/flash.jpg"))
	require.NoError(t, err)

	ordered := insta360ImportOrder(RelatedFiles{Main: left, Files: MediaFiles{proxy, left, right}})
	require.Len(t, ordered, 3)
	assert.Equal(t, left.FileName(), ordered[0].FileName())
	assert.Equal(t, proxy.FileName(), ordered[1].FileName())
	assert.Equal(t, right.FileName(), ordered[2].FileName())

	// Other groups keep their order.
	ordinary, err := NewMediaFile("testdata/flash.jpg")
	require.NoError(t, err)
	files := MediaFiles{proxy, ordinary}
	assert.Equal(t, files, insta360ImportOrder(RelatedFiles{Main: ordinary, Files: files}))
	assert.Equal(t, MediaFiles{proxy, right}, insta360ImportOrder(RelatedFiles{Main: right, Files: MediaFiles{proxy, right}}))
}

// TestMediaFile_RelatedFiles_Insta360Proxy verifies that LRV proxies are grouped by partner only in
// originals, while files to be imported are grouped by name as before.
func TestMediaFile_RelatedFiles_Insta360Proxy(t *testing.T) {
	const (
		left  = "VID_20240415_213145_00_035.insv"
		proxy = "LRV_20240415_213145_01_035.lrv"
	)

	cfg := newInsta360StackConfig(t, "insta360proxyrelated", false)

	names := func(related RelatedFiles) (result []string) {
		for _, f := range related.Files {
			result = append(result, f.BaseName())
		}
		return result
	}

	for _, root := range []struct {
		name       string
		dir        string
		proxyInSet bool
		goProInSet bool
	}{
		{"Originals", filepath.Join(cfg.OriginalsPath(), "insta360proxyrelated"), true, false},
		{"Import", filepath.Join(cfg.ImportPath(), "insta360proxyrelated"), false, true},
	} {
		t.Run(root.name, func(t *testing.T) {
			for _, name := range []string{left, proxy, "GOPR0124.MP4", "GOPR0124.LRV"} {
				writeInsta360StackMedia(t, cfg, root.dir, name)
			}

			main, err := NewMediaFile(filepath.Join(root.dir, left))
			require.NoError(t, err)
			related, err := main.RelatedFiles(false)
			require.NoError(t, err)
			assert.Equal(t, root.proxyInSet, slices.Contains(names(related), proxy))
			assert.Equal(t, left, related.Main.BaseName())

			goPro, err := NewMediaFile(filepath.Join(root.dir, "GOPR0124.MP4"))
			require.NoError(t, err)
			related, err = goPro.RelatedFiles(false)
			require.NoError(t, err)
			assert.Equal(t, root.goProInSet, slices.Contains(names(related), "GOPR0124.LRV"))
			assert.Equal(t, "GOPR0124.MP4", related.Main.BaseName())
		})
	}
}

// TestInsta360LensNotVideo verifies which files are reported as .insv files that are not a video.
func TestInsta360LensNotVideo(t *testing.T) {
	cnf := config.TestConfig()
	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to create synthetic capture files")
	}

	dir := t.TempDir()
	newFile := func(t *testing.T, name, content string) *MediaFile {
		t.Helper()
		if content == "mp4" {
			writeInsta360StackMedia(t, cnf, dir, name)
		} else {
			writeInsta360LensContent(t, cnf, filepath.Join(dir, name), content)
		}
		f, err := NewMediaFile(filepath.Join(dir, name))
		require.NoError(t, err)
		return f
	}

	t.Run("Mp4Lens", func(t *testing.T) {
		assert.False(t, insta360LensNotVideo(newFile(t, insta360StackLeft, "mp4")))
	})
	t.Run("QuickTimeLens", func(t *testing.T) {
		assert.False(t, insta360LensNotVideo(newFile(t, "VID_20220625_140410_10_009.insv", "mov")))
	})
	t.Run("TextLens", func(t *testing.T) {
		assert.True(t, insta360LensNotVideo(newFile(t, insta360StackRight, "text")))
		assert.True(t, insta360LensNotVideo(newFile(t, insta360StackProxy, "text")))
	})
	t.Run("MatroskaLens", func(t *testing.T) {
		assert.True(t, insta360LensNotVideo(newFile(t, "VID_20220625_140410_00_010.insv", "matroska")))
	})
	t.Run("OtherName", func(t *testing.T) {
		assert.True(t, insta360LensNotVideo(newFile(t, "clip.insv", "text")))
	})
	t.Run("LrvProxy", func(t *testing.T) {
		assert.False(t, insta360LensNotVideo(newFile(t, "LRV_20240415_213145_01_035.lrv", "text")))
	})
	t.Run("Unreadable", func(t *testing.T) {
		f := newFile(t, "VID_20220625_140410_10_011.insv", "text")
		require.NoError(t, os.Chmod(f.FileName(), 0))
		t.Cleanup(func() { _ = os.Chmod(f.FileName(), fs.ModeFile) })
		if _, err := os.ReadFile(f.FileName()); err == nil {
			t.Skip("file permissions are not enforced for this user")
		}
		assert.False(t, insta360LensNotVideo(f))
	})
	t.Run("CameraBrands", func(t *testing.T) {
		for _, brand := range []string{"isom", "avc1", "iso4", "qt  "} {
			fileName := filepath.Join(dir, "VID_20220625_140410_00_012.insv")
			data := append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p'}, brand...)
			data = append(data, 0, 0, 0, 0)
			data = append(data, brand...)
			data = append(data, "mp41"...)
			require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
			f, err := NewMediaFile(fileName)
			require.NoError(t, err)
			assert.False(t, insta360LensNotVideo(f), brand)
		}
	})
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, insta360LensNotVideo(nil))
	})
}

// TestWarnInsta360LensNotVideo verifies that only .insv files that are not a video are reported.
func TestWarnInsta360LensNotVideo(t *testing.T) {
	cnf := config.TestConfig()
	if !cnf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to create synthetic capture files")
	}

	hook := newSequenceLogHook(t)
	dir := t.TempDir()
	writeInsta360StackMedia(t, cnf, dir, insta360StackLeft)
	writeInsta360LensContent(t, cnf, filepath.Join(dir, insta360StackRight), "text")
	left, err := NewMediaFile(filepath.Join(dir, insta360StackLeft))
	require.NoError(t, err)
	right, err := NewMediaFile(filepath.Join(dir, insta360StackRight))
	require.NoError(t, err)

	t.Run("Video", func(t *testing.T) {
		hook.Reset()
		warnInsta360LensNotVideo("index", left)
		assert.Empty(t, hook.AllEntries())
	})
	t.Run("Text", func(t *testing.T) {
		hook.Reset()
		warnInsta360LensNotVideo("index", right)
		require.Len(t, hook.AllEntries(), 1)
		assert.Contains(t, hook.LastEntry().Message, "index: ")
		assert.Contains(t, hook.LastEntry().Message, insta360StackRight)
	})
}
