package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindLabel(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		label := &Label{LabelSlug: "find-me-label", LabelName: "Find Me"}

		if err := label.Save(); err != nil {
			t.Fatal(err)
		}

		uncached, findErr := FindLabel("find-me-label", false)

		assert.NoError(t, findErr)
		assert.Equal(t, "Find Me", uncached.LabelName)

		cached, cacheErr := FindLabel("find-me-label", true)

		assert.NoError(t, cacheErr)
		assert.Equal(t, "Find Me", cached.LabelName)
		assert.Equal(t, uncached.LabelSlug, cached.LabelSlug)
		assert.Equal(t, uncached.ID, cached.ID)
		assert.Equal(t, uncached.LabelUID, cached.LabelUID)
	})
	t.Run("NotFound", func(t *testing.T) {
		result, err := FindLabel("XXX", true)
		assert.Error(t, err)
		assert.NotNil(t, result)
	})
	t.Run("EmptyName", func(t *testing.T) {
		result, err := FindLabel("", true)
		assert.Error(t, err)
		assert.NotNil(t, result)
	})
	t.Run("FindsExactNameBeforeHomophoneSlug", func(t *testing.T) {
		first := FirstOrCreateLabel(NewLabel("问", 0))
		second := FirstOrCreateLabel(NewLabel("吻", 0))

		if first == nil || second == nil {
			t.Fatal("expected labels")
		}

		t.Cleanup(func() {
			_ = Db().Unscoped().Delete(second).Error
			_ = Db().Unscoped().Delete(first).Error
			FlushLabelCache()
		})

		result, err := FindLabel("吻", true)
		assert.NoError(t, err)
		assert.Equal(t, second.ID, result.ID)
		assert.Equal(t, "吻", result.LabelName)
	})
}

func TestFindPhotoLabel(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		if err := CachePhotoLabels(); err != nil {
			t.Fatal(err)
		}

		// See PhotoFixtures and LabelFixtures for test data.
		m := &PhotoLabel{PhotoID: 1000000, LabelID: 1000001}

		cached, err := FindPhotoLabel(m.PhotoID, m.LabelID, true)

		assert.NoError(t, err)
		assert.Equal(t, m.LabelID, cached.LabelID)
		assert.Equal(t, m.PhotoID, cached.PhotoID)
		assert.Equal(t, SrcImage, cached.LabelSrc)
		assert.Equal(t, 38, cached.Uncertainty)

		FlushPhotoLabelCache()

		cached, err = FindPhotoLabel(m.PhotoID, m.LabelID, true)

		assert.NoError(t, err)
		assert.Equal(t, m.LabelID, cached.LabelID)
		assert.Equal(t, m.PhotoID, cached.PhotoID)
		assert.Equal(t, SrcImage, cached.LabelSrc)
		assert.Equal(t, 38, cached.Uncertainty)
	})
	t.Run("NotFound", func(t *testing.T) {
		result, err := FindPhotoLabel(1, 99999999, true)
		assert.Error(t, err)
		assert.NotNil(t, result)
		result, err = FindPhotoLabel(1, 99999999, false)
		assert.Error(t, err)
		assert.NotNil(t, result)
		result, err = FindPhotoLabel(1, 99999999, true)
		assert.Error(t, err)
		assert.NotNil(t, result)
	})
	t.Run("InvalidID", func(t *testing.T) {
		result, err := FindPhotoLabel(0, 0, true)
		assert.Error(t, err)
		assert.NotNil(t, result)
		result, err = FindPhotoLabel(0, 0, false)
		assert.Error(t, err)
		assert.NotNil(t, result)
		result, err = FindPhotoLabel(0, 0, true)
		assert.Error(t, err)
		assert.NotNil(t, result)
	})
}

func TestCachePhotoLabels(t *testing.T) {
	t.Cleanup(FlushPhotoLabelCache)

	relation := createTestPhotoLabel(t)
	removed := createTestPhotoLabel(t)
	cachePhotoLabel(t, removed.PhotoID, removed.LabelID)

	// The row is removed without updating the cache, as another process does.
	require.NoError(t, UnscopedDb().Exec("DELETE FROM photos_labels WHERE label_id = ?", removed.LabelID).Error)
	require.NoError(t, CachePhotoLabels())

	assert.True(t, photoLabelCached(relation.PhotoID, relation.LabelID))
	assert.False(t, photoLabelCached(removed.PhotoID, removed.LabelID))
}

func TestFlushCachedPhotoLabels(t *testing.T) {
	const photoId, otherId, labelId = 900000101, 900000102, 900000103

	cached := func(photo, label uint) bool {
		_, found := photoLabelCache.Get(photoLabelCacheKey(photo, label))
		return found
	}

	reset := func() {
		for _, id := range []uint{photoId, otherId} {
			photoLabelCache.SetDefault(photoLabelCacheKey(id, labelId), PhotoLabel{PhotoID: id, LabelID: labelId})
		}
	}

	t.Cleanup(FlushPhotoLabelCache)

	t.Run("Success", func(t *testing.T) {
		reset()
		FlushCachedPhotoLabels(PhotoLabels{{PhotoID: photoId, LabelID: labelId}})
		assert.False(t, cached(photoId, labelId))
		assert.True(t, cached(otherId, labelId))
	})
	t.Run("OtherPhoto", func(t *testing.T) {
		reset()
		FlushCachedPhotoLabels(PhotoLabels{{PhotoID: photoId, LabelID: labelId}}, otherId)
		assert.False(t, cached(photoId, labelId))
		assert.False(t, cached(otherId, labelId))
	})
	t.Run("WaitsForPreload", func(t *testing.T) {
		reset()
		photoLabelCacheMutex.Lock()
		done := make(chan struct{})

		go func() {
			FlushCachedPhotoLabels(PhotoLabels{{PhotoID: photoId, LabelID: labelId}})
			close(done)
		}()

		select {
		case <-done:
			t.Error("must wait until the cache has been preloaded")
		case <-time.After(20 * time.Millisecond):
		}

		photoLabelCacheMutex.Unlock()
		<-done
		assert.False(t, cached(photoId, labelId))
	})
	t.Run("Empty", func(t *testing.T) {
		reset()
		FlushCachedPhotoLabels(nil, photoId)
		assert.True(t, cached(photoId, labelId))
	})
}
