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

func TestPhotos_Archived(t *testing.T) {
	deletedAt := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	archived := &Photo{PhotoUID: "ps6sg6be2lvl0y01", DeletedAt: DeletedAtTime(deletedAt), PhotoQuality: 3}
	visible := &Photo{PhotoUID: "ps6sg6be2lvl0y02", PhotoQuality: 3}
	removed := &Photo{PhotoUID: "ps6sg6be2lvl0y03", DeletedAt: DeletedAtTime(deletedAt), PhotoQuality: -1}
	hidden := &Photo{PhotoUID: "ps6sg6be2lvl0y04", PhotoQuality: -1}

	t.Run("Mixed", func(t *testing.T) {
		photos := Photos{visible, archived, nil, removed, hidden}
		assert.Equal(t, Photos{archived}, photos.Archived())
		assert.Len(t, photos, 5)
	})
	t.Run("None", func(t *testing.T) {
		result := Photos{visible, removed, hidden}.Archived()
		assert.NotNil(t, result)
		assert.Empty(t, result)
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, Photos{}.Archived())
		assert.Empty(t, Photos(nil).Archived())
	})
}

func TestPhotos_Hidden(t *testing.T) {
	deletedAt := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	archived := &Photo{PhotoUID: "ps6sg6be2lvl0y01", DeletedAt: DeletedAtTime(deletedAt), PhotoQuality: 3}
	visible := &Photo{PhotoUID: "ps6sg6be2lvl0y02", PhotoQuality: 3}
	removed := &Photo{PhotoUID: "ps6sg6be2lvl0y03", DeletedAt: DeletedAtTime(deletedAt), PhotoQuality: -1}
	hidden := &Photo{PhotoUID: "ps6sg6be2lvl0y04", PhotoQuality: -1}

	t.Run("Mixed", func(t *testing.T) {
		assert.Equal(t, Photos{hidden}, Photos{visible, archived, nil, removed, hidden}.Hidden())
	})
	t.Run("None", func(t *testing.T) {
		result := Photos{visible, removed, archived}.Hidden()
		assert.NotNil(t, result)
		assert.Empty(t, result)
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, Photos{}.Hidden())
		assert.Empty(t, Photos(nil).Hidden())
	})
}

func TestPhotos_filter(t *testing.T) {
	first := &Photo{PhotoUID: "ps6sg6be2lvl0y01", PhotoQuality: 3}
	second := &Photo{PhotoUID: "ps6sg6be2lvl0y02", PhotoQuality: 1}

	t.Run("Keep", func(t *testing.T) {
		result := Photos{first, second}.filter(func(m *Photo) bool { return m.PhotoQuality > 2 })
		assert.Equal(t, Photos{first}, result)
	})
	t.Run("None", func(t *testing.T) {
		result := Photos{first, second}.filter(func(m *Photo) bool { return false })
		assert.NotNil(t, result)
		assert.Empty(t, result)
	})
}
