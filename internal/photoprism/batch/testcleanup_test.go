package batch

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/mutex"
)

// cleanupTestRemoveOriginalsSidecar recreates the empty OriginalsPath, SidecarPath and CachePath
func cleanupTestRemoveOriginalsSidecar(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		c := config.TestConfig()
		op := c.OriginalsPath()
		require.NoError(t, os.RemoveAll(op))
		require.NoError(t, os.MkdirAll(op, 0o777))
		sp := c.SidecarPath()
		require.NoError(t, os.RemoveAll(sp))
		require.NoError(t, os.MkdirAll(sp, 0o777))
		cp := c.CachePath()
		require.NoError(t, os.RemoveAll(cp))
		require.NoError(t, os.MkdirAll(cp, 0o777))
	})
}

// cleanupTestRemoveNewRecords attempts to remove all new Photo's and associated records.
func cleanupTestRemoveNewRecords(t *testing.T) {
	t.Helper()
	var photoId uint
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Select("max(id)").Scan(&photoId).Error)
	var keywordId uint
	require.NoError(t, entity.UnscopedDb().Model(&entity.Keyword{}).Select("max(id)").Scan(&keywordId).Error)
	var labelId uint
	require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Select("max(id)").Scan(&labelId).Error)
	var albumId uint
	require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Select("max(id)").Scan(&albumId).Error)
	var lensId uint
	require.NoError(t, entity.UnscopedDb().Model(&entity.Lens{}).Select("max(id)").Scan(&lensId).Error)

	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Lens{}, "id > ?", lensId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "photo_id > ? OR keyword_id > ?", photoId, keywordId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id > ? OR label_id > ?", photoId, labelId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "photo_uid in (select photo_uid from photos where id > ?) OR album_uid in (select album_uid from albums where id > ?)", photoId, albumId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Marker{}, "file_uid in (select file_uid from files where photo_id > ?)", photoId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.File{}, "photo_id > ?", photoId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id > ?", photoId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Photo{}, "id > ?", photoId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Keyword{}, "id > ?", keywordId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Category{}, "label_id > ?", labelId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Label{}, "id > ?", labelId).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "id > ?", albumId).Error)
		entity.FlushCaches()
	})
}

// cleanupTestRemoveAlbums removes the countries that are listed by AlbumSlug
func cleanupTestRemoveAlbums(t *testing.T, al ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range al {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid in (select album_uid from albums where album_slug = ?)", c).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_slug = ?", c).Error)
		}
		entity.FlushAlbumCache()
	})
}

// cleanupTestRemoveCountries removes the countries that are listed
func cleanupTestRemoveCountries(t *testing.T, cl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range cl {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Country{}, "id = ?", c).Error)
		}
		entity.FlushCountryCache()
	})
}

// cleanupTestRemoveFolders removes the folders that are listed
func cleanupTestRemoveFolders(t *testing.T, root string, fl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, f := range fl {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Folder{}, "path = ? and root = ?", f, root).Error)
		}
	})
}

// cleanupTestRemoveCells removes the cells that are listed (by CellName)
func cleanupTestRemoveCells(t *testing.T, cl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range cl {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Cell{}, "cell_name = ?", c).Error)
		}
	})
}

// cleanupTestRemovePlaces removes the places that are listed (by PlaceLabel)
func cleanupTestRemovePlaces(t *testing.T, pl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pl {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Place{}, "place_label = ?", p).Error)
		}
	})
}

// cleanupTestRemoveKeywords removes any Keyword listed, and any PhotoKeywords associated.
func cleanupTestRemoveKeywords(t *testing.T, keywords ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, kw := range keywords {
			var k entity.Keyword
			if entity.UnscopedDb().First(&k, "keyword = ?", kw).Error == nil {
				require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "keyword_id = ?", k.ID).Error)
				require.NoError(t, entity.UnscopedDb().Delete(&entity.Keyword{}, "keyword = ?", kw).Error)
			}
		}
		entity.FlushKeywordCache()
	})
}

// cleanupTestRemoveLabels removes any Label listed by LabelSlug, and the Category and any PhotoLabels associated.
func cleanupTestRemoveLabels(t *testing.T, labels ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, lb := range labels {
			var l entity.Label
			require.NoError(t, entity.UnscopedDb().Where("label_slug = ?", lb).First(&l).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Category{}, "label_id = ?", l.ID).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "label_id = ?", l.ID).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&l).Error)
		}
		entity.FlushLabelCache()
	})
}

// cleanupTestRemovePhotoLabels removes the photo labels that are listed
func cleanupTestRemovePhotoLabels(t *testing.T, pl ...[]uint) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pl {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id = ? and label_id = ?", p[0], p[1]).Error)
		}
		entity.FlushPhotoLabelCache()
	})
}

// cleanupTestRemovePhotoDetails removes the photo details record for the photofixtures that are named
func cleanupTestRemovePhotoDetails(t *testing.T, pl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pl {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id = ?", entity.PhotoFixtures.Get(p).ID).Error)
		}
	})
}

// cleanupTestRevertPlaces reverts Places to the Fixture values, removing any extra records
func cleanupTestRevertPlaces(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		validIds := []string{}
		for _, p := range entity.PlaceFixtures {
			require.NoError(t, entity.UnscopedDb().Save(&p).Error)
			validIds = append(validIds, p.ID)
		}
		p := entity.UnknownPlace
		p.PhotoCount = -1
		require.NoError(t, entity.UnscopedDb().Save(&p).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Cell{}, "place_id NOT IN (?) AND place_id <> ?", validIds, "zz").Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Place{}, "id NOT IN (?) and id <> ?", validIds, "zz").Error)
	})
}

// cleanupTestRevertCells reverts Cells to the Fixture values, removing any extra records
func cleanupTestRevertCells(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		validIds := []string{}
		for _, p := range entity.CellFixtures {
			require.NoError(t, entity.UnscopedDb().Save(&p).Error)
			validIds = append(validIds, p.ID)
		}
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Cell{}, "id NOT IN (?) AND id <> ?", validIds, "zz").Error)
	})
}

// cleanupTestRevertPhotos reverts Photos to the Fixture values, removing any extra records
func cleanupTestRevertPhotos(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		validIds := []uint{}
		validUIDs := []string{}
		for _, p := range entity.PhotoFixtures {
			require.NoError(t, entity.UnscopedDb().Save(&p).Error)
			validIds = append(validIds, p.ID)
			validUIDs = append(validUIDs, p.PhotoUID)
		}
		// If referential integrity is enabled, then all the child records will need to be clean up, similar to this.
		// require.NoError(t, entity.UnscopedDb().Delete(&entity.File{}, "photo_id NOT IN (?) AND photo_id <> 0 AND photo_id IS NOT NULL", validIds).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Photo{}, "id NOT IN (?)", validIds).Error)
	})
}

// cleanupTestRevertPhotoKeywords reverts PhotoKeywords to the Fixture values, removing any extra records
func cleanupTestRevertPhotoKeywords(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "photo_id IS NOT NULL").Error)
		for _, p := range entity.PhotoKeywordFixtures {
			require.NoError(t, entity.UnscopedDb().Create(&p).Error)
		}
		entity.FlushPhotoKeywordCache()
	})
}

// cleanupTestRevertDetails reverts Details to the Fixture values, removing any extra records
func cleanupTestRevertDetails(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id IS NOT NULL").Error)
		for _, p := range entity.DetailsFixtures {
			require.NoError(t, entity.UnscopedDb().Create(&p).Error)
		}
	})
}

// cleanupTestRevertFiles reverts Files to the Fixture values, removing any extra records
func cleanupTestRevertFiles(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Files{}, "id IS NOT NULL").Error)
		photoIds := []uint{}
		for _, p := range entity.FileFixtures {
			require.NoError(t, entity.UnscopedDb().Create(&p).Error)
			photoIds = append(photoIds, p.PhotoID)
		}
		entity.RegenerateIndexForPhotoIDs(photoIds)
	})
}

// cleanupTestRevertDuplicates reverts Duplicates to the Fixture values, removing any extra records
func cleanupTestRevertDuplicates(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Duplicate{}, "1=1").Error)
	})
}

// cleanupTestSaveFaces saves the face fixtures that are named
func cleanupTestSaveFaces(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.FaceFixtures.Pointer(fn)).Error)
		}
	})
}

// cleanupTestSaveMarkers saves the marker fixtures that are named
func cleanupTestSaveMarkers(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.MarkerFixtures.Pointer(fn)).Error)
		}
	})
}

// cleanupTestSaveSubjects saves the subject fixtures that are named
func cleanupTestSaveSubjects(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.SubjectFixtures.Pointer(fn)).Error)
		}
	})
}

// cleanupTestSavePhotos saves the photo fixtures that are named
func cleanupTestSavePhotos(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.PhotoFixtures.Pointer(fn)).Error)
		}
	})
}

// cleanupTestSaveFiles saves the file fixtures that are named
func cleanupTestSaveFiles(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		photoIDs := []uint{}
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.FileFixtures.Pointer(fn)).Error)
			photoIDs = append(photoIDs, entity.FileFixtures.Get(fn).PhotoID)
		}
		entity.RegenerateIndexForPhotoIDs(photoIDs)
	})
}

// cleanupTestSaveAlbums saves the album fixtures that are named
func cleanupTestSaveAlbums(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.AlbumFixtures.Pointer(fn)).Error)
		}
		entity.FlushAlbumCache()
	})
}

// cleanupTestSaveFolders saves the folder fixtures that are named
func cleanupTestSaveFolders(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.FolderFixtures.Pointer(fn)).Error)
		}
	})
}

// cleanupTestSaveLabels saves the label fixtures that are named
func cleanupTestSaveLabels(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.LabelFixtures.Pointer(fn)).Error)
		}
		entity.FlushLabelCache()
	})
}

// cleanupTestSavePhotoAlbums saves the photo album fixtures that are named, MUST match an existing PhotoAlbumFixtures record!
func cleanupTestSavePhotoAlbums(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.PhotoAlbumFixtures.Pointer(fn, "", "")).Error)
		}
	})
}

// cleanupTestSavePhotoLabels saves the photo label based on the photo fixtures that are named
func cleanupTestSavePhotoLabels(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			photo := entity.PhotoFixtures.Get(fn)
			for _, pl := range photo.Labels {
				pl.PhotoID, pl.Photo, pl.Label = photo.ID, nil, nil
				require.NoError(t, entity.UnscopedDb().Save(&pl).Error)
				t.Log(pl)
			}
		}
		entity.FlushPhotoLabelCache()
	})
}

// cleanupTestSaveCameras saves the camera fixtures that are named
func cleanupTestSaveCameras(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.CameraFixtures.Pointer(fn)).Error)
		}
		entity.FlushCameraCache()
	})
}

// cleanupTestSaveLens saves the lens fixtures that are named
func cleanupTestSaveLens(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, entity.UnscopedDb().Save(entity.LensFixtures.Pointer(fn)).Error)
		}
		entity.FlushLensCache()
	})
}

// cleanupTestResetPhotoCounts resets PhotoCount to the value in the fixtures, must not be used within a t.Cleanup func
func cleanupTestResetPhotoCounts(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		entity.WaitForAsyncJobs()
		for _, fl := range entity.LabelFixtures {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Where("id = ?", fl.ID).Updates(entity.Values{"photo_count": fl.PhotoCount}).Error)
		}
		for _, fp := range entity.PlaceFixtures {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Place{}).Where("id = ?", fp.ID).Updates(entity.Values{"photo_count": fp.PhotoCount}).Error)
		}
		for _, fs := range entity.SubjectFixtures {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Subject{}).Where("subj_uid = ?", fs.SubjUID).Updates(entity.Values{"photo_count": fs.PhotoCount, "file_count": fs.FileCount}).Error)
		}
		require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Where("id = 1").Updates(entity.Values{"photo_count": -1}).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Place{}).Where("id = ?", "zz").Updates(entity.Values{"photo_count": -1}).Error)
		entity.FlushLabelCache()
	})
}

// cleanupTestResetThumbnails resets Thumb and UpdatedAt to the value in the fixtures, must not be used within a t.Cleanup func
func cleanupTestResetThumbnails(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		entity.WaitForAsyncJobsTimeout(15 * time.Second)
		mutex.Index.Lock()
		defer mutex.Index.Unlock()
		for _, fa := range entity.AlbumFixtures {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("id = ?", fa.ID).Updates(entity.Values{"thumb": fa.Thumb, "updated_at": fa.UpdatedAt}).Error)
		}
		for _, fl := range entity.LabelFixtures {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Where("id = ?", fl.ID).Updates(entity.Values{"thumb": fl.Thumb, "updated_at": fl.UpdatedAt}).Error)
		}
		for _, fs := range entity.SubjectFixtures {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Subject{}).Where("subj_uid = ?", fs.SubjUID).Updates(entity.Values{"thumb": fs.Thumb, "updated_at": fs.UpdatedAt}).Error)
		}
		entity.FlushLabelCache()
	})
}
