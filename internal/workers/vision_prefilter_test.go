package workers

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/classify"
	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/pkg/media"
)

func TestVisionWork_Needed(t *testing.T) {
	labeled := query.PhotoVisionState{GeneratedLabels: true, PhotoCaption: "A cat", CaptionSrc: entity.SrcOllama, PhotoPrivate: true}
	t.Run("Unknown", func(t *testing.T) {
		assert.True(t, visionWork{labels: true}.needed(labeled, false))
	})
	t.Run("NothingToDo", func(t *testing.T) {
		assert.False(t, visionWork{labels: true, captions: true, nsfw: true, captionSrc: entity.SrcOllama}.needed(labeled, true))
	})
	t.Run("NoModels", func(t *testing.T) {
		assert.False(t, visionWork{}.needed(query.PhotoVisionState{}, true))
	})
	t.Run("Labels", func(t *testing.T) {
		assert.True(t, visionWork{labels: true}.needed(query.PhotoVisionState{}, true))
		assert.False(t, visionWork{captions: true, captionSrc: entity.SrcOllama}.needed(query.PhotoVisionState{GeneratedLabels: false, PhotoCaption: "A cat"}, true))
	})
	t.Run("Captions", func(t *testing.T) {
		assert.True(t, visionWork{captions: true, captionSrc: entity.SrcOllama}.needed(query.PhotoVisionState{GeneratedLabels: true}, true))
		assert.False(t, visionWork{captions: true, captionSrc: entity.SrcOllama}.needed(query.PhotoVisionState{CaptionSrc: entity.SrcManual}, true))
	})
	t.Run("Nsfw", func(t *testing.T) {
		assert.True(t, visionWork{nsfw: true}.needed(query.PhotoVisionState{GeneratedLabels: true}, true))
		assert.False(t, visionWork{nsfw: true}.needed(query.PhotoVisionState{PhotoPrivate: true}, true))
	})
}

func TestVisionPictureStates(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, visionPictureStates(nil))
	})
	t.Run("Fixture", func(t *testing.T) {
		photo := entity.FindPhoto(entity.PhotoFixtures.Get("Photo02"))
		require.NotNil(t, photo)
		states := visionPictureStates([]visionPicture{{ID: photo.ID, UID: photo.PhotoUID}})
		require.Contains(t, states, photo.ID)
		assert.Equal(t, photo.ID, states[photo.ID].ID)
		assert.Equal(t, photo.PhotoCaption, states[photo.ID].PhotoCaption)
		assert.Equal(t, photo.CaptionSrc, states[photo.ID].CaptionSrc)
		assert.Equal(t, photo.PhotoPrivate, states[photo.ID].PhotoPrivate)
	})
	t.Run("Error", func(t *testing.T) {
		prev := findVisionStates
		findVisionStates = func([]uint) (map[uint]query.PhotoVisionState, error) { return nil, errors.New("database is locked") }
		t.Cleanup(func() { findVisionStates = prev })
		hook := captureVisionLog(t)
		assert.Nil(t, visionPictureStates([]visionPicture{{ID: 1, UID: "ps6sg6be2lvl0y12"}}))
		assert.Equal(t, []string{"vision: database is locked (find pictures with nothing to do)"}, visionLogMessages(hook))
	})
}

// countVisionLoads records the UIDs of the pictures the vision worker loads.
func countVisionLoads(t *testing.T) func() []string {
	t.Helper()

	var mu sync.Mutex
	var loaded []string

	prev := loadVisionPhoto
	loadVisionPhoto = func(uid string) (entity.Photo, error) {
		mu.Lock()
		loaded = append(loaded, uid)
		mu.Unlock()
		return prev(uid)
	}
	t.Cleanup(func() { loadVisionPhoto = prev })

	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(loaded)
	}
}

// stubVisionLabels configures a labels model whose results are stubbed.
func stubVisionLabels(t *testing.T, name string) {
	t.Helper()

	previous := vision.Config
	t.Cleanup(func() {
		vision.Config = previous
		vision.SetLabelsFunc(nil)
	})

	labelModel := &vision.Model{Type: vision.ModelTypeLabels, Engine: vision.ApiFormatOllama}
	labelModel.ApplyEngineDefaults()
	vision.Config = &vision.ConfigValues{Models: vision.Models{labelModel}}
	vision.SetLabelsFunc(func(vision.Files, media.Src, entity.Src) (classify.Labels, error) {
		return classify.Labels{{Name: name, Source: entity.SrcOllama, Uncertainty: 10, Priority: 1}}, nil
	})
}

func TestVision_Start_SkipsBeforeLoad(t *testing.T) {
	conf := newVisionTestConfig(t, "workers-vision-prefilter")
	uids := prepareVisionPhotos(t, conf)
	labelName := "vision-prefilter"
	stubVisionLabels(t, labelName)

	labeled := entity.FindPhoto(entity.Photo{PhotoUID: uids[0]})
	unlabeled := entity.FindPhoto(entity.Photo{PhotoUID: uids[1]})
	require.NotNil(t, labeled)
	require.NotNil(t, unlabeled)
	label := entity.FirstOrCreateLabel(entity.NewLabel("Vision Prefilter Existing", 0))
	require.NotNil(t, label)
	require.NoError(t, entity.UnscopedDb().Where("photo_id IN (?)", []uint{labeled.ID, unlabeled.ID}).Delete(&entity.PhotoLabel{}).Error)
	require.NoError(t, entity.NewPhotoLabel(labeled.ID, label.ID, 20, entity.SrcImage).Create())

	filter := "uid:" + strings.Join(uids, "|")

	t.Run("Scheduled", func(t *testing.T) {
		loads := countVisionLoads(t)
		require.NoError(t, NewVision(conf).Start(filter, 0, []string{vision.ModelTypeLabels}, entity.SrcAuto, false, vision.RunOnSchedule))
		assert.Equal(t, []string{unlabeled.PhotoUID}, loads())

		processed, err := query.PhotoByUID(unlabeled.PhotoUID)
		require.NoError(t, err)
		assert.False(t, processed.ShouldGenerateLabels(false), "the picture without labels was processed")
	})
	t.Run("NothingToDo", func(t *testing.T) {
		loads := countVisionLoads(t)
		require.NoError(t, NewVision(conf).Start(filter, 0, []string{vision.ModelTypeLabels}, entity.SrcAuto, false, vision.RunOnSchedule))
		assert.Empty(t, loads())
	})
	t.Run("Force", func(t *testing.T) {
		loads := countVisionLoads(t)
		require.NoError(t, NewVision(conf).Start(filter, 0, []string{vision.ModelTypeLabels}, entity.SrcAuto, true, vision.RunManual))
		assert.ElementsMatch(t, uids, loads())
	})
	t.Run("SmallPages", func(t *testing.T) {
		prev := visionStatesPageSize
		visionStatesPageSize = 1
		t.Cleanup(func() { visionStatesPageSize = prev })

		// Each picture is the one without labels once, so that one of them is on a later page.
		for _, pair := range [][2]*entity.Photo{{unlabeled, labeled}, {labeled, unlabeled}} {
			photo, other := pair[0], pair[1]
			require.NoError(t, entity.UnscopedDb().Where("photo_id IN (?)", []uint{photo.ID, other.ID}).Delete(&entity.PhotoLabel{}).Error)
			require.NoError(t, entity.NewPhotoLabel(other.ID, label.ID, 20, entity.SrcImage).Create())
			loads := countVisionLoads(t)
			require.NoError(t, NewVision(conf).Start(filter, 0, []string{vision.ModelTypeLabels}, entity.SrcAuto, false, vision.RunManual))
			assert.Equal(t, []string{photo.PhotoUID}, loads())
		}
	})
	t.Run("Faces", func(t *testing.T) {
		loads := countVisionLoads(t)
		require.NoError(t, NewVision(conf).Start(filter, 0, []string{vision.ModelTypeFace}, entity.SrcAuto, false, vision.RunManual))
		assert.ElementsMatch(t, uids, loads(), "face detection applies to every picture")
	})
}

func TestVision_Start_PrefilterCaptions(t *testing.T) {
	conf := newVisionTestConfig(t, "workers-vision-prefilter-captions")
	uids := prepareVisionPhotos(t, conf)
	stubVisionCaption(t, nil)

	// A caption source of equal priority allows a new caption once the previous one was removed.
	removed := entity.FindPhoto(entity.Photo{PhotoUID: uids[1]})
	require.NotNil(t, removed)
	require.NoError(t, entity.UnscopedDb().Model(removed).UpdateColumns(entity.Values{"photo_caption": "", "caption_src": entity.SrcOllama}).Error)

	loads := countVisionLoads(t)
	require.NoError(t, NewVision(conf).Start("uid:"+strings.Join(uids, "|"), 0, []string{vision.ModelTypeCaption}, entity.SrcOllama, false, vision.RunManual))
	assert.Contains(t, loads(), removed.PhotoUID)

	processed := entity.FindPhoto(entity.Photo{PhotoUID: removed.PhotoUID})
	require.NotNil(t, processed)
	assert.Equal(t, "A generated caption", processed.PhotoCaption)
}

func TestVision_Start_PrefilterNsfw(t *testing.T) {
	conf := newVisionTestConfig(t, "workers-vision-prefilter-nsfw")
	uids := prepareVisionPhotos(t, conf)
	conf.Options().DetectNSFW = true
	conf.Options().NsfwModel = "auto"

	previous := vision.Config
	vision.Config = &vision.ConfigValues{Models: vision.Models{vision.NsfwModel.Clone()}}
	vision.SetNSFWFunc(func(files vision.Files, _ media.Src) ([]nsfw.Result, error) {
		return []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil
	})
	t.Cleanup(func() {
		vision.Config = previous
		vision.SetNSFWFunc(nil)
	})

	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uids[0]).UpdateColumn("photo_private", true).Error)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uids[1]).UpdateColumn("photo_private", false).Error)

	loads := countVisionLoads(t)
	require.NoError(t, NewVision(conf).Start("uid:"+strings.Join(uids, "|"), 0, []string{vision.ModelTypeNsfw}, entity.SrcAuto, false, vision.RunManual))
	assert.Equal(t, []string{uids[1]}, loads(), "only the public picture is checked")
}
