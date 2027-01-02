package query

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
)

func TestPhotoAlbumUIDs(t *testing.T) {
	const owner = "uqxetse3cy5eo9z2"

	photo := entity.PhotoFixtures.Get("Photo04")
	first := entity.NewUserAlbum("Photo Album UIDs A", entity.AlbumManual, "", owner)
	second := entity.NewUserAlbum("Photo Album UIDs B", entity.AlbumManual, "", owner)

	for _, album := range []*entity.Album{first, second} {
		require.NoError(t, album.Create())
		require.NoError(t, entity.NewPhotoAlbum(photo.PhotoUID, album.AlbumUID).Create())
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "album_uid = ?", album.AlbumUID)
			entity.UnscopedDb().Unscoped().Delete(album)
		})
	}

	result, err := PhotoAlbumUIDs([]string{photo.PhotoUID, "psunknown"})
	require.NoError(t, err)
	assert.Contains(t, result[photo.PhotoUID], first.AlbumUID)
	assert.Contains(t, result[photo.PhotoUID], second.AlbumUID)
	assert.IsIncreasing(t, result[photo.PhotoUID])
	assert.NotContains(t, result, "psunknown")

	// Entries of hidden and removed pictures are marked as missing.
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("album_uid = ?", first.AlbumUID).UpdateColumn("missing", true).Error)
	result, err = PhotoAlbumUIDs([]string{photo.PhotoUID})
	require.NoError(t, err)
	assert.NotContains(t, result[photo.PhotoUID], first.AlbumUID)
	result, err = PhotoAlbumEntryUIDs([]string{photo.PhotoUID})
	require.NoError(t, err)
	assert.Contains(t, result[photo.PhotoUID], first.AlbumUID)
	assert.Contains(t, result[photo.PhotoUID], second.AlbumUID)

	// Hidden entries and deleted albums do not count.
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("album_uid = ?", first.AlbumUID).UpdateColumn("hidden", true).Error)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", second.AlbumUID).UpdateColumn("deleted_at", entity.Now()).Error)
	result, err = PhotoAlbumUIDs([]string{photo.PhotoUID})
	require.NoError(t, err)
	assert.NotContains(t, result[photo.PhotoUID], first.AlbumUID)
	assert.NotContains(t, result[photo.PhotoUID], second.AlbumUID)

	result, err = PhotoAlbumEntryUIDs([]string{photo.PhotoUID})
	require.NoError(t, err)
	assert.NotContains(t, result[photo.PhotoUID], first.AlbumUID)
	assert.NotContains(t, result[photo.PhotoUID], second.AlbumUID)

	// Only an album with a filter hides pictures, as any other keeps an entry of those that were removed.
	result, err = PhotoHiddenAlbumUIDs([]string{photo.PhotoUID})
	require.NoError(t, err)
	assert.NotContains(t, result[photo.PhotoUID], first.AlbumUID)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", first.AlbumUID).UpdateColumn("album_filter", "public:true").Error)
	result, err = PhotoHiddenAlbumUIDs([]string{photo.PhotoUID})
	require.NoError(t, err)
	assert.Contains(t, result[photo.PhotoUID], first.AlbumUID)

	result, err = PhotoAlbumUIDs(nil)
	require.NoError(t, err)
	assert.Empty(t, result)
}

func TestFileUIDsBelow(t *testing.T) {
	photo := entity.PhotoFixtures.Get("Photo04")

	// addFile adds an indexed file with the name.
	addFile := func(name string) FileName {
		file := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals, FileName: name, FileHash: "uids-below-" + name}
		require.NoError(t, file.Create())
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(file) })

		return FileName{PhotoUID: photo.PhotoUID, FileUID: file.FileUID, FileRoot: entity.RootOriginals, FileName: name}
	}

	inside, nested := addFile("uids_below/a.jpg"), addFile("uids_below/sub/b.jpg")
	outside := addFile("uidsXbelow/c.jpg")
	addFile("UIDs_below/d.jpg")

	result, err := FileUIDsBelow(entity.RootOriginals, "uids_below", 100)
	require.NoError(t, err)
	assert.ElementsMatch(t, []FileName{inside, nested}, result, "wildcards are not expanded, and case matters")

	result, err = FileUIDsByName(entity.RootOriginals, "uids_below/a.jpg")
	require.NoError(t, err)
	assert.Equal(t, []FileName{inside}, result)

	result, err = FileUIDsByName(entity.RootOriginals, "uids_below")
	require.NoError(t, err)
	assert.Empty(t, result)

	result, err = FileUIDsBelow(entity.RootOriginals, "uids_below", 1)
	require.NoError(t, err)
	assert.Len(t, result, 1)

	result, err = FileUIDsBelow(entity.RootOriginals, "", 100000)
	require.NoError(t, err)
	assert.Contains(t, result, nested)
	assert.Contains(t, result, outside)

	result, err = FileUIDsBelow(entity.RootSidecar, "uids_below", 100)
	require.NoError(t, err)
	assert.Empty(t, result)
}
