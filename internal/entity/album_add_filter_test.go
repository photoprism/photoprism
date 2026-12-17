package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/rnd"
)

// newAddTestAlbum creates an album with the given filter and removes it and its entries when the test ends.
func newAddTestAlbum(t *testing.T, albumType, filter string) *Album {
	t.Helper()
	album := NewAlbum("Add Test "+rnd.Base36(8), albumType)
	album.AlbumFilter = filter
	require.NoError(t, album.Create())
	t.Cleanup(func() {
		assert.NoError(t, UnscopedDb().Where("album_uid = ?", album.AlbumUID).Delete(&PhotoAlbum{}).Error)
		assert.NoError(t, UnscopedDb().Delete(album).Error)
		FlushAlbumCache()
	})
	return album
}

// albumEntries returns the entries of the album for the photo.
func albumEntries(t *testing.T, albumUid, photoUid string) (entries PhotoAlbums) {
	t.Helper()
	require.NoError(t, UnscopedDb().Where("album_uid = ? AND photo_uid = ?", albumUid, photoUid).Find(&entries).Error)
	return entries
}

// TestAlbum_addPhoto covers each outcome of Album.addPhoto; a failing delete or save is not injected,
// since the database cannot be made to fail for one statement here.
func TestAlbum_addPhoto(t *testing.T) {
	photoUid := PhotoFixtures.Get("Photo01").PhotoUID
	t.Run("RegularAlbum", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumManual, "")
		entry, changed, err := album.addPhoto(photoUid)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.False(t, entry.Hidden)
		if entries := albumEntries(t, album.AlbumUID, photoUid); assert.Len(t, entries, 1) {
			assert.False(t, entries[0].Hidden)
		}
	})
	t.Run("FilterAlbumRemovesHiddenEntry", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumMoment, "public:true label:add-test")
		require.NoError(t, (&PhotoAlbum{AlbumUID: album.AlbumUID, PhotoUID: photoUid, Hidden: true}).Create())
		_, changed, err := album.addPhoto(photoUid)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Empty(t, albumEntries(t, album.AlbumUID, photoUid))
	})
	t.Run("FilterAlbumStoresNoEntry", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumFolder, "path:\"add/test\" public:true")
		_, changed, err := album.addPhoto(photoUid)
		require.NoError(t, err)
		assert.False(t, changed)
		assert.Empty(t, albumEntries(t, album.AlbumUID, photoUid))
	})
	t.Run("FilterAlbumKeepsVisibleEntry", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumState, "public:true country:zz")
		require.NoError(t, (&PhotoAlbum{AlbumUID: album.AlbumUID, PhotoUID: photoUid, Hidden: false}).Create())
		_, changed, err := album.addPhoto(photoUid)
		require.NoError(t, err)
		assert.False(t, changed)
		if entries := albumEntries(t, album.AlbumUID, photoUid); assert.Len(t, entries, 1) {
			assert.False(t, entries[0].Hidden)
		}
	})
}

func TestAlbum_AddPhotosFilter(t *testing.T) {
	hiddenUid := PhotoFixtures.Get("Photo01").PhotoUID
	otherUid := PhotoFixtures.Get("Photo02").PhotoUID
	t.Run("FilterAlbum", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumMonth, "public:true year:1999 month:1")
		require.NoError(t, (&PhotoAlbum{AlbumUID: album.AlbumUID, PhotoUID: hiddenUid, Hidden: true}).Create())
		added := album.AddPhotos(Photos{PhotoFixtures.Pointer("Photo01"), PhotoFixtures.Pointer("Photo02")})
		if assert.Len(t, added, 1) {
			assert.Equal(t, hiddenUid, added[0].PhotoUID)
		}
		assert.Empty(t, albumEntries(t, album.AlbumUID, hiddenUid))
		assert.Empty(t, albumEntries(t, album.AlbumUID, otherUid))
	})
	t.Run("RegularAlbum", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumManual, "")
		require.NoError(t, (&PhotoAlbum{AlbumUID: album.AlbumUID, PhotoUID: hiddenUid, Hidden: true}).Create())
		added := album.AddPhotos(Photos{PhotoFixtures.Pointer("Photo01"), PhotoFixtures.Pointer("Photo02")})
		assert.Len(t, added, 2)
		for _, uid := range []string{hiddenUid, otherUid} {
			if entries := albumEntries(t, album.AlbumUID, uid); assert.Len(t, entries, 1) {
				assert.False(t, entries[0].Hidden)
			}
		}
	})
}

func TestAddPhotoToAlbums_Filter(t *testing.T) {
	hiddenUid := PhotoFixtures.Get("Photo01").PhotoUID
	otherUid := PhotoFixtures.Get("Photo02").PhotoUID
	t.Run("FilterAlbumByUID", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumMoment, "public:true label:add-test-uid")
		require.NoError(t, (&PhotoAlbum{AlbumUID: album.AlbumUID, PhotoUID: hiddenUid, Hidden: true}).Create())
		require.NoError(t, AddPhotoToAlbums(hiddenUid, []string{album.AlbumUID}))
		require.NoError(t, AddPhotoToAlbums(otherUid, []string{album.AlbumUID}))
		assert.Empty(t, albumEntries(t, album.AlbumUID, hiddenUid))
		assert.Empty(t, albumEntries(t, album.AlbumUID, otherUid))
	})
	t.Run("RegularAlbumByUID", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumManual, "")
		require.NoError(t, AddPhotoToAlbums(otherUid, []string{album.AlbumUID}))
		if entries := albumEntries(t, album.AlbumUID, otherUid); assert.Len(t, entries, 1) {
			assert.False(t, entries[0].Hidden)
		}
	})
	t.Run("DeletedFilterAlbumByUID", func(t *testing.T) {
		album := newAddTestAlbum(t, AlbumMoment, "public:true label:add-test-deleted")
		require.NoError(t, album.Delete())
		require.NoError(t, AddPhotoToAlbums(otherUid, []string{album.AlbumUID}))
		assert.Empty(t, albumEntries(t, album.AlbumUID, otherUid))
	})
	t.Run("UnknownAlbumByUID", func(t *testing.T) {
		const albumUid = "as6sg6bxpogzzzz1"
		t.Cleanup(func() {
			assert.NoError(t, UnscopedDb().Where("album_uid = ?", albumUid).Delete(&PhotoAlbum{}).Error)
		})
		require.NoError(t, AddPhotoToAlbums(otherUid, []string{albumUid}))
		assert.Len(t, albumEntries(t, albumUid, otherUid), 1)
	})
}
