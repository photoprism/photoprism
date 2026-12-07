package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/mutex"
)

// CleanupTestRemoveNewRecords attempts to remove all new Photo's and associated records.
func CleanupTestRemoveNewRecords(t *testing.T) {
	t.Helper()
	var photoId uint
	require.NoError(t, UnscopedDb().Model(&Photo{}).Select("max(id)").Scan(&photoId).Error)
	var keywordId uint
	require.NoError(t, UnscopedDb().Model(&Keyword{}).Select("max(id)").Scan(&keywordId).Error)
	var labelId uint
	require.NoError(t, UnscopedDb().Model(&Label{}).Select("max(id)").Scan(&labelId).Error)
	var albumId uint
	require.NoError(t, UnscopedDb().Model(&Album{}).Select("max(id)").Scan(&albumId).Error)
	var lensId uint
	require.NoError(t, UnscopedDb().Model(&Lens{}).Select("max(id)").Scan(&lensId).Error)

	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Lens{}, "id > ?", lensId).Error)
		require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "photo_id > ? OR keyword_id > ?", photoId, keywordId).Error)
		require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "photo_id > ? OR label_id > ?", photoId, labelId).Error)
		require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "photo_uid in (select photo_uid from photos where id > ?) OR album_uid in (select album_uid from albums where id > ?)", photoId, albumId).Error)
		require.NoError(t, UnscopedDb().Delete(&Marker{}, "file_uid in (select file_uid from files where photo_id > ?)", photoId).Error)
		require.NoError(t, UnscopedDb().Delete(&File{}, "photo_id > ?", photoId).Error)
		require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id > ?", photoId).Error)
		require.NoError(t, UnscopedDb().Delete(&Photo{}, "id > ?", photoId).Error)
		require.NoError(t, UnscopedDb().Delete(&Keyword{}, "id > ?", keywordId).Error)
		require.NoError(t, UnscopedDb().Delete(&Category{}, "label_id > ?", labelId).Error)
		require.NoError(t, UnscopedDb().Delete(&Label{}, "id > ?", labelId).Error)
		require.NoError(t, UnscopedDb().Delete(&Album{}, "id > ?", albumId).Error)
		FlushCaches()
	})
}

// CleanupTestRemoveAlbums removes the countries that are listed by AlbumSlug
func CleanupTestRemoveAlbums(t *testing.T, al ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range al {
			require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "album_uid in (select album_uid from albums where album_slug = ?)", c).Error)
			require.NoError(t, UnscopedDb().Delete(&Album{}, "album_slug = ?", c).Error)
		}
		FlushAlbumCache()
	})
}

// CleanupTestRemoveCountries removes the countries that are listed
func CleanupTestRemoveCountries(t *testing.T, cl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range cl {
			require.NoError(t, UnscopedDb().Delete(&Country{}, "id = ?", c).Error)
		}
		FlushCountryCache()
	})
}

// CleanupTestRemoveFolders removes the folders that are listed
func CleanupTestRemoveFolders(t *testing.T, root string, fl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, f := range fl {
			require.NoError(t, UnscopedDb().Delete(&Folder{}, "path = ? and root = ?", f, root).Error)
		}
	})
}

// CleanupTestRemoveCells removes the cells that are listed (by CellName)
func CleanupTestRemoveCells(t *testing.T, cl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range cl {
			require.NoError(t, UnscopedDb().Delete(&Cell{}, "cell_name = ?", c).Error)
		}
	})
}

// CleanupTestRemovePlaces removes the places that are listed (by PlaceLabel)
func CleanupTestRemovePlaces(t *testing.T, pl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pl {
			require.NoError(t, UnscopedDb().Delete(&Place{}, "place_label = ?", p).Error)
		}
	})
}

// CleanupTestRemoveKeywords removes any Keyword listed, and any PhotoKeywords associated.
func CleanupTestRemoveKeywords(t *testing.T, keywords ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, kw := range keywords {
			var k Keyword
			if UnscopedDb().First(&k, "keyword = ?", kw).Error == nil {
				require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "keyword_id = ?", k.ID).Error)
				require.NoError(t, UnscopedDb().Delete(&Keyword{}, "keyword = ?", kw).Error)
			}
		}
		FlushKeywordCache()
	})
}

// CleanupTestRemoveLabels removes any Label listed by LabelSlug, and the Category and any PhotoLabels associated.
func CleanupTestRemoveLabels(t *testing.T, labels ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, lb := range labels {
			var l Label
			require.NoError(t, UnscopedDb().Where("label_slug = ?", lb).First(&l).Error)
			require.NoError(t, UnscopedDb().Delete(&Category{}, "label_id = ?", l.ID).Error)
			require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "label_id = ?", l.ID).Error)
			require.NoError(t, UnscopedDb().Delete(&l).Error)
		}
		FlushLabelCache()
	})
}

// CleanupTestRemovePhotoLabels removes the photo labels that are listed
func CleanupTestRemovePhotoLabels(t *testing.T, pl ...[]uint) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pl {
			require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "photo_id = ? and label_id = ?", p[0], p[1]).Error)
		}
		FlushPhotoLabelCache()
	})
}

// CleanupTestRemovePhotoKeywords removes the photo keywords that are listed
func CleanupTestRemovePhotoKeywords(t *testing.T, pl ...[]uint) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pl {
			require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "photo_id = ? and keyword_id = ?", p[0], p[1]).Error)
		}
		FlushPhotoKeywordCache()
	})
}

// CleanupTestRemovePhotoDetails removes the photo details record for the photofixtures that are named
func CleanupTestRemovePhotoDetails(t *testing.T, pl ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pl {
			require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id = ?", PhotoFixtures.Get(p).ID).Error)
		}
	})
}

// CleanupTestRevertPlaces reverts Places to the Fixture values, removing any extra records
func CleanupTestRevertPlaces(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		validIds := []string{}
		for _, p := range PlaceFixtures {
			require.NoError(t, UnscopedDb().Save(&p).Error)
			validIds = append(validIds, p.ID)
		}
		p := UnknownPlace
		p.PhotoCount = -1
		require.NoError(t, UnscopedDb().Save(&p).Error)
		require.NoError(t, UnscopedDb().Delete(&Cell{}, "place_id NOT IN (?) AND place_id <> ?", validIds, "zz").Error)
		require.NoError(t, UnscopedDb().Delete(&Place{}, "id NOT IN (?) and id <> ?", validIds, "zz").Error)
	})
}

// CleanupTestRevertCells reverts Cells to the Fixture values, removing any extra records
func CleanupTestRevertCells(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		validIds := []string{}
		for _, p := range CellFixtures {
			require.NoError(t, UnscopedDb().Save(&p).Error)
			validIds = append(validIds, p.ID)
		}
		require.NoError(t, UnscopedDb().Delete(&Cell{}, "id NOT IN (?) AND id <> ?", validIds, "zz").Error)
	})
}

// CleanupTestRevertPhotos reverts Photos to the Fixture values, removing any extra records
func CleanupTestRevertPhotos(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		validIds := []uint{}
		validUIDs := []string{}
		for _, p := range PhotoFixtures {
			require.NoError(t, UnscopedDb().Save(&p).Error)
			validIds = append(validIds, p.ID)
			validUIDs = append(validUIDs, p.PhotoUID)
		}
		// If referential integrity is enabled, then all the child records will need to be clean up, similar to this.
		// require.NoError(t, UnscopedDb().Delete(&File{}, "photo_id NOT IN (?) AND photo_id <> 0 AND photo_id IS NOT NULL", validIds).Error)
		require.NoError(t, UnscopedDb().Delete(&Photo{}, "id NOT IN (?)", validIds).Error)
	})
}

// CleanupTestRevertPhotoKeywords reverts PhotoKeywords to the Fixture values, removing any extra records
func CleanupTestRevertPhotoKeywords(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "photo_id IS NOT NULL").Error)
		for _, p := range PhotoKeywordFixtures {
			require.NoError(t, UnscopedDb().Create(&p).Error)
		}
		FlushPhotoKeywordCache()
	})
}

// CleanupTestRevertDetails reverts Details to the Fixture values, removing any extra records
func CleanupTestRevertDetails(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id IS NOT NULL").Error)
		for _, p := range DetailsFixtures {
			require.NoError(t, UnscopedDb().Create(&p).Error)
		}
	})
}

// CleanupTestRevertFiles reverts Files to the Fixture values, removing any extra records
func CleanupTestRevertFiles(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Files{}, "id IS NOT NULL").Error)
		photoIds := []uint{}
		for _, p := range FileFixtures {
			require.NoError(t, UnscopedDb().Create(&p).Error)
			photoIds = append(photoIds, p.PhotoID)
		}
		RegenerateIndexForPhotoIDs(photoIds)
	})
}

// CleanupTestRevertDuplicates reverts Duplicates to the Fixture values, removing any extra records
func CleanupTestRevertDuplicates(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Duplicate{}, "1=1").Error)
	})
}

// CleanupTestRevertFaces reverts Faces to the Fixture values, removing any extra records
func CleanupTestRevertFaces(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Face{}, "id IS NOT NULL").Error)
		for _, f := range FaceFixtures {
			require.NoError(t, UnscopedDb().Create(&f).Error)
		}
	})
}

// CleanupTestRevertMarkers reverts Markers to the Fixture values, removing any extra records
func CleanupTestRevertMarkers(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Marker{}, "marker_uid IS NOT NULL").Error)
		for _, m := range MarkerFixtures {
			require.NoError(t, UnscopedDb().Create(&m).Error)
		}
	})
}

// CleanupTestSaveFaces saves the face fixtures that are named
func CleanupTestSaveFaces(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(FaceFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSaveMarkers saves the marker fixtures that are named
func CleanupTestSaveMarkers(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(MarkerFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSaveSubjects saves the subject fixtures that are named
func CleanupTestSaveSubjects(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(SubjectFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSavePhotos saves the photo fixtures that are named
func CleanupTestSavePhotos(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(PhotoFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSaveFiles saves the file fixtures that are named
func CleanupTestSaveFiles(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		photoIDs := []uint{}
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(FileFixtures.Pointer(fn)).Error)
			photoIDs = append(photoIDs, FileFixtures.Get(fn).PhotoID)
		}
		RegenerateIndexForPhotoIDs(photoIDs)
	})
}

// CleanupTestSaveAlbums saves the album fixtures that are named
func CleanupTestSaveAlbums(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(AlbumFixtures.Pointer(fn)).Error)
		}
		FlushAlbumCache()
	})
}

// CleanupTestSaveFolders saves the folder fixtures that are named
func CleanupTestSaveFolders(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(FolderFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSaveLabels saves the label fixtures that are named
func CleanupTestSaveLabels(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(LabelFixtures.Pointer(fn)).Error)
		}
		FlushLabelCache()
	})
}

// CleanupTestSavePhotoAlbums saves the photo album fixtures that are named, MUST match an existing PhotoAlbumFixtures record!
func CleanupTestSavePhotoAlbums(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(PhotoAlbumFixtures.Pointer(fn, "", "")).Error)
		}
	})
}

// CleanupTestSavePhotoLabels saves the photo label based on the photo fixtures that are named
func CleanupTestSavePhotoLabels(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			photo := PhotoFixtures.Get(fn)
			for _, pl := range photo.Labels {
				pl.PhotoID, pl.Photo, pl.Label = photo.ID, nil, nil
				require.NoError(t, UnscopedDb().Save(&pl).Error)
			}
		}
		FlushPhotoLabelCache()
	})
}

// CleanupTestSaveCameras saves the camera fixtures that are named
func CleanupTestSaveCameras(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(CameraFixtures.Pointer(fn)).Error)
		}
		FlushCameraCache()
	})
}

// CleanupTestSaveLens saves the lens fixtures that are named
func CleanupTestSaveLens(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(LensFixtures.Pointer(fn)).Error)
		}
		FlushLensCache()
	})
}

// CleanupTestSaveUsers saves the user fixtures that are named
func CleanupTestSaveUsers(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(UserFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSaveLinks saves the link fixtures that are named
func CleanupTestSaveLinks(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(LinkFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSaveSessions saves the session fixtures that are named
func CleanupTestSaveSessions(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			t.Logf("Session = %+v", SessionFixtures.Pointer(fn))
			require.NoError(t, UnscopedDb().Save(SessionFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSavePhotoKeywords saves the PhotoKeyword fixtures that are named
func CleanupTestSavePhotoKeywords(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(PhotoKeywordFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestSavePasscodes saves the Passcode fixtures that are named
func CleanupTestSavePasscodes(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, fn := range names {
			require.NoError(t, UnscopedDb().Save(PasscodeFixtures.Pointer(fn)).Error)
		}
	})
}

// CleanupTestResetPhotoCounts resets PhotoCount to the value in the fixtures, must not be used within a t.Cleanup func
func CleanupTestResetPhotoCounts(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		WaitForAsyncJobs()
		for _, fl := range LabelFixtures {
			require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = ?", fl.ID).Updates(Values{"photo_count": fl.PhotoCount}).Error)
		}
		for _, fp := range PlaceFixtures {
			require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", fp.ID).Updates(Values{"photo_count": fp.PhotoCount}).Error)
		}
		for _, fs := range SubjectFixtures {
			require.NoError(t, UnscopedDb().Model(&Subject{}).Where("subj_uid = ?", fs.SubjUID).Updates(Values{"photo_count": fs.PhotoCount, "file_count": fs.FileCount}).Error)
		}
		require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = 1").Updates(Values{"photo_count": -1}).Error)
		require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", "zz").Updates(Values{"photo_count": -1}).Error)
		FlushLabelCache()
	})
}

// CleanupTestResetThumbnails resets Thumb and UpdatedAt to the value in the fixtures, must not be used within a t.Cleanup func
func CleanupTestResetThumbnails(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		WaitForAsyncJobsTimeout(15 * time.Second)
		mutex.Index.Lock()
		defer mutex.Index.Unlock()
		for _, fa := range AlbumFixtures {
			require.NoError(t, UnscopedDb().Model(&Album{}).Where("id = ?", fa.ID).Updates(Values{"thumb": fa.Thumb, "updated_at": fa.UpdatedAt}).Error)
		}
		for _, fl := range LabelFixtures {
			require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = ?", fl.ID).Updates(Values{"thumb": fl.Thumb, "updated_at": fl.UpdatedAt}).Error)
		}
		for _, fs := range SubjectFixtures {
			require.NoError(t, UnscopedDb().Model(&Subject{}).Where("subj_uid = ?", fs.SubjUID).Updates(Values{"thumb": fs.Thumb, "updated_at": fs.UpdatedAt}).Error)
		}
		FlushLabelCache()
	})
}
