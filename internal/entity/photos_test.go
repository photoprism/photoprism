package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPhotos_Photos(t *testing.T) {
	t.Run("Ok", func(t *testing.T) {

		photo1 := PhotoFixtures.Get("Photo08")
		photo2 := PhotoFixtures.Get("Photo07")

		photos := Photos{&photo1, &photo2}

		r := photos.Photos()

		assert.Equal(t, 2, len(r))
	})
}

func TestPhotos_Filter(t *testing.T) {
	deletedAt := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	archived := &Photo{PhotoUID: "ps6sg6be2lvl0y01", DeletedAt: DeletedAtTime(deletedAt), PhotoQuality: 3}
	visible := &Photo{PhotoUID: "ps6sg6be2lvl0y02", PhotoQuality: 3}
	removed := &Photo{PhotoUID: "ps6sg6be2lvl0y03", DeletedAt: DeletedAtTime(deletedAt), PhotoQuality: -1}
	hidden := &Photo{PhotoUID: "ps6sg6be2lvl0y04", PhotoQuality: -1}

	t.Run("Archived", func(t *testing.T) {
		photos := Photos{visible, archived, nil, removed, hidden}
		assert.Equal(t, Photos{archived}, photos.Filter((*Photo).IsArchived))
		assert.Len(t, photos, 5)
		assert.Equal(t, Photos{visible, archived, nil, removed, hidden}, photos)
	})
	t.Run("Hidden", func(t *testing.T) {
		assert.Equal(t, Photos{hidden}, Photos{visible, archived, nil, removed, hidden}.Filter((*Photo).IsHidden))
	})
	t.Run("Keep", func(t *testing.T) {
		result := Photos{visible, archived}.Filter(func(m *Photo) bool { return !m.DeletedAt.Valid })
		assert.Equal(t, Photos{visible}, result)
	})
	t.Run("None", func(t *testing.T) {
		result := Photos{visible, removed, hidden}.Filter((*Photo).IsArchived)
		assert.NotNil(t, result)
		assert.Empty(t, result)
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, Photos{}.Filter((*Photo).IsArchived))
		assert.Empty(t, Photos(nil).Filter((*Photo).IsHidden))
	})
}
