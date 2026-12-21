package testentity

// This file is the primary version of the cleanup routines for entity.
// There is a copy in internal/entity/test_cleanup_test.go which has the same cleanups, but all as private test functions.
// If you need to make changes, then ensure that they are made to this file, and the one in internal/entity/test_cleanup_test.go

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/mutex"
)

// CleanupTestRemoveNewAlbumRecords attempts to remove all new Album's and associated records.
func CleanupTestRemoveNewAlbumRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var albumId uint
		require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Select("max(id)").Scan(&albumId).Error)

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid in (select album_uid from albums where id > ?)", albumId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "id > ?", albumId).Error)
			entity.FlushAlbumCache()
		})
	}
}

// CleanupTestRemoveNewDetailsRecords removes and Detail that is not in the fixtures.
func CleanupTestRemoveNewDetailsRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			uintIDs := []uint{}
			for _, fd := range entity.DetailsFixtures {
				uintIDs = append(uintIDs, fd.PhotoID)
			}
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id not in (?)", uintIDs).Error)
		})
	}
}

// CleanupTestRemoveNewDuplicateRecords removes all duplicate records, as there isn't a fixture.
func CleanupTestRemoveNewDuplicateRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Duplicate{}, "file_name is not null").Error)
		})
	}
}

// CleanupTestRemoveNewCellRecords removes any Cell that is not in the fixtures.
func CleanupTestRemoveNewCellRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			stringIDs := []string{"zz"}
			for _, fd := range entity.CellFixtures {
				stringIDs = append(stringIDs, fd.ID)
			}
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Cell{}, "id not in (?)", stringIDs).Error)
		})
	}
}

// CleanupTestRemoveNewPlaceRecords removes any Place that is not in the fixtures.
func CleanupTestRemoveNewPlaceRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			stringIDs := []string{"zz"}
			for _, fd := range entity.PlaceFixtures {
				stringIDs = append(stringIDs, fd.ID)
			}
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Place{}, "id not in (?)", stringIDs).Error)
		})
	}
}

// CleanupTestRemoveNewKeywordRecords attempts to remove all new Keyword's and associated records.
func CleanupTestRemoveNewKeywordRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var keywordId uint
		require.NoError(t, entity.UnscopedDb().Model(&entity.Keyword{}).Select("max(id)").Scan(&keywordId).Error)

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "keyword_id > ?", keywordId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Keyword{}, "id > ?", keywordId).Error)
			entity.FlushKeywordCache()
			entity.FlushPhotoKeywordCache()
		})
	}
}

// CleanupTestRemoveNewPhotoKeywordRecords attempts to remove all PhotoKeywords that are not in the fixtures.
func CleanupTestRemoveNewPhotoKeywordRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			q := entity.UnscopedDb().Model(&entity.PhotoKeyword{})
			for _, kwf := range entity.PhotoKeywordFixtures {
				q.Not("photo_id = ? and keyword_id = ?", kwf.PhotoID, kwf.KeywordID)
			}
			require.NoError(t, q.Delete(&entity.PhotoKeyword{}).Error)
		})
	}
}

// CleanupTestRemoveNewSubjectRecords removes all new Subject's that are not a fixture record.
func CleanupTestRemoveNewSubjectRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		startTime := time.Now().Truncate(time.Second)
		t.Cleanup(func() {
			sl := []string{"dangling-subject", "jane-doe", "actress-a", "actor-a", "john-doe", "joe-biden"}
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Subject{}, "created_at >= ? AND subj_slug NOT IN (?)", startTime, sl).Error)
		})
	}
}

// CleanupTestRemoveNewPhotoRecords attempts to remove all new Photo's and associated records.
func CleanupTestRemoveNewPhotoRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var photoId uint
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Select("max(id)").Scan(&photoId).Error)

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "photo_id > ?", photoId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id > ?", photoId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "photo_uid in (select photo_uid from photos where id > ?)", photoId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Marker{}, "file_uid in (select file_uid from files where photo_id > ?)", photoId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.File{}, "photo_id > ?", photoId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id > ?", photoId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Photo{}, "id > ?", photoId).Error)
			entity.FlushAlbumCache()
			entity.FlushKeywordCache()
			entity.FlushPhotoKeywordCache()
			entity.FlushLabelCache()
			entity.FlushPhotoLabelCache()
		})
	}
}

// CleanupTestRemoveNewLabelRecords attempts to remove all new Label's and associated records.
func CleanupTestRemoveNewLabelRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var labelId uint
		require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Select("max(id)").Scan(&labelId).Error)

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "label_id > ?", labelId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Category{}, "label_id > ?", labelId).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Label{}, "id > ?", labelId).Error)
			entity.FlushLabelCache()
			entity.FlushPhotoLabelCache()
		})
	}
}

// CleanupTestRemoveNewLensRecords attempts to remove all new Lens's and associated records.
func CleanupTestRemoveNewLensRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var lensId uint
		require.NoError(t, entity.UnscopedDb().Model(&entity.Lens{}).Select("max(id)").Scan(&lensId).Error)

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Lens{}, "id > ?", lensId).Error)
			entity.FlushLensCache()
		})
	}
}

// CleanupTestRemoveAlbums removes the albums that are listed by AlbumSlug
func CleanupTestRemoveAlbums(t testing.TB, al ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid in (select album_uid from albums where album_slug in (?))", al).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_slug in (?)", al).Error)
			entity.FlushAlbumCache()
		})
	}
}

// CleanupTestRemoveCountries removes the countries that are listed
func CleanupTestRemoveCountries(t testing.TB, cl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Country{}, "id in (?)", cl).Error)
			entity.FlushCountryCache()
		})
	}
}

// CleanupTestRemoveFolders removes the folders that are listed
func CleanupTestRemoveFolders(t testing.TB, root string, fl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Folder{}, "root = ? and path in (?)", root, fl).Error)
		})
	}
}

// CleanupTestRemoveLenses removes the Lens that are listed (by LensSlug)
func CleanupTestRemoveLenses(t testing.TB, ls ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Lens{}, "lens_slug in (?)", ls).Error)
		})
	}
}

// CleanupTestRemoveCameras removes the cameras that are listed (by CameraSlug)
func CleanupTestRemoveCameras(t testing.TB, cs ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Camera{}, "camera_slug in (?)", cs).Error)
		})
	}
}

// CleanupTestRemoveCells removes the cells that are listed (by CellName)
func CleanupTestRemoveCells(t testing.TB, cl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Cell{}, "cell_name in (?)", cl).Error)
		})
	}
}

// CleanupTestRemovePlaces removes the places that are listed (by PlaceLabel)
func CleanupTestRemovePlaces(t testing.TB, pl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Place{}, "place_label in (?)", pl).Error)
		})
	}
}

// CleanupTestRemoveKeywords removes any Keyword listed, and any PhotoKeywords associated.
func CleanupTestRemoveKeywords(t testing.TB, keywords ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "keyword_id in (select id from keywords where keyword in (?))", keywords).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Keyword{}, "keyword in (?)", keywords).Error)
			entity.FlushKeywordCache()
		})
	}
}

// CleanupTestRemoveLabels removes any Label listed by LabelSlug, and the Category and any PhotoLabels associated.
func CleanupTestRemoveLabels(t testing.TB, labels ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Category{}, "label_id in (select id from labels where label_slug in (?))", labels).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "label_id in (select id from labels where label_slug in (?))", labels).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Label{}, "label_slug in (?)", labels).Error)
			entity.FlushLabelCache()
		})
	}
}

// CleanupTestRemovePhotoLabels removes the photo labels that are listed by []{PhotoID, LabelID}
func CleanupTestRemovePhotoLabels(t testing.TB, pl ...[]uint) {
	t.Helper()
	t.Cleanup(func() {
		db := entity.UnscopedDb().Where("1 = 0") // get the chain ready, as everything else is an OR statement
		for _, p := range pl {
			db.Or("photo_id = ? and label_id = ?", p[0], p[1])
		}
		require.NoError(t, db.Delete(&entity.PhotoLabel{}).Error)
		entity.FlushPhotoLabelCache()
	})
}

// CleanupTestRemovePhotoKeywords removes the photo keywords that are listed by []{PhotoID, KeywordID}
func CleanupTestRemovePhotoKeywords(t testing.TB, pl ...[]uint) {
	t.Helper()
	t.Cleanup(func() {
		db := entity.UnscopedDb().Where("1 = 0") // get the chain ready, as everything else is an OR statement
		for _, p := range pl {
			db.Or("photo_id = ? and keyword_id = ?", p[0], p[1])
		}
		require.NoError(t, db.Delete(&entity.PhotoKeyword{}).Error)
		entity.FlushPhotoKeywordCache()
	})
}

// CleanupTestRemoveDetails removes the photo details record for the photofixtures that are named
func CleanupTestRemoveDetails(t testing.TB, pl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			photoIDs := []uint{}
			for _, p := range pl {
				photoIDs = append(photoIDs, entity.PhotoFixtures.Get(p).ID)
			}
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id in (?)", photoIDs).Error)
		})
	}
}

// PreTestRemoveFileByHash removes everything associated with the files identified by hash.
// This must be able to be executed as it's removing items that break other tests.
func PreTestRemoveFileByHash(t testing.TB, hashes ...string) {
	t.Helper()
	var files []entity.File
	require.NoError(t, entity.UnscopedDb().Select("file_uid, photo_id, photo_uid").Where("file_hash in (?)", hashes).Find(&files).Error)
	var fileUIDs []string
	var photoIDs []uint
	var photoUIDs []string
	for _, f := range files {
		fileUIDs = append(fileUIDs, f.FileUID)
		photoIDs = append(photoIDs, f.PhotoID)
		photoUIDs = append(photoUIDs, f.PhotoUID)
	}
	require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "photo_uid in (?)", photoUIDs).Error)
	require.NoError(t, entity.UnscopedDb().Delete(&entity.Marker{}, "file_uid in (?)", fileUIDs).Error)
	require.NoError(t, entity.UnscopedDb().Delete(&entity.File{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, entity.UnscopedDb().Delete(&entity.Photo{}, "id in (?)", photoIDs).Error)
	entity.FlushAlbumCache()
	entity.FlushKeywordCache()
	entity.FlushPhotoKeywordCache()
	entity.FlushLabelCache()
	entity.FlushPhotoLabelCache()
}

// CleanupTestSaveFaces saves the face fixtures that are named
func CleanupTestSaveFaces(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		faces := []entity.Face{}
		for _, fn := range names {
			faces = append(faces, entity.FaceFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&faces).Error)
	})
}

// CleanupTestSaveMarkers saves the marker fixtures that are named
func CleanupTestSaveMarkers(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		markers := []entity.Marker{}
		for _, fn := range names {
			markers = append(markers, entity.MarkerFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&markers).Error)
	})
}

// CleanupTestSaveSubjects saves the subject fixtures that are named
func CleanupTestSaveSubjects(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		subjects := []entity.Subject{}
		for _, fn := range names {
			subjects = append(subjects, entity.SubjectFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&subjects).Error)
	})
}

// CleanupTestSavePhotos saves the photo fixtures that are named
func CleanupTestSavePhotos(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		photos := []entity.Photo{}
		for _, fn := range names {
			photos = append(photos, entity.PhotoFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&photos).Error)
	})
}

// CleanupTestSavePlaces saves the place fixtures that are named
func CleanupTestSavePlaces(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		places := []entity.Place{}
		for _, fn := range names {
			if fn != "zz" {
				places = append(places, entity.PlaceFixtures.Get(fn))
			} else {
				place := entity.UnknownPlace
				place.PhotoCount = -1
				places = append(places, place)
			}
		}
		require.NoError(t, entity.UnscopedDb().Save(&places).Error)
	})
}

// CleanupTestSaveFiles saves the file fixtures that are named
func CleanupTestSaveFiles(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		photoIDs := []uint{}
		files := []entity.File{}
		for _, fn := range names {
			files = append(files, entity.FileFixtures.Get(fn))
			photoIDs = append(photoIDs, entity.FileFixtures.Get(fn).PhotoID)
		}
		require.NoError(t, entity.UnscopedDb().Save(&files).Error)
		entity.RegenerateIndexForPhotoIDs(photoIDs)
	})
}

// CleanupTestSaveAlbums saves the album fixtures that are named
func CleanupTestSaveAlbums(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		albums := []entity.Album{}
		for _, fn := range names {
			albums = append(albums, entity.AlbumFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(albums).Error)
		entity.FlushAlbumCache()
	})
}

// CleanupTestSaveFolders saves the folder fixtures that are named
func CleanupTestSaveFolders(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		folders := []entity.Folder{}
		for _, fn := range names {
			folders = append(folders, entity.FolderFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(folders).Error)
	})
}

// CleanupTestSaveLabels saves the label fixtures that are named
func CleanupTestSaveLabels(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		labels := []entity.Label{}
		for _, fn := range names {
			labels = append(labels, entity.LabelFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(labels).Error)
		entity.FlushLabelCache()
	})
}

// CleanupTestSavePhotoAlbums saves the photo album fixtures that are named, MUST match an existing PhotoAlbumFixtures record!
func CleanupTestSavePhotoAlbums(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pas := []entity.PhotoAlbum{}
		for _, fn := range names {
			pas = append(pas, entity.PhotoAlbumFixtures.Get(fn, "", ""))
		}
		require.NoError(t, entity.UnscopedDb().Save(&pas).Error)
	})
}

// CleanupTestSavePhotoLabels saves all the photo labels based on the photo fixtures that are named
func CleanupTestSavePhotoLabels(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pls := []entity.PhotoLabel{}
		for _, fn := range names {
			photo := entity.PhotoFixtures.Get(fn)
			for _, pl := range photo.Labels {
				pl.PhotoID, pl.Photo, pl.Label = photo.ID, nil, nil
				pls = append(pls, pl)
			}
		}
		require.NoError(t, entity.UnscopedDb().Save(&pls).Error)
		entity.FlushPhotoLabelCache()
	})
}

// CleanupTestSaveCameras saves the camera fixtures that are named
func CleanupTestSaveCameras(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		cameras := []entity.Camera{}
		for _, fn := range names {
			cameras = append(cameras, entity.CameraFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&cameras).Error)
		entity.FlushCameraCache()
	})
}

// CleanupTestSaveLenses saves the lens fixtures that are named
func CleanupTestSaveLenses(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		lenses := []entity.Lens{}
		for _, fn := range names {
			lenses = append(lenses, entity.LensFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(lenses).Error)
		entity.FlushLensCache()
	})
}

// CleanupTestSaveCells saves the Cell fixtures that are named
func CleanupTestSaveCells(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		cells := []entity.Cell{}
		for _, fn := range names {
			cells = append(cells, entity.CellFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(cells).Error)
	})
}

// CleanupTestSaveDetails saves the detail fixtures that are named
func CleanupTestSaveDetails(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		details := []entity.Details{}
		for _, fn := range names {
			// Can't use DetailsFixtures.Get as it resets the PhotoID and we don't know it.
			if result, ok := entity.DetailsFixtures[fn]; ok {
				details = append(details, result)
			}
		}
		require.NoError(t, entity.UnscopedDb().Save(details).Error)
	})

}

// CleanupTestSaveUsers saves the user fixtures that are named
func CleanupTestSaveUsers(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		users := []entity.User{}
		for _, fn := range names {
			if fn != "admin" {
				user := entity.UserFixtures.Get(fn)
				user.GenerateTokens(false)
				users = append(users, user)
			} else {
				user := entity.Admin
				user.GenerateTokens(false)
				users = append(users, user)
			}
		}
		require.NoError(t, entity.UnscopedDb().Save(users).Error)
	})
}

// CleanupTestSaveClients saves the client fixtures that are named
func CleanupTestSaveClients(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		clients := []entity.Client{}
		for _, fn := range names {
			clients = append(clients, entity.ClientFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(clients).Error)
		entity.FlushClientCache()
	})
}

// CleanupTestSaveLinks saves the link fixtures that are named
func CleanupTestSaveLinks(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		links := []entity.Link{}
		for _, fn := range names {
			links = append(links, entity.LinkFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&links).Error)
	})
}

// CleanupTestSaveSessions saves the session fixtures that are named
func CleanupTestSaveSessions(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		sessions := []entity.Session{}
		for _, fn := range names {
			sessions = append(sessions, entity.SessionFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&sessions).Error)
		entity.FlushSessionCache()
	})
}

// CleanupTestSavePasswords saves the password fixtures that are named
func CleanupTestSavePasswords(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pwds := []entity.Password{}
		for _, fn := range names {
			pwds = append(pwds, entity.PasswordFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&pwds).Error)
	})
}

// CleanupTestSavePhotoKeywords saves the PhotoKeyword fixtures that are named
func CleanupTestSavePhotoKeywords(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pks := []entity.PhotoKeyword{}
		for _, fn := range names {
			pks = append(pks, entity.PhotoKeywordFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&pks).Error)
	})
}

// CleanupTestSavePasscodes saves the Passcode fixtures that are named
func CleanupTestSavePasscodes(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pcs := []entity.Passcode{}
		for _, fn := range names {
			pcs = append(pcs, entity.PasscodeFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&pcs).Error)
	})
}

// CleanupTestSaveFileShares saves the FileShare fixtures that are named
func CleanupTestSaveFileShares(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pcs := []entity.FileShare{}
		for _, fn := range names {
			pcs = append(pcs, entity.FileShareFixtures.Get(fn, 0, 0, ""))
		}
		require.NoError(t, entity.UnscopedDb().Save(&pcs).Error)
	})
}

// CleanupTestResetPhotoCounts resets fixtures that are impacted by counts.
func CleanupTestResetPhotoCounts(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		entity.WaitForAsyncJobsTimeout(15 * time.Second)
		// All label fixtures as at 2026-12-10 have their count reset.
		labels := []entity.Label{}
		for fn := range entity.LabelFixtures {
			labels = append(labels, entity.LabelFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&labels).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Where("id = 1").Updates(entity.Values{"photo_count": -1}).Error)
		entity.FlushLabelCache()

		// All place fixtures as at 2026-12-10 have their count reset.
		places := []entity.Place{}
		for fn := range entity.PlaceFixtures {
			places = append(places, entity.PlaceFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&places).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Place{}).Where("id = ?", "zz").Updates(entity.Values{"photo_count": -1}).Error)

		sl := []string{"actress-1", "actor-1", "jane-doe", "joe-biden"}
		subjects := []entity.Subject{}
		for _, sn := range sl {
			subjects = append(subjects, entity.SubjectFixtures.Get(sn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&subjects).Error)
	})
}

// CleanupTestResetThumbnails resets resets fixtures that are impacted by covers.
func CleanupTestResetThumbnails(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		entity.WaitForAsyncJobsTimeout(15 * time.Second)
		mutex.Index.Lock()
		defer mutex.Index.Unlock()
		al := []string{"holiday-2030", "berlin-2019", "april-1990", "&ilikefood", "i-love-%-dog", "%gold", "sale%", "pets&dogs", "light&", "'family", "father's-day", "ice-cream'", "*forrest", "my*kids", "yoga***", "|banana", "blue|", "345-shirt", "color-555-blue", "route-66", "red|green", "november-2015"}
		albums := []entity.Album{}
		for _, an := range al {
			albums = append(albums, entity.AlbumFixtures.Get(an))
		}
		require.NoError(t, entity.UnscopedDb().Save(&albums).Error)
		entity.FlushAlbumCache()

		ll := []string{"landscape", "flower", "cake", "cow", "batchdelete", "updatePhotoLabel", "likeLabel", "%tennis", "chem%stry", "cell%", "&friendship", "construction&failure", "goal&", "'activity", "funera'l", "technology'", "*tea", "soup*menu", "proposal*", "|college", "potato|couch", "mall|", "2020-world", "sport-2021-event", "oven-3000", "\"king", "town\"ship", "ladder\""}
		labels := []entity.Label{}
		for _, ln := range ll {
			labels = append(labels, entity.LabelFixtures.Get(ln))
		}
		require.NoError(t, entity.UnscopedDb().Save(&labels).Error)
		entity.FlushLabelCache()

		sl := []string{"actress-1", "actor-1", "john-doe"}
		subjects := []entity.Subject{}
		for _, sn := range sl {
			subjects = append(subjects, entity.SubjectFixtures.Get(sn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&subjects).Error)
	})
}

// CleanupTestResetPhotoThumbCounts resets fixtures that are impacted by counts and covers.
func CleanupTestResetPhotoThumbCounts(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		entity.WaitForAsyncJobsTimeout(15 * time.Second)
		mutex.Index.Lock()
		defer mutex.Index.Unlock()
		al := []string{"holiday-2030", "berlin-2019", "april-1990", "&ilikefood", "i-love-%-dog", "%gold", "sale%", "pets&dogs", "light&", "'family", "father's-day", "ice-cream'", "*forrest", "my*kids", "yoga***", "|banana", "blue|", "345-shirt", "color-555-blue", "route-66", "red|green"}
		albums := []entity.Album{}
		for _, an := range al {
			albums = append(albums, entity.AlbumFixtures.Get(an))
		}
		require.NoError(t, entity.UnscopedDb().Save(&albums).Error)
		entity.FlushAlbumCache()

		// All label fixtures as at 2026-12-10 have their count reset.
		labels := []entity.Label{}
		for fn := range entity.LabelFixtures {
			labels = append(labels, entity.LabelFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&labels).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Where("id = 1").Updates(entity.Values{"photo_count": -1}).Error)
		entity.FlushLabelCache()

		// All place fixtures as at 2026-12-10 have their count reset.
		places := []entity.Place{}
		for fn := range entity.PlaceFixtures {
			places = append(places, entity.PlaceFixtures.Get(fn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&places).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Place{}).Where("id = ?", "zz").Updates(entity.Values{"photo_count": -1}).Error)

		sl := []string{"actress-1", "actor-1", "jane-doe", "joe-biden", "john-doe"}
		subjects := []entity.Subject{}
		for _, sn := range sl {
			subjects = append(subjects, entity.SubjectFixtures.Get(sn))
		}
		require.NoError(t, entity.UnscopedDb().Save(&subjects).Error)
	})
}

// CleanupTestUsersClearLoginAt resets the LoginAt for the listed ID's to nil
func CleanupTestUsersClearLoginAt(t testing.TB, idList ...uint) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Model(&entity.User{}).Where("id in (?)", idList).UpdateColumn("login_at", nil).Error)
	})
}
