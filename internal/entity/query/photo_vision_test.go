package query

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestPhotoVisionState_ShouldGenerateCaption verifies the caption check matches the loaded photo.
func TestPhotoVisionState_ShouldGenerateCaption(t *testing.T) {
	t.Run("NoCaption", func(t *testing.T) {
		assert.True(t, PhotoVisionState{}.ShouldGenerateCaption(entity.SrcOllama))
	})
	t.Run("BlankCaption", func(t *testing.T) {
		assert.True(t, PhotoVisionState{PhotoCaption: "  "}.ShouldGenerateCaption(entity.SrcOllama))
	})
	t.Run("HasCaption", func(t *testing.T) {
		assert.False(t, PhotoVisionState{PhotoCaption: "A cat", CaptionSrc: entity.SrcOllama}.ShouldGenerateCaption(entity.SrcOllama))
	})
	t.Run("HigherPriorityRemoved", func(t *testing.T) {
		assert.False(t, PhotoVisionState{CaptionSrc: entity.SrcManual}.ShouldGenerateCaption(entity.SrcOllama))
	})
}

// TestGeneratedLabelSources verifies the generated sources match entity.SrcGenerated.
func TestGeneratedLabelSources(t *testing.T) {
	sources := generatedLabelSources()
	require.NotEmpty(t, sources)
	assert.IsIncreasing(t, sources)

	for _, src := range sources {
		assert.Positive(t, entity.SrcGenerated[src], src)
	}

	assert.Contains(t, sources, entity.SrcImage)
	assert.NotContains(t, sources, entity.SrcManual)
	assert.NotContains(t, sources, entity.SrcCaption)
}

// TestPhotoVisionStates verifies the states match the regeneration checks of the loaded photos.
func TestPhotoVisionStates(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		states, err := PhotoVisionStates(nil)
		require.NoError(t, err)
		assert.Empty(t, states)
	})
	t.Run("MatchesFixtures", func(t *testing.T) {
		var photos []entity.Photo
		require.NoError(t, UnscopedDb().Select("id, photo_uid").Find(&photos).Error)
		require.NotEmpty(t, photos)

		ids := make([]uint, 0, len(photos))

		for _, photo := range photos {
			ids = append(ids, photo.ID)
		}

		prev := photoVisionStatesBatch
		photoVisionStatesBatch = 7
		t.Cleanup(func() { photoVisionStatesBatch = prev })

		states, err := PhotoVisionStates(ids)
		require.NoError(t, err)
		require.Len(t, states, len(photos))

		withLabels, withoutLabels := 0, 0

		for _, photo := range photos {
			loaded, loadErr := PhotoByUID(photo.PhotoUID)
			require.NoError(t, loadErr)
			state := states[photo.ID]
			assert.Equal(t, !loaded.ShouldGenerateLabels(false), state.GeneratedLabels, photo.PhotoUID)
			assert.Equal(t, loaded.ShouldGenerateCaption(entity.SrcOllama, false), state.ShouldGenerateCaption(entity.SrcOllama), photo.PhotoUID)
			assert.Equal(t, loaded.PhotoPrivate, state.PhotoPrivate, photo.PhotoUID)

			if state.GeneratedLabels {
				withLabels++
			} else {
				withoutLabels++
			}
		}

		assert.Positive(t, withLabels)
		assert.Positive(t, withoutLabels)
	})
	t.Run("LabelSources", func(t *testing.T) {
		photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), CaptionSrc: entity.SrcOllama, PhotoCaption: "A cat on a sofa"}
		require.NoError(t, photo.Create())
		t.Cleanup(func() {
			UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.PhotoLabel{})
			UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.Details{})
			UnscopedDb().Delete(&photo)
		})
		label := entity.LabelFixtures.Get("flower")
		require.NotZero(t, label.ID)

		// check compares the state with the loaded photo and returns whether it has generated labels.
		check := func(t *testing.T) bool {
			t.Helper()
			states, err := PhotoVisionStates([]uint{photo.ID})
			require.NoError(t, err)
			loaded, err := PhotoByUID(photo.PhotoUID)
			require.NoError(t, err)
			require.Equal(t, !loaded.ShouldGenerateLabels(false), states[photo.ID].GeneratedLabels)
			return states[photo.ID].GeneratedLabels
		}

		// setLabel replaces the label of the photo.
		setLabel := func(t *testing.T, uncertainty int, src string) {
			t.Helper()
			require.NoError(t, UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.PhotoLabel{}).Error)
			require.NoError(t, entity.NewPhotoLabel(photo.ID, label.ID, uncertainty, src).Create())
		}

		assert.False(t, check(t), "no labels")
		setLabel(t, 100, entity.SrcImage)
		assert.False(t, check(t), "zero probability")
		setLabel(t, 20, entity.SrcManual)
		assert.False(t, check(t), "manual label")
		setLabel(t, 20, entity.SrcImage)
		assert.True(t, check(t), "generated label")
		setLabel(t, 20, entity.SrcCaption)
		assert.True(t, check(t), "label from a generated caption")
		require.NoError(t, UnscopedDb().Model(&photo).UpdateColumn("caption_src", entity.SrcManual).Error)
		assert.False(t, check(t), "label from a manual caption")
	})
}
