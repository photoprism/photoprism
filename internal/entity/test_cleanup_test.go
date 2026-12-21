package entity

// This file is the secondary version of the cleanup routines for entity.
// The primary file is in internal/testextras/testentity/test_cleanup.go which has the same cleanups, but all as Public functions.
// If you need to make changes, then ensure that they are made to this file, and the one in internal/testextras/testentity/test_cleanup.go
//
// Cloning back from internal/testextras/testentity/test_cleanup.go requires this comment and above to be kept and:
// (Single quotes below are not included in the replacement, but indicate the search and replacement strings)
// refactor  'package testentity' to 'package entity'
// replace 'entity.' with '' (nothing)
// remove the "github.com/photoprism/photoprism/internal/entity" import
// replace 'CleanupTest' with 'cleanupTest'

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/mutex"
)

// cleanupTestRemoveNewAlbumRecords attempts to remove all new Album's and associated records.
func cleanupTestRemoveNewAlbumRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var albumId uint
		require.NoError(t, UnscopedDb().Model(&Album{}).Select("max(id)").Scan(&albumId).Error)

		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "album_uid in (select album_uid from albums where id > ?)", albumId).Error)
			require.NoError(t, UnscopedDb().Delete(&Album{}, "id > ?", albumId).Error)
			FlushAlbumCache()
		})
	}
}

// cleanupTestRemoveNewDetailsRecords removes and Detail that is not in the fixtures.
func cleanupTestRemoveNewDetailsRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			uintIDs := []uint{}
			for _, fd := range DetailsFixtures {
				uintIDs = append(uintIDs, fd.PhotoID)
			}
			require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id not in (?)", uintIDs).Error)
		})
	}
}

// cleanupTestRemoveNewDuplicateRecords removes all duplicate records, as there isn't a fixture.
func cleanupTestRemoveNewDuplicateRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Duplicate{}, "file_name is not null").Error)
		})
	}
}

// cleanupTestRemoveNewCellRecords removes any Cell that is not in the fixtures.
func cleanupTestRemoveNewCellRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			stringIDs := []string{"zz"}
			for _, fd := range CellFixtures {
				stringIDs = append(stringIDs, fd.ID)
			}
			require.NoError(t, UnscopedDb().Delete(&Cell{}, "id not in (?)", stringIDs).Error)
		})
	}
}

// cleanupTestRemoveNewPlaceRecords removes any Place that is not in the fixtures.
func cleanupTestRemoveNewPlaceRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			stringIDs := []string{"zz"}
			for _, fd := range PlaceFixtures {
				stringIDs = append(stringIDs, fd.ID)
			}
			require.NoError(t, UnscopedDb().Delete(&Place{}, "id not in (?)", stringIDs).Error)
		})
	}
}

// cleanupTestRemoveNewKeywordRecords attempts to remove all new Keyword's and associated records.
func cleanupTestRemoveNewKeywordRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var keywordId uint
		require.NoError(t, UnscopedDb().Model(&Keyword{}).Select("max(id)").Scan(&keywordId).Error)

		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "keyword_id > ?", keywordId).Error)
			require.NoError(t, UnscopedDb().Delete(&Keyword{}, "id > ?", keywordId).Error)
			FlushKeywordCache()
			FlushPhotoKeywordCache()
		})
	}
}

// cleanupTestRemoveNewPhotoKeywordRecords attempts to remove all PhotoKeywords that are not in the fixtures.
func cleanupTestRemoveNewPhotoKeywordRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			q := UnscopedDb().Model(&PhotoKeyword{})
			for _, kwf := range PhotoKeywordFixtures {
				q.Not("photo_id = ? and keyword_id = ?", kwf.PhotoID, kwf.KeywordID)
			}
			require.NoError(t, q.Delete(&PhotoKeyword{}).Error)
		})
	}
}

// cleanupTestRemoveNewSubjectRecords removes all new Subject's that are not a fixture record.
func cleanupTestRemoveNewSubjectRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		startTime := time.Now().Truncate(time.Second)
		t.Cleanup(func() {
			sl := []string{"dangling-subject", "jane-doe", "actress-a", "actor-a", "john-doe", "joe-biden"}
			require.NoError(t, UnscopedDb().Delete(&Subject{}, "created_at >= ? AND subj_slug NOT IN (?)", startTime, sl).Error)
		})
	}
}

// cleanupTestRemoveNewPhotoRecords attempts to remove all new Photo's and associated records.
func cleanupTestRemoveNewPhotoRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var photoId uint
		require.NoError(t, UnscopedDb().Model(&Photo{}).Select("max(id)").Scan(&photoId).Error)

		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "photo_id > ?", photoId).Error)
			require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "photo_id > ?", photoId).Error)
			require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "photo_uid in (select photo_uid from photos where id > ?)", photoId).Error)
			require.NoError(t, UnscopedDb().Delete(&Marker{}, "file_uid in (select file_uid from files where photo_id > ?)", photoId).Error)
			require.NoError(t, UnscopedDb().Delete(&File{}, "photo_id > ?", photoId).Error)
			require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id > ?", photoId).Error)
			require.NoError(t, UnscopedDb().Delete(&Photo{}, "id > ?", photoId).Error)
			FlushAlbumCache()
			FlushKeywordCache()
			FlushPhotoKeywordCache()
			FlushLabelCache()
			FlushPhotoLabelCache()
		})
	}
}

// cleanupTestRemoveNewLabelRecords attempts to remove all new Label's and associated records.
func cleanupTestRemoveNewLabelRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var labelId uint
		require.NoError(t, UnscopedDb().Model(&Label{}).Select("max(id)").Scan(&labelId).Error)

		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "label_id > ?", labelId).Error)
			require.NoError(t, UnscopedDb().Delete(&Category{}, "label_id > ?", labelId).Error)
			require.NoError(t, UnscopedDb().Delete(&Label{}, "id > ?", labelId).Error)
			FlushLabelCache()
			FlushPhotoLabelCache()
		})
	}
}

// cleanupTestRemoveNewLensRecords attempts to remove all new Lens's and associated records.
func cleanupTestRemoveNewLensRecords(t testing.TB) {
	if allowRemoveNew {
		t.Helper()
		var lensId uint
		require.NoError(t, UnscopedDb().Model(&Lens{}).Select("max(id)").Scan(&lensId).Error)

		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Lens{}, "id > ?", lensId).Error)
			FlushLensCache()
		})
	}
}

// cleanupTestRemoveAlbums removes the albums that are listed by AlbumSlug
func cleanupTestRemoveAlbums(t testing.TB, al ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "album_uid in (select album_uid from albums where album_slug in (?))", al).Error)
			require.NoError(t, UnscopedDb().Delete(&Album{}, "album_slug in (?)", al).Error)
			FlushAlbumCache()
		})
	}
}

// cleanupTestRemoveCountries removes the countries that are listed
func cleanupTestRemoveCountries(t testing.TB, cl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Country{}, "id in (?)", cl).Error)
			FlushCountryCache()
		})
	}
}

// cleanupTestRemoveFolders removes the folders that are listed
func cleanupTestRemoveFolders(t testing.TB, root string, fl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Folder{}, "root = ? and path in (?)", root, fl).Error)
		})
	}
}

// cleanupTestRemoveLenses removes the Lens that are listed (by LensSlug)
func cleanupTestRemoveLenses(t testing.TB, ls ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Lens{}, "lens_slug in (?)", ls).Error)
		})
	}
}

// cleanupTestRemoveCameras removes the cameras that are listed (by CameraSlug)
func cleanupTestRemoveCameras(t testing.TB, cs ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Camera{}, "camera_slug in (?)", cs).Error)
		})
	}
}

// cleanupTestRemoveCells removes the cells that are listed (by CellName)
func cleanupTestRemoveCells(t testing.TB, cl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Cell{}, "cell_name in (?)", cl).Error)
		})
	}
}

// cleanupTestRemovePlaces removes the places that are listed (by PlaceLabel)
func cleanupTestRemovePlaces(t testing.TB, pl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Place{}, "place_label in (?)", pl).Error)
		})
	}
}

// cleanupTestRemoveKeywords removes any Keyword listed, and any PhotoKeywords associated.
func cleanupTestRemoveKeywords(t testing.TB, keywords ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "keyword_id in (select id from keywords where keyword in (?))", keywords).Error)
			require.NoError(t, UnscopedDb().Delete(&Keyword{}, "keyword in (?)", keywords).Error)
			FlushKeywordCache()
		})
	}
}

// cleanupTestRemoveLabels removes any Label listed by LabelSlug, and the Category and any PhotoLabels associated.
func cleanupTestRemoveLabels(t testing.TB, labels ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(&Category{}, "label_id in (select id from labels where label_slug in (?))", labels).Error)
			require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "label_id in (select id from labels where label_slug in (?))", labels).Error)
			require.NoError(t, UnscopedDb().Delete(&Label{}, "label_slug in (?)", labels).Error)
			FlushLabelCache()
		})
	}
}

// cleanupTestRemovePhotoLabels removes the photo labels that are listed by []{PhotoID, LabelID}
func cleanupTestRemovePhotoLabels(t testing.TB, pl ...[]uint) {
	t.Helper()
	t.Cleanup(func() {
		db := UnscopedDb().Where("1 = 0") // get the chain ready, as everything else is an OR statement
		for _, p := range pl {
			db.Or("photo_id = ? and label_id = ?", p[0], p[1])
		}
		require.NoError(t, db.Delete(&PhotoLabel{}).Error)
		FlushPhotoLabelCache()
	})
}

// cleanupTestRemovePhotoKeywords removes the photo keywords that are listed by []{PhotoID, KeywordID}
func cleanupTestRemovePhotoKeywords(t testing.TB, pl ...[]uint) {
	t.Helper()
	t.Cleanup(func() {
		db := UnscopedDb().Where("1 = 0") // get the chain ready, as everything else is an OR statement
		for _, p := range pl {
			db.Or("photo_id = ? and keyword_id = ?", p[0], p[1])
		}
		require.NoError(t, db.Delete(&PhotoKeyword{}).Error)
		FlushPhotoKeywordCache()
	})
}

// cleanupTestRemoveDetails removes the photo details record for the photofixtures that are named
func cleanupTestRemoveDetails(t testing.TB, pl ...string) {
	if allowRemoveNew {
		t.Helper()
		t.Cleanup(func() {
			photoIDs := []uint{}
			for _, p := range pl {
				photoIDs = append(photoIDs, PhotoFixtures.Get(p).ID)
			}
			require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id in (?)", photoIDs).Error)
		})
	}
}

// PreTestRemoveFileByHash removes everything associated with the files identified by hash.
// This must be able to be executed as it's removing items that break other tests.
func PreTestRemoveFileByHash(t testing.TB, hashes ...string) {
	t.Helper()
	var files []File
	require.NoError(t, UnscopedDb().Select("file_uid, photo_id, photo_uid").Where("file_hash in (?)", hashes).Find(&files).Error)
	var fileUIDs []string
	var photoIDs []uint
	var photoUIDs []string
	for _, f := range files {
		fileUIDs = append(fileUIDs, f.FileUID)
		photoIDs = append(photoIDs, f.PhotoID)
		photoUIDs = append(photoUIDs, f.PhotoUID)
	}
	require.NoError(t, UnscopedDb().Delete(&PhotoKeyword{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, UnscopedDb().Delete(&PhotoLabel{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "photo_uid in (?)", photoUIDs).Error)
	require.NoError(t, UnscopedDb().Delete(&Marker{}, "file_uid in (?)", fileUIDs).Error)
	require.NoError(t, UnscopedDb().Delete(&File{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, UnscopedDb().Delete(&Details{}, "photo_id in (?)", photoIDs).Error)
	require.NoError(t, UnscopedDb().Delete(&Photo{}, "id in (?)", photoIDs).Error)
	FlushAlbumCache()
	FlushKeywordCache()
	FlushPhotoKeywordCache()
	FlushLabelCache()
	FlushPhotoLabelCache()
}

// cleanupTestSaveFaces saves the face fixtures that are named
func cleanupTestSaveFaces(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		faces := []Face{}
		for _, fn := range names {
			faces = append(faces, FaceFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&faces).Error)
	})
}

// cleanupTestSaveMarkers saves the marker fixtures that are named
func cleanupTestSaveMarkers(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		markers := []Marker{}
		for _, fn := range names {
			markers = append(markers, MarkerFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&markers).Error)
	})
}

// cleanupTestSaveSubjects saves the subject fixtures that are named
func cleanupTestSaveSubjects(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		subjects := []Subject{}
		for _, fn := range names {
			subjects = append(subjects, SubjectFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&subjects).Error)
	})
}

// cleanupTestSavePhotos saves the photo fixtures that are named
func cleanupTestSavePhotos(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		photos := []Photo{}
		for _, fn := range names {
			photos = append(photos, PhotoFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&photos).Error)
	})
}

// cleanupTestSavePlaces saves the place fixtures that are named
func cleanupTestSavePlaces(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		places := []Place{}
		for _, fn := range names {
			if fn != "zz" {
				places = append(places, PlaceFixtures.Get(fn))
			} else {
				place := UnknownPlace
				place.PhotoCount = -1
				places = append(places, place)
			}
		}
		require.NoError(t, UnscopedDb().Save(&places).Error)
	})
}

// cleanupTestSaveFiles saves the file fixtures that are named
func cleanupTestSaveFiles(t testing.TB, names ...string) {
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

// cleanupTestSaveAlbums saves the album fixtures that are named
func cleanupTestSaveAlbums(t testing.TB, names ...string) {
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

// cleanupTestSaveFolders saves the folder fixtures that are named
func cleanupTestSaveFolders(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		folders := []Folder{}
		for _, fn := range names {
			folders = append(folders, FolderFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(folders).Error)
	})
}

// cleanupTestSaveLabels saves the label fixtures that are named
func cleanupTestSaveLabels(t testing.TB, names ...string) {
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

// cleanupTestSavePhotoAlbums saves the photo album fixtures that are named, MUST match an existing PhotoAlbumFixtures record!
func cleanupTestSavePhotoAlbums(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pas := []PhotoAlbum{}
		for _, fn := range names {
			pas = append(pas, PhotoAlbumFixtures.Get(fn, "", ""))
		}
		require.NoError(t, UnscopedDb().Save(&pas).Error)
	})
}

// cleanupTestSavePhotoLabels saves all the photo labels based on the photo fixtures that are named
func cleanupTestSavePhotoLabels(t testing.TB, names ...string) {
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

// cleanupTestSaveCameras saves the camera fixtures that are named
func cleanupTestSaveCameras(t testing.TB, names ...string) {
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

// cleanupTestSaveLenses saves the lens fixtures that are named
func cleanupTestSaveLenses(t testing.TB, names ...string) {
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

// cleanupTestSaveCells saves the Cell fixtures that are named
func cleanupTestSaveCells(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		cells := []Cell{}
		for _, fn := range names {
			cells = append(cells, CellFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(cells).Error)
	})
}

// cleanupTestSaveDetails saves the detail fixtures that are named
func cleanupTestSaveDetails(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		details := []Details{}
		for _, fn := range names {
			// Can't use DetailsFixtures.Get as it resets the PhotoID and we don't know it.
			if result, ok := DetailsFixtures[fn]; ok {
				details = append(details, result)
			}
		}
		require.NoError(t, UnscopedDb().Save(details).Error)
	})

}

// cleanupTestSaveUsers saves the user fixtures that are named
func cleanupTestSaveUsers(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		users := []User{}
		for _, fn := range names {
			if fn != "admin" {
				user := UserFixtures.Get(fn)
				user.GenerateTokens(false)
				users = append(users, user)
			} else {
				user := Admin
				user.GenerateTokens(false)
				users = append(users, user)
			}
		}
		require.NoError(t, UnscopedDb().Save(users).Error)
	})
}

// cleanupTestSaveClients saves the client fixtures that are named
func cleanupTestSaveClients(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		clients := []Client{}
		for _, fn := range names {
			clients = append(clients, ClientFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(clients).Error)
		FlushClientCache()
	})
}

// cleanupTestSaveLinks saves the link fixtures that are named
func cleanupTestSaveLinks(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		links := []Link{}
		for _, fn := range names {
			links = append(links, LinkFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&links).Error)
	})
}

// cleanupTestSaveSessions saves the session fixtures that are named
func cleanupTestSaveSessions(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		sessions := []Session{}
		for _, fn := range names {
			sessions = append(sessions, SessionFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&sessions).Error)
		FlushSessionCache()
	})
}

// cleanupTestSavePasswords saves the password fixtures that are named
func cleanupTestSavePasswords(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pwds := []Password{}
		for _, fn := range names {
			pwds = append(pwds, PasswordFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&pwds).Error)
	})
}

// cleanupTestSavePhotoKeywords saves the PhotoKeyword fixtures that are named
func cleanupTestSavePhotoKeywords(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pks := []PhotoKeyword{}
		for _, fn := range names {
			pks = append(pks, PhotoKeywordFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&pks).Error)
	})
}

// cleanupTestSavePasscodes saves the Passcode fixtures that are named
func cleanupTestSavePasscodes(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pcs := []Passcode{}
		for _, fn := range names {
			pcs = append(pcs, PasscodeFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&pcs).Error)
	})
}

// cleanupTestSaveFileShares saves the FileShare fixtures that are named
func cleanupTestSaveFileShares(t testing.TB, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		pcs := []FileShare{}
		for _, fn := range names {
			pcs = append(pcs, FileShareFixtures.Get(fn, 0, 0, ""))
		}
		require.NoError(t, UnscopedDb().Save(&pcs).Error)
	})
}

// cleanupTestResetPhotoCounts resets fixtures that are impacted by counts.
func cleanupTestResetPhotoCounts(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		WaitForAsyncJobsTimeout(15 * time.Second)
		// All label fixtures as at 2026-12-10 have their count reset.
		labels := []Label{}
		for fn := range LabelFixtures {
			labels = append(labels, LabelFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&labels).Error)
		require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = 1").Updates(Values{"photo_count": -1}).Error)
		FlushLabelCache()

		// All place fixtures as at 2026-12-10 have their count reset.
		places := []Place{}
		for fn := range PlaceFixtures {
			places = append(places, PlaceFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&places).Error)
		require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", "zz").Updates(Values{"photo_count": -1}).Error)

		sl := []string{"actress-1", "actor-1", "jane-doe", "joe-biden"}
		subjects := []Subject{}
		for _, sn := range sl {
			subjects = append(subjects, SubjectFixtures.Get(sn))
		}
		require.NoError(t, UnscopedDb().Save(&subjects).Error)
	})
}

// cleanupTestResetThumbnails resets resets fixtures that are impacted by covers.
func cleanupTestResetThumbnails(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		WaitForAsyncJobsTimeout(15 * time.Second)
		mutex.Index.Lock()
		defer mutex.Index.Unlock()
		al := []string{"holiday-2030", "berlin-2019", "april-1990", "&ilikefood", "i-love-%-dog", "%gold", "sale%", "pets&dogs", "light&", "'family", "father's-day", "ice-cream'", "*forrest", "my*kids", "yoga***", "|banana", "blue|", "345-shirt", "color-555-blue", "route-66", "red|green", "november-2015"}
		albums := []Album{}
		for _, an := range al {
			albums = append(albums, AlbumFixtures.Get(an))
		}
		require.NoError(t, UnscopedDb().Save(&albums).Error)
		FlushAlbumCache()

		ll := []string{"landscape", "flower", "cake", "cow", "batchdelete", "updatePhotoLabel", "likeLabel", "%tennis", "chem%stry", "cell%", "&friendship", "construction&failure", "goal&", "'activity", "funera'l", "technology'", "*tea", "soup*menu", "proposal*", "|college", "potato|couch", "mall|", "2020-world", "sport-2021-event", "oven-3000", "\"king", "town\"ship", "ladder\""}
		labels := []Label{}
		for _, ln := range ll {
			labels = append(labels, LabelFixtures.Get(ln))
		}
		require.NoError(t, UnscopedDb().Save(&labels).Error)
		FlushLabelCache()

		sl := []string{"actress-1", "actor-1", "john-doe"}
		subjects := []Subject{}
		for _, sn := range sl {
			subjects = append(subjects, SubjectFixtures.Get(sn))
		}
		require.NoError(t, UnscopedDb().Save(&subjects).Error)
	})
}

// cleanupTestResetPhotoThumbCounts resets fixtures that are impacted by counts and covers.
func cleanupTestResetPhotoThumbCounts(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		WaitForAsyncJobsTimeout(15 * time.Second)
		mutex.Index.Lock()
		defer mutex.Index.Unlock()
		al := []string{"holiday-2030", "berlin-2019", "april-1990", "&ilikefood", "i-love-%-dog", "%gold", "sale%", "pets&dogs", "light&", "'family", "father's-day", "ice-cream'", "*forrest", "my*kids", "yoga***", "|banana", "blue|", "345-shirt", "color-555-blue", "route-66", "red|green"}
		albums := []Album{}
		for _, an := range al {
			albums = append(albums, AlbumFixtures.Get(an))
		}
		require.NoError(t, UnscopedDb().Save(&albums).Error)
		FlushAlbumCache()

		// All label fixtures as at 2026-12-10 have their count reset.
		labels := []Label{}
		for fn := range LabelFixtures {
			labels = append(labels, LabelFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&labels).Error)
		require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = 1").Updates(Values{"photo_count": -1}).Error)
		FlushLabelCache()

		// All place fixtures as at 2026-12-10 have their count reset.
		places := []Place{}
		for fn := range PlaceFixtures {
			places = append(places, PlaceFixtures.Get(fn))
		}
		require.NoError(t, UnscopedDb().Save(&places).Error)
		require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", "zz").Updates(Values{"photo_count": -1}).Error)

		sl := []string{"actress-1", "actor-1", "jane-doe", "joe-biden", "john-doe"}
		subjects := []Subject{}
		for _, sn := range sl {
			subjects = append(subjects, SubjectFixtures.Get(sn))
		}
		require.NoError(t, UnscopedDb().Save(&subjects).Error)
	})
}

// cleanupTestUsersClearLoginAt resets the LoginAt for the listed ID's to nil
func cleanupTestUsersClearLoginAt(t testing.TB, idList ...uint) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Model(&User{}).Where("id in (?)", idList).UpdateColumn("login_at", nil).Error)
	})
}
