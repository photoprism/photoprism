//go:build develop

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
		require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "album_uid in (select album_uid from albums where album_slug in (?))", al).Error)
		require.NoError(t, UnscopedDb().Delete(&Album{}, "album_slug in (?)", al).Error)
		FlushAlbumCache()
	})
}

// CleanupTestRemoveCountries removes the countries that are listed
func CleanupTestRemoveCountries(t *testing.T, cl ...string) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Country{}, "id in (?)", cl).Error)
		FlushCountryCache()
	})
}

// CleanupTestRemoveFolders removes the folders that are listed
func CleanupTestRemoveFolders(t *testing.T, root string, fl ...string) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Folder{}, "root = ? and path in (?)", root, fl).Error)
	})
}

// CleanupTestRemoveCells removes the cells that are listed (by CellName)
func CleanupTestRemoveCells(t *testing.T, cl ...string) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Cell{}, "cell_name in (?)", cl).Error)
	})
}

// CleanupTestRemovePlaces removes the places that are listed (by PlaceLabel)
func CleanupTestRemovePlaces(t *testing.T, pl ...string) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Place{}, "place_label in (?)", pl).Error)
	})
}

// CleanupTestRemoveKeywords removes any Keyword listed, and any PhotoKeywords associated.
func CleanupTestRemoveKeywords(t *testing.T, keywords ...string) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "keyword_id in (select id from keywords where keyword in (?))", keywords).Error)
		require.NoError(t, UnscopedDb().Delete(&Keyword{}, "keyword in (?)", keywords).Error)
		FlushKeywordCache()
	})
}

// CleanupTestRemoveLabels removes any Label listed by LabelSlug, and the Category and any PhotoLabels associated.
func CleanupTestRemoveLabels(t *testing.T, labels ...string) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Delete(&Category{}, "label_id in (select id from labels where label_slug in (?))", labels).Error)
		require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "label_id in (select id from labels where label_slug in (?))", labels).Error)
		require.NoError(t, UnscopedDb().Delete(&Label{}, "label_slug in (?)", labels).Error)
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
		photoIDs := []uint{}
		for _, p := range pl {
			photoIDs = append(photoIDs, PhotoFixtures.Get(p).ID)
		}
		require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id in (?)", photoIDs).Error)
	})
}

// CleanupTestSaveFaces saves the face fixtures that are named
func CleanupTestSaveFaces(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		faces := []Face{}
		for _, fn := range names {
			faces = append(faces, FaceFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&faces).Error)
	})
}

// CleanupTestSaveMarkers saves the marker fixtures that are named
func CleanupTestSaveMarkers(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		markers := []Marker{}
		for _, fn := range names {
			markers = append(markers, MarkerFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&markers).Error)
	})
}

// CleanupTestSaveSubjects saves the subject fixtures that are named
func CleanupTestSaveSubjects(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		subjects := []Subject{}
		for _, fn := range names {
			subjects = append(subjects, SubjectFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&subjects).Error)
	})
}

// CleanupTestSavePhotos saves the photo fixtures that are named
func CleanupTestSavePhotos(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		photos := []Photo{}
		for _, fn := range names {
			photos = append(photos, PhotoFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&photos).Error)
	})
}

// CleanupTestSaveFiles saves the file fixtures that are named
func CleanupTestSaveFiles(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		photoIDs := []uint{}
		files := []File{}
		for _, fn := range names {
			files = append(files, FileFixtures.Get(fn))
			photoIDs = append(photoIDs, FileFixtures.Get(fn).PhotoID)
		}
		require.NoError(t, UnscopedDb().Save(&files).Error)
		RegenerateIndexForPhotoIDs(photoIDs)
	})
}

// CleanupTestSaveAlbums saves the album fixtures that are named
func CleanupTestSaveAlbums(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		albums := []Album{}
		for _, fn := range names {
			albums = append(albums, AlbumFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(albums).Error)
		FlushAlbumCache()
	})
}

// CleanupTestSaveFolders saves the folder fixtures that are named
func CleanupTestSaveFolders(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		folders := []Folder{}
		for _, fn := range names {
			folders = append(folders, FolderFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(folders).Error)
	})
}

// CleanupTestSaveLabels saves the label fixtures that are named
func CleanupTestSaveLabels(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		labels := []Label{}
		for _, fn := range names {
			labels = append(labels, LabelFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(labels).Error)
		FlushLabelCache()
	})
}

// CleanupTestSavePhotoAlbums saves the photo album fixtures that are named, MUST match an existing PhotoAlbumFixtures record!
func CleanupTestSavePhotoAlbums(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pas := []PhotoAlbum{}
		for _, fn := range names {
			pas = append(pas, PhotoAlbumFixtures.Get(fn, "", ""))
		}
		require.NoError(t, UnscopedDb().Save(&pas).Error)
	})
}

// CleanupTestSavePhotoLabels saves all the photo labels based on the photo fixtures that are named
func CleanupTestSavePhotoLabels(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pls := []PhotoLabel{}
		for _, fn := range names {
			photo := PhotoFixtures.Get(fn)
			for _, pl := range photo.Labels {
				pl.PhotoID, pl.Photo, pl.Label = photo.ID, nil, nil
				pls = append(pls, pl)
			}
		}
		require.NoError(t, UnscopedDb().Save(&pls).Error)
		FlushPhotoLabelCache()
	})
}

// CleanupTestSaveCameras saves the camera fixtures that are named
func CleanupTestSaveCameras(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		cameras := []Camera{}
		for _, fn := range names {
			cameras = append(cameras, CameraFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&cameras).Error)
		FlushCameraCache()
	})
}

// CleanupTestSaveLens saves the lens fixtures that are named
func CleanupTestSaveLens(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		lenses := []Lens{}
		for _, fn := range names {
			lenses = append(lenses, LensFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(lenses).Error)
		FlushLensCache()
	})
}

// CleanupTestSaveUsers saves the user fixtures that are named
func CleanupTestSaveUsers(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		users := []User{}
		for _, fn := range names {
			users = append(users, UserFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(users).Error)
	})
}

// CleanupTestSaveLinks saves the link fixtures that are named
func CleanupTestSaveLinks(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		links := []Link{}
		for _, fn := range names {
			links = append(links, LinkFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&links).Error)
	})
}

// CleanupTestSaveSessions saves the session fixtures that are named
func CleanupTestSaveSessions(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		sessions := []Session{}
		for _, fn := range names {
			sessions = append(sessions, SessionFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&sessions).Error)
	})
}

// CleanupTestSavePhotoKeywords saves the PhotoKeyword fixtures that are named
func CleanupTestSavePhotoKeywords(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pks := []PhotoKeyword{}
		for _, fn := range names {
			pks = append(pks, PhotoKeywordFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&pks).Error)
	})
}

// CleanupTestSavePasscodes saves the Passcode fixtures that are named
func CleanupTestSavePasscodes(t *testing.T, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pcs := []Passcode{}
		for _, fn := range names {
			pcs = append(pcs, PasscodeFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&pcs).Error)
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

// CleanupTestUsersClearLoginAt resets the LoginAt for the listed ID's to nil
func CleanupTestUsersClearLoginAt(t *testing.T, idList ...uint) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Model(&User{}).Where("id in (?)", idList).UpdateColumn("login_at", nil).Error)
	})
}
