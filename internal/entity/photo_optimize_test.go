package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhoto_Optimize(t *testing.T) {
	cleanupTestKeywordFixtures(t)
	t.Run("Update", func(t *testing.T) {
		photo := PhotoFixtures.Get("Photo19")
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Details{PhotoID: photo.ID}).Error)
			require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{PhotoID: photo.ID, KeywordID: 1000000}).Error)
			p := PhotoFixtures.Get("Photo19")
			require.NoError(t, UnscopedDb().Model(&Photo{}).Where("id = ?", photo.ID).UpdateColumns(Values{"photo_title": p.PhotoTitle, "photo_quality": p.PhotoQuality, "checked_at": p.CheckedAt, "indexed_at": p.IndexedAt, "estimated_at": p.EstimatedAt}).Error)
		})

		if updated, merged, err := photo.Optimize(false, false, true, false); err != nil {
			t.Fatal(err)
		} else if !updated {
			t.Error("photo should be updated")
		} else if len(merged) > 0 {
			t.Error("no photos should be merged")
		}

		if updated, merged, err := photo.Optimize(false, false, true, false); err != nil {
			t.Fatal(err)
		} else if updated {
			t.Errorf("photo should NOT be updated, merged: %+v", merged)
		} else if len(merged) > 0 {
			t.Errorf("no photos should be merged")
		}
	})
	t.Run("PhotoWithoutId", func(t *testing.T) {
		photo := Photo{}
		result, merged, err := photo.Optimize(false, false, true, false)
		assert.Error(t, err)
		assert.False(t, result)

		if len(merged) > 0 {
			t.Error("no photos should be merged")
		}
	})
}
