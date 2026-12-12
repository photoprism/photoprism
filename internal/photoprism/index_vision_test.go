package photoprism

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/classify"
	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestIndexCaptionSource(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping vision-dependent test in short mode")
	}

	cfg := config.TestConfig()
	require.NoError(t, cfg.InitializeTestData())

	mediaFile, err := NewMediaFile("testdata/flash.jpg")
	require.NoError(t, err)

	originalConfig := vision.Config
	t.Cleanup(func() {
		vision.Config = originalConfig
		vision.SetCaptionFunc(nil)
	})

	captionModel := &vision.Model{Type: vision.ModelTypeCaption, Engine: vision.ApiFormatOpenAI}
	captionModel.ApplyEngineDefaults()
	vision.Config = &vision.ConfigValues{Models: vision.Models{captionModel}}

	t.Run("AutoUsesModelSource", func(t *testing.T) {
		vision.SetCaptionFunc(func(files vision.Files, mediaSrc media.Src) (*vision.CaptionResult, *vision.Model, error) {
			return &vision.CaptionResult{Text: "stub", Source: captionModel.GetSource()}, captionModel, nil
		})
		t.Cleanup(func() { vision.SetCaptionFunc(nil) })

		caption, captionErr := mediaFile.GenerateCaption(entity.SrcAuto)
		require.NoError(t, captionErr)
		require.NotNil(t, caption)
		assert.Equal(t, captionModel.GetSource(), caption.Source)
	})
	t.Run("CustomSource", func(t *testing.T) {
		originalSource := captionModel.GetSource()
		vision.SetCaptionFunc(func(files vision.Files, mediaSrc media.Src) (*vision.CaptionResult, *vision.Model, error) {
			return &vision.CaptionResult{Text: "stub", Source: originalSource}, captionModel, nil
		})
		t.Cleanup(func() { vision.SetCaptionFunc(nil) })

		caption, captionErr := mediaFile.GenerateCaption(entity.SrcManual)
		require.NoError(t, captionErr)
		require.NotNil(t, caption)
		assert.Equal(t, entity.SrcManual, caption.Source)
	})
}

// TestLabelsMarkNSFW verifies label-derived NSFW flags apply only when NSFW detection is enabled.
func TestLabelsMarkNSFW(t *testing.T) {
	labels := classify.Labels{{Name: "test", NSFW: true}}
	assert.False(t, labelsMarkNSFW(labels, false))
	assert.True(t, labelsMarkNSFW(labels, true))
}

// TestLabelsNSFWThreshold verifies that labels models use the labels threshold, not the detector's.
func TestLabelsNSFWThreshold(t *testing.T) {
	previous := vision.Config
	t.Cleanup(func() { vision.Config = previous })

	t.Run("Configured", func(t *testing.T) {
		index := 90
		vision.Config = vision.NewConfig()
		vision.Config.Thresholds.NSFW = 40
		vision.Config.Thresholds.NSFWIndex = &index
		assert.Equal(t, 40, labelsNSFWThreshold())
		assert.True(t, labelsMarkNSFW(classify.Labels{{Name: "beach", NSFWConfidence: 50}}, true))
	})
	t.Run("NoConfig", func(t *testing.T) {
		vision.Config = nil
		assert.Equal(t, vision.DefaultNSFWThreshold, labelsNSFWThreshold())
	})
}

// TestIndex_UserMediaFile_LabelsNSFW verifies that NSFW flags from a labels model mark a new
// photo private only in labels mode, while automatic mode runs the dedicated detector instead.
func TestIndex_UserMediaFile_LabelsNSFW(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}
	testentity.CleanupTestRemoveNewKeywordRecords(t)
	testentity.CleanupTestRemoveNewLensRecords(t)

	cfg := config.TestConfig()
	require.NoError(t, cfg.InitializeTestData())

	previousConfig := vision.Config
	previousMode, previousDetect := cfg.Options().NsfwModel, cfg.Options().DetectNSFW
	t.Cleanup(func() {
		vision.Config = previousConfig
		vision.SetLabelsFunc(nil)
		vision.SetNSFWFunc(nil)
		cfg.Options().NsfwModel, cfg.Options().DetectNSFW = previousMode, previousDetect
	})

	labelName := "labels-nsfw-" + rnd.Base36(8)
	labelModel := &vision.Model{Type: vision.ModelTypeLabels, Engine: vision.ApiFormatOllama, Run: vision.RunOnIndex}
	labelModel.ApplyEngineDefaults()
	vision.Config = &vision.ConfigValues{Models: vision.Models{labelModel, vision.NsfwModel.Clone()}}
	vision.SetLabelsFunc(func(vision.Files, media.Src, entity.Src) (classify.Labels, error) {
		return classify.Labels{{Name: labelName, NSFW: true, NSFWConfidence: 90}}, nil
	})

	detected := 0
	vision.SetNSFWFunc(func(files vision.Files, _ media.Src) ([]nsfw.Result, error) {
		detected++
		results := make([]nsfw.Result, len(files))
		for i := range results {
			results[i] = nsfw.NewResult(0.01, nsfw.DefaultThreshold)
		}
		return results, nil
	})
	t.Cleanup(func() {
		if label, findErr := entity.FindLabel(labelName, false); findErr == nil && label != nil {
			_ = entity.UnscopedDb().Delete(label).Error
		}
	})

	data, err := os.ReadFile(filepath.Join("testdata", "flash.jpg"))
	require.NoError(t, err)

	for _, mode := range []struct {
		name     string
		labels   bool
		detector int
	}{
		{"Auto", false, 1},
		{"Labels", true, 0},
	} {
		t.Run(mode.name, func(t *testing.T) {
			setting := strings.ToLower(mode.name)
			cfg.Options().NsfwModel, cfg.Options().DetectNSFW = setting, true
			detected = 0
			opt := NewIndexOptions("/", false, false, false, false, true, cfg)
			require.True(t, opt.GenerateLabels)
			require.Equal(t, mode.labels, opt.DetectNSFWLabels)

			// A random name and trailing bytes make each file a new photo, also in repeated runs.
			relName := filepath.Join("labels-nsfw", setting+"-"+rnd.Base36(8)+".jpg")
			fileName := filepath.Join(cfg.OriginalsPath(), relName)
			require.NoError(t, os.MkdirAll(filepath.Dir(fileName), fs.ModeDir))
			require.NoError(t, os.WriteFile(fileName, append(append([]byte{}, data...), []byte(relName)...), fs.ModeFile)) //nolint:gosec // isolated test path
			t.Cleanup(func() {
				_ = os.Remove(fileName)
				_ = os.Remove(filepath.Dir(fileName))
			})

			mediaFile, err := NewMediaFile(fileName)
			require.NoError(t, err)
			ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
			result := ind.UserMediaFile(mediaFile, opt, relName, "", entity.OwnerUnknown)
			require.Equal(t, IndexAdded, result.Status, "%s", result.Err)

			photo := entity.FindPhoto(entity.Photo{PhotoUID: result.PhotoUID})
			require.NotNil(t, photo)
			t.Cleanup(func() { _, _ = photo.DeletePermanently() })
			assert.Equal(t, mode.labels, photo.PhotoPrivate)
			assert.Equal(t, mode.detector, detected)
		})
	}
}

func TestIndexLabelsSource(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping vision-dependent test in short mode")
	}

	cfg := config.TestConfig()
	require.NoError(t, cfg.InitializeTestData())

	mediaFile, err := NewMediaFile("testdata/flash.jpg")
	require.NoError(t, err)

	originalConfig := vision.Config
	t.Cleanup(func() {
		vision.Config = originalConfig
		vision.SetLabelsFunc(nil)
	})

	labelModel := &vision.Model{Type: vision.ModelTypeLabels, Engine: vision.ApiFormatOllama}
	labelModel.ApplyEngineDefaults()
	vision.Config = &vision.ConfigValues{Models: vision.Models{labelModel}}

	t.Run("AutoUsesModelSource", func(t *testing.T) {
		var captured string
		vision.SetLabelsFunc(func(files vision.Files, mediaSrc media.Src, src entity.Src) (classify.Labels, error) {
			captured = src
			return classify.Labels{{Name: "stub", Source: src, Uncertainty: 0}}, nil
		})
		t.Cleanup(func() { vision.SetLabelsFunc(nil) })

		labels := mediaFile.GenerateLabels(entity.SrcAuto)
		assert.NotEmpty(t, labels)
		assert.Equal(t, labelModel.GetSource(), captured)
	})
	t.Run("CustomSource", func(t *testing.T) {
		var captured string
		vision.SetLabelsFunc(func(files vision.Files, mediaSrc media.Src, src entity.Src) (classify.Labels, error) {
			captured = src
			return classify.Labels{{Name: "stub", Source: src, Uncertainty: 0}}, nil
		})
		t.Cleanup(func() { vision.SetLabelsFunc(nil) })

		labels := mediaFile.GenerateLabels(entity.SrcManual)
		assert.NotEmpty(t, labels)
		assert.Equal(t, entity.SrcManual, captured)
	})
}

// TestDetectNsfwOnIndex verifies the indexing check reports unsafe content and warns when it cannot decide.
func TestDetectNsfwOnIndex(t *testing.T) {
	mediaFile := setupVisionMediaFile(t)
	t.Cleanup(func() { vision.SetNSFWFunc(nil) })

	// detect sets the result of the stubbed detector.
	detect := func(result nsfw.Result) {
		vision.SetNSFWFunc(func(files vision.Files, _ media.Src) ([]nsfw.Result, error) {
			return []nsfw.Result{result}, nil
		})
	}

	t.Run("Unsafe", func(t *testing.T) {
		_, systemHook := captureGeneralAndSystemLog(t)
		detect(nsfw.NewResult(0.99, nsfw.DefaultThreshold))
		assert.True(t, detectNsfwOnIndex(mediaFile))
		assert.Empty(t, systemHook.AllEntries())
	})
	t.Run("Safe", func(t *testing.T) {
		_, systemHook := captureGeneralAndSystemLog(t)
		detect(nsfw.NewResult(0.01, nsfw.DefaultThreshold))
		assert.False(t, detectNsfwOnIndex(mediaFile))
		assert.Empty(t, systemHook.AllEntries())
	})
	t.Run("Unavailable", func(t *testing.T) {
		_, systemHook := captureGeneralAndSystemLog(t)
		detect(nsfw.Unavailable("thumbnail is missing"))
		assert.False(t, detectNsfwOnIndex(mediaFile))
		require.Len(t, systemHook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, systemHook.AllEntries()[0].Level)
		assert.Contains(t, systemHook.AllEntries()[0].Message, "nsfw detection unavailable for")
	})
}

// TestIndexRelated_DetectNsfw verifies new photos are checked once, also if their main file is not a preview image.
func TestIndexRelated_DetectNsfw(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}
	testentity.CleanupTestRemoveNewKeywordRecords(t)
	testentity.CleanupTestRemoveNewLensRecords(t)

	cfg := config.TestConfig()

	previousConfig := vision.Config
	previousMode, previousDetect := cfg.Options().NsfwModel, cfg.Options().DetectNSFW
	t.Cleanup(func() {
		vision.Config = previousConfig
		vision.SetNSFWFunc(nil)
		cfg.Options().NsfwModel, cfg.Options().DetectNSFW = previousMode, previousDetect
	})

	vision.Config = &vision.ConfigValues{Models: vision.Models{vision.NsfwModel.Clone()}}
	cfg.Options().NsfwModel, cfg.Options().DetectNSFW = "auto", true

	var checked []string
	vision.SetNSFWFunc(func(files vision.Files, _ media.Src) ([]nsfw.Result, error) {
		checked = append(checked, files...)
		results := make([]nsfw.Result, len(files))
		for i := range results {
			results[i] = nsfw.NewResult(0.99, nsfw.DefaultThreshold)
		}
		return results, nil
	})

	// newOriginal writes a copy of the sample to a new folder, so that it becomes a new photo, also in repeated runs.
	newOriginal := func(t *testing.T, src string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", src))
		require.NoError(t, err)
		dir := "index-nsfw-" + rnd.Base36(8)
		fileName := filepath.Join(cfg.OriginalsPath(), dir, "photo"+filepath.Ext(src))
		require.NoError(t, os.MkdirAll(filepath.Dir(fileName), fs.ModeDir))
		require.NoError(t, os.WriteFile(fileName, append(append([]byte{}, data...), []byte(dir)...), fs.ModeFile)) //nolint:gosec // isolated test path
		t.Cleanup(func() {
			_ = os.RemoveAll(filepath.Join(cfg.OriginalsPath(), dir))
			_ = os.RemoveAll(filepath.Join(cfg.SidecarPath(), dir))
		})
		return fileName
	}

	// index indexes the file and its related files.
	index := func(t *testing.T, fileName string) IndexResult {
		t.Helper()
		mediaFile, mediaErr := NewMediaFile(fileName)
		require.NoError(t, mediaErr)
		related, relatedErr := mediaFile.RelatedFiles(true)
		require.NoError(t, relatedErr)
		ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
		opt := NewIndexOptions("/", true, true, true, false, true, cfg)
		require.True(t, opt.DetectNsfw)
		return IndexRelated(related, ind, opt)
	}

	// previewHash returns the hash of the image the file is shown with.
	previewHash := func(t *testing.T, fileName string) string {
		t.Helper()
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		preview, err := mediaFile.PreviewImage()
		require.NoError(t, err)
		return preview.Hash()
	}

	for _, tc := range []struct {
		name, src string
	}{
		{"Jpeg", "flash.jpg"},
		{"WebP", "norway-kjetil-moe.webp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checked = nil
			fileName := newOriginal(t, tc.src)

			result := index(t, fileName)
			require.Equal(t, IndexAdded, result.Status, "%s", result.Err)
			photo := entity.FindPhoto(entity.Photo{PhotoUID: result.PhotoUID})
			require.NotNil(t, photo)
			t.Cleanup(func() { _, _ = photo.DeletePermanently() })
			assert.True(t, photo.PhotoPrivate)
			require.Len(t, checked, 1)
			assert.Contains(t, filepath.Base(checked[0]), previewHash(t, fileName), "the preview image is checked")

			// Indexing the files of the photo again does not repeat the check.
			result = index(t, fileName)
			require.NotEqual(t, IndexFailed, result.Status, "%s", result.Err)
			assert.Len(t, checked, 1)
		})
	}
	t.Run("NoPreview", func(t *testing.T) {
		checked = nil
		fileName := newOriginal(t, "norway-kjetil-moe.webp")
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		related, err := mediaFile.RelatedFiles(true)
		require.NoError(t, err)
		opt := NewIndexOptions("/", true, false, true, false, true, cfg)
		result := IndexRelated(related, NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos()), opt)
		require.Equal(t, IndexAdded, result.Status, "%s", result.Err)
		photo := entity.FindPhoto(entity.Photo{PhotoUID: result.PhotoUID})
		require.NotNil(t, photo)
		t.Cleanup(func() { _, _ = photo.DeletePermanently() })
		assert.False(t, photo.PhotoPrivate)
		assert.Empty(t, checked)
	})
	t.Run("YamlRestore", func(t *testing.T) {
		checked = nil
		fileName := newOriginal(t, "norway-kjetil-moe.webp")

		result := index(t, fileName)
		require.Equal(t, IndexAdded, result.Status, "%s", result.Err)
		photo := entity.FindPhoto(entity.Photo{PhotoUID: result.PhotoUID})
		require.NotNil(t, photo)
		require.Len(t, checked, 1)

		// A backup of a public photo restores its flag after the photo was removed from the index.
		photo.PhotoPrivate = false
		require.NoError(t, photo.SaveSidecarYaml(cfg.OriginalsPath(), cfg.SidecarPath()))
		_, err := photo.DeletePermanently()
		require.NoError(t, err)
		yamlName, _, err := photo.YamlFileName(cfg.OriginalsPath(), cfg.SidecarPath())
		require.NoError(t, err)
		require.FileExists(t, yamlName)

		result = index(t, fileName)
		require.NotEqual(t, IndexFailed, result.Status, "%s", result.Err)
		require.Equal(t, photo.PhotoUID, result.PhotoUID)
		restored := entity.FindPhoto(entity.Photo{PhotoUID: result.PhotoUID})
		require.NotNil(t, restored)
		t.Cleanup(func() { _, _ = restored.DeletePermanently() })
		assert.False(t, restored.PhotoPrivate)
		assert.Len(t, checked, 1)
	})
}
