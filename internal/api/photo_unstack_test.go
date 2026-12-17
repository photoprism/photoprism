package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestPhotoUnstack checks file separation and capture-file boundaries.
func TestPhotoUnstack(t *testing.T) {
	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	testentity.CleanupTestRemoveNewKeywordRecords(t)
	t.Cleanup(func() {
		entity.WaitForAsyncJobs()
	})
	t.Run("UnstackXmpSidecarFile", func(t *testing.T) {
		app, router, _ := NewApiTest()
		PhotoUnstack(router)
		r := PerformRequest(app, "POST", "/api/v1/photos/ps6sg6be2lvl0yh7/files/fs6sg6bw45bnlqdw/unstack")
		// Sidecar files can not be unstacked.
		assert.Equal(t, http.StatusBadRequest, r.Code)
		// t.Logf("RESP: %s", r.Body.String())
	})
	t.Run("UnstackBridge3Jpg", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping test in short mode.")
		}

		app, router, c := NewApiTest()
		PhotoUnstack(router)
		folder := "unstackbridge" + rnd.Base36(10)
		dir := filepath.Join(c.OriginalsPath(), folder)
		primaryFolder := folder + "/1990/04"
		secondaryFolder := folder + "/London"
		require.NoError(t, fs.MkdirAll(dir))
		testentity.CleanupTestRemoveLabels(t, "portrait", "water", "architecture", "pier")
		t.Cleanup(func() {
			db := entity.UnscopedDb().Unscoped().Session(&gorm.Session{})
			var photos []entity.Photo
			require.NoError(t, db.Where("photo_path LIKE ?", folder+"/%").Find(&photos).Error)
			var files []entity.File
			require.NoError(t, db.Where("file_name LIKE ?", folder+"/%").Find(&files).Error)
			for _, file := range files {
				require.NoError(t, db.Delete(&entity.Marker{}, "file_uid = ?", file.FileUID).Error)
				require.NoError(t, db.Delete(&entity.FileShare{}, "file_id = ?", file.ID).Error)
				require.NoError(t, db.Delete(&entity.FileSync{}, "file_id = ?", file.ID).Error)
			}
			for _, photo := range photos {
				require.NoError(t, db.Delete(&entity.Details{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoLabel{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoKeyword{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoAlbum{}, "photo_uid = ?", photo.PhotoUID).Error)
			}
			require.NoError(t, db.Delete(&entity.File{}, "file_name LIKE ?", folder+"/%").Error)
			require.NoError(t, db.Delete(&entity.Photo{}, "photo_path LIKE ?", folder+"/%").Error)
			for _, photo := range photos {
				var remaining int64
				require.NoError(t, db.Model(&entity.Details{}).Where("photo_id = ?", photo.ID).Count(&remaining).Error)
				require.Zero(t, remaining)
			}
			require.NoError(t, os.RemoveAll(dir))
		})
		require.NoError(t, fs.MkdirAll(filepath.Join(dir, "1990", "04")))
		require.NoError(t, fs.MkdirAll(filepath.Join(dir, "London")))
		require.NoError(t, fs.Copy("./testdata/face_160x160.jpg", filepath.Join(dir, "1990", "04", "bridge2.jpg"), true))
		require.NoError(t, fs.Copy("./testdata/london_160x160.jpg", filepath.Join(dir, "London", "bridge3.jpg"), true))

		photo := entity.NewUserPhoto(true, "")
		photo.PhotoPath = primaryFolder
		photo.PhotoName = "bridge2"
		require.NoError(t, photo.Create())
		primary := &entity.File{
			FileUID: rnd.GenerateUID(entity.FileUID), PhotoID: photo.ID, PhotoUID: photo.PhotoUID,
			FileName: primaryFolder + "/bridge2.jpg", FileRoot: entity.RootOriginals,
			FilePrimary: true, FileHash: rnd.GenerateUID(entity.FileUID),
		}
		require.NoError(t, primary.Create())
		secondary := &entity.File{
			FileUID: rnd.GenerateUID(entity.FileUID), PhotoID: photo.ID, PhotoUID: photo.PhotoUID,
			FileName: secondaryFolder + "/bridge3.jpg", FileRoot: entity.RootOriginals,
			FileHash: rnd.GenerateUID(entity.FileUID),
		}
		require.NoError(t, secondary.Create())
		assert.NotEqual(t, filepath.Dir(primary.FileName), filepath.Dir(secondary.FileName))

		r := PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+secondary.FileUID+"/unstack")
		assert.Equal(t, http.StatusOK, r.Code)
		var moved, kept entity.File
		require.NoError(t, entity.UnscopedDb().First(&moved, "file_uid = ?", secondary.FileUID).Error)
		require.NoError(t, entity.UnscopedDb().First(&kept, "file_uid = ?", primary.FileUID).Error)
		assert.NotEqual(t, photo.ID, moved.PhotoID)
		assert.Equal(t, photo.ID, kept.PhotoID)
	})
	t.Run("DetailsNotSaved", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping test in short mode.")
		}

		app, router, c := NewApiTest()
		PhotoUnstack(router)
		folder := "unstackdetails" + rnd.Base36(10)
		dir := filepath.Join(c.OriginalsPath(), folder)
		primaryFolder := folder + "/1990/04"
		secondaryFolder := folder + "/London"
		require.NoError(t, fs.MkdirAll(dir))
		testentity.CleanupTestRemoveLabels(t, "portrait", "water", "architecture", "pier")
		t.Cleanup(func() {
			db := entity.UnscopedDb().Unscoped().Session(&gorm.Session{})
			var photos []entity.Photo
			require.NoError(t, db.Where("photo_path LIKE ?", folder+"/%").Find(&photos).Error)
			var files []entity.File
			require.NoError(t, db.Where("file_name LIKE ?", folder+"/%").Find(&files).Error)
			for _, file := range files {
				require.NoError(t, db.Delete(&entity.Marker{}, "file_uid = ?", file.FileUID).Error)
				require.NoError(t, db.Delete(&entity.FileShare{}, "file_id = ?", file.ID).Error)
				require.NoError(t, db.Delete(&entity.FileSync{}, "file_id = ?", file.ID).Error)
			}
			for _, photo := range photos {
				require.NoError(t, db.Delete(&entity.Details{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoLabel{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoKeyword{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoAlbum{}, "photo_uid = ?", photo.PhotoUID).Error)
			}
			require.NoError(t, db.Delete(&entity.File{}, "file_name LIKE ?", folder+"/%").Error)
			require.NoError(t, db.Delete(&entity.Photo{}, "photo_path LIKE ?", folder+"/%").Error)
			for _, photo := range photos {
				var remaining int64
				require.NoError(t, db.Model(&entity.Details{}).Where("photo_id = ?", photo.ID).Count(&remaining).Error)
				require.Zero(t, remaining)
			}
			require.NoError(t, os.RemoveAll(dir))
		})
		require.NoError(t, fs.MkdirAll(filepath.Join(dir, "1990", "04")))
		require.NoError(t, fs.MkdirAll(filepath.Join(dir, "London")))
		require.NoError(t, fs.Copy("./testdata/face_160x160.jpg", filepath.Join(dir, "1990", "04", "bridge2.jpg"), true))
		require.NoError(t, fs.Copy("./testdata/london_160x160.jpg", filepath.Join(dir, "London", "bridge3.jpg"), true))

		photo := entity.NewUserPhoto(true, "")
		photo.PhotoPath = primaryFolder
		photo.PhotoName = "bridge2"
		require.NoError(t, photo.Create())
		primary := &entity.File{
			FileUID: rnd.GenerateUID(entity.FileUID), PhotoID: photo.ID, PhotoUID: photo.PhotoUID,
			FileName: primaryFolder + "/bridge2.jpg", FileRoot: entity.RootOriginals,
			FilePrimary: true, FileHash: rnd.GenerateUID(entity.FileUID),
		}
		require.NoError(t, primary.Create())
		secondary := &entity.File{
			FileUID: rnd.GenerateUID(entity.FileUID), PhotoID: photo.ID, PhotoUID: photo.PhotoUID,
			FileName: secondaryFolder + "/bridge3.jpg", FileRoot: entity.RootOriginals,
			FileHash: rnd.GenerateUID(entity.FileUID),
		}
		require.NoError(t, secondary.Create())
		assert.NotEqual(t, filepath.Dir(primary.FileName), filepath.Dir(secondary.FileName))

		// Photo details cannot be written, which the unstack tolerates like the indexer does.
		failed := 0
		failDetails := func(tx *gorm.DB) {
			if tx.Statement.Table == (entity.Details{}).TableName() {
				failed++
				_ = tx.AddError(errors.New("details write control"))
			}
		}
		require.NoError(t, entity.Db().Callback().Create().Before("gorm:begin_transaction").Register("test:unstack-details", failDetails))
		t.Cleanup(func() { _ = entity.Db().Callback().Create().Remove("test:unstack-details") })
		require.NoError(t, entity.Db().Callback().Update().Before("gorm:begin_transaction").Register("test:unstack-details", failDetails))
		t.Cleanup(func() { _ = entity.Db().Callback().Update().Remove("test:unstack-details") })

		r := PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+secondary.FileUID+"/unstack")
		assert.Positive(t, failed)
		assert.Equal(t, http.StatusOK, r.Code)
		var moved, kept entity.File
		require.NoError(t, entity.UnscopedDb().First(&moved, "file_uid = ?", secondary.FileUID).Error)
		require.NoError(t, entity.UnscopedDb().First(&kept, "file_uid = ?", primary.FileUID).Error)
		assert.NotEqual(t, photo.ID, moved.PhotoID)
		assert.Equal(t, photo.ID, kept.PhotoID)
	})
	t.Run("CaptureFiles", func(t *testing.T) {
		app, router, _ := NewApiTest()
		PhotoUnstack(router)

		photo := entity.PhotoFixtures.Get("Photo04")

		for fileName, originalName := range map[string]string{
			"2022/insta360/VID_20220625_140410_10_008.insv": "",
			"2022/insta360/LRV_20220625_140410_11_008.insv": "",
			"2026/09/20260925_135937_07784009.00001.insv":   "VID_20220625_140410_10_008.insv",
		} {
			file := entity.File{
				FileUID:      rnd.GenerateUID(entity.FileUID),
				PhotoID:      photo.ID,
				PhotoUID:     photo.PhotoUID,
				FileName:     fileName,
				OriginalName: originalName,
				FileRoot:     entity.RootOriginals,
				FileHash:     rnd.GenerateUID(entity.FileUID),
			}
			require.NoError(t, file.Create())
			t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&entity.File{}, "file_uid = ?", file.FileUID).Error })

			r := PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+file.FileUID+"/unstack")
			assert.Equal(t, http.StatusBadRequest, r.Code, fileName)

			var result entity.File
			require.NoError(t, entity.UnscopedDb().First(&result, "file_uid = ?", file.FileUID).Error)
			assert.Equal(t, photo.ID, result.PhotoID, fileName)
		}
	})
	t.Run("LookAlikeFile", func(t *testing.T) {
		app, router, _ := NewApiTest()
		PhotoUnstack(router)

		// A file whose name only resembles a capture file passes the check and is not found on disk.
		photo := entity.PhotoFixtures.Get("Photo04")
		file := entity.File{
			FileUID:  rnd.GenerateUID(entity.FileUID),
			PhotoID:  photo.ID,
			PhotoUID: photo.PhotoUID,
			FileName: "2022/insta360/VID_20220625_140410_10_008.mp4",
			FileRoot: entity.RootOriginals,
			FileHash: rnd.GenerateUID(entity.FileUID),
		}
		require.NoError(t, file.Create())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&file).Error })

		r := PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+file.FileUID+"/unstack")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("CaptureNeighbor", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping test in short mode.")
		}

		// Other files stacked with a capture are unstacked without its lens files, which stay together.
		cases := []struct {
			photoName string
			target    string
			status    int
		}{
			{"VID_20220625_140410_00_008", "VID_20220625_140410_10_008.mp4", 0},
			{"VID_20220625_140410_00_008", "VID_20220625_140410_10_008.insv.jpg", 0},
			{"VID_20220625_140410_00_008", "VID_20220625_140410_00_008.insv", http.StatusBadRequest},
			{"IMG_9999", "VID_20220625_140410_00_008.mp4", 0},
		}

		for _, tc := range cases {
			app, router, conf := NewApiTest()
			PhotoUnstack(router)

			folder := "unstackcapture" + rnd.Base36(6)
			dir := filepath.Join(conf.OriginalsPath(), folder)
			require.NoError(t, fs.MkdirAll(dir))
			t.Cleanup(func() {
				db := entity.UnscopedDb().Unscoped().Session(&gorm.Session{})
				var photos []entity.Photo
				require.NoError(t, db.Where("photo_path = ?", folder).Find(&photos).Error)
				var files []entity.File
				require.NoError(t, db.Where("file_name LIKE ?", folder+"/%").Find(&files).Error)
				for _, file := range files {
					require.NoError(t, db.Delete(&entity.Marker{}, "file_uid = ?", file.FileUID).Error)
					require.NoError(t, db.Delete(&entity.FileShare{}, "file_id = ?", file.ID).Error)
					require.NoError(t, db.Delete(&entity.FileSync{}, "file_id = ?", file.ID).Error)
				}
				for _, photo := range photos {
					require.NoError(t, db.Delete(&entity.Details{}, "photo_id = ?", photo.ID).Error)
					require.NoError(t, db.Delete(&entity.PhotoLabel{}, "photo_id = ?", photo.ID).Error)
					require.NoError(t, db.Delete(&entity.PhotoKeyword{}, "photo_id = ?", photo.ID).Error)
					require.NoError(t, db.Delete(&entity.PhotoAlbum{}, "photo_uid = ?", photo.PhotoUID).Error)
				}
				require.NoError(t, db.Delete(&entity.File{}, "file_name LIKE ?", folder+"/%").Error)
				require.NoError(t, db.Delete(&entity.Photo{}, "photo_path = ?", folder).Error)
				require.NoError(t, os.RemoveAll(dir))
			})

			left, right := "VID_20220625_140410_00_008.insv", "VID_20220625_140410_10_008.insv"
			names := []string{left, right}

			if tc.target != left {
				names = append(names, tc.target)
			}

			for _, name := range names {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name), fs.ModeFile))
			}

			photo := entity.NewUserPhoto(true, "")
			photo.PhotoPath = folder
			photo.PhotoName = tc.photoName
			require.NoError(t, photo.Create())

			newFile := func(name, root string, primary bool) *entity.File {
				f := &entity.File{
					FileUID:     rnd.GenerateUID(entity.FileUID),
					PhotoID:     photo.ID,
					PhotoUID:    photo.PhotoUID,
					FileName:    folder + "/" + name,
					FileRoot:    root,
					FilePrimary: primary,
					FileHash:    rnd.GenerateUID(entity.FileUID),
				}
				require.NoError(t, f.Create())
				return f
			}

			newFile(left+".jpg", entity.RootSidecar, true)
			leftFile := newFile(left, entity.RootOriginals, false)
			rightFile := newFile(right, entity.RootOriginals, false)
			target := leftFile

			if tc.target != left {
				target = newFile(tc.target, entity.RootOriginals, false)
			}

			r := PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+target.FileUID+"/unstack")

			if tc.status != 0 {
				assert.Equal(t, tc.status, r.Code, tc.target)
			} else {
				assert.NotEqual(t, http.StatusBadRequest, r.Code, tc.target)
			}

			for _, lens := range []*entity.File{leftFile, rightFile} {
				var result entity.File
				require.NoError(t, entity.UnscopedDb().First(&result, "file_uid = ?", lens.FileUID).Error)
				assert.Equal(t, photo.ID, result.PhotoID, tc.target)
			}
		}
	})
	t.Run("RelatedEdit", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping test in short mode.")
		}

		app, router, conf := NewApiTest()
		PhotoUnstack(router)

		// Related files with another base name, such as edits, are unstacked together.
		folder := "unstackedit" + rnd.Base36(6)
		dir := filepath.Join(conf.OriginalsPath(), folder)
		require.NoError(t, fs.MkdirAll(dir))
		testentity.CleanupTestRemoveLabels(t, "water", "architecture", "pier")
		t.Cleanup(func() {
			db := entity.UnscopedDb().Unscoped().Session(&gorm.Session{})
			var photos []entity.Photo
			require.NoError(t, db.Where("photo_path = ?", folder).Find(&photos).Error)
			var files []entity.File
			require.NoError(t, db.Where("file_name LIKE ?", folder+"/%").Find(&files).Error)
			for _, file := range files {
				require.NoError(t, db.Delete(&entity.Marker{}, "file_uid = ?", file.FileUID).Error)
				require.NoError(t, db.Delete(&entity.FileShare{}, "file_id = ?", file.ID).Error)
				require.NoError(t, db.Delete(&entity.FileSync{}, "file_id = ?", file.ID).Error)
			}
			for _, photo := range photos {
				require.NoError(t, db.Delete(&entity.Details{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoLabel{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoKeyword{}, "photo_id = ?", photo.ID).Error)
				require.NoError(t, db.Delete(&entity.PhotoAlbum{}, "photo_uid = ?", photo.PhotoUID).Error)
			}
			require.NoError(t, db.Delete(&entity.File{}, "file_name LIKE ?", folder+"/%").Error)
			require.NoError(t, db.Delete(&entity.Photo{}, "photo_path = ?", folder).Error)
			require.NoError(t, os.RemoveAll(dir))
		})
		require.NoError(t, fs.Copy("./testdata/london_160x160.jpg", filepath.Join(dir, "IMG_1234.jpg"), true))
		require.NoError(t, fs.Copy("./testdata/face_160x160.jpg", filepath.Join(dir, "IMG_E1234.jpg"), true))

		photo := entity.NewUserPhoto(true, "")
		photo.PhotoPath = folder
		photo.PhotoName = "other"
		require.NoError(t, photo.Create())

		newFile := func(name, root string, primary bool) *entity.File {
			f := &entity.File{
				FileUID:     rnd.GenerateUID(entity.FileUID),
				PhotoID:     photo.ID,
				PhotoUID:    photo.PhotoUID,
				FileName:    folder + "/" + name,
				FileRoot:    root,
				FilePrimary: primary,
				FileHash:    rnd.GenerateUID(entity.FileUID),
			}
			require.NoError(t, f.Create())
			return f
		}

		newFile("other.jpg", entity.RootSidecar, true)
		target := newFile("IMG_1234.jpg", entity.RootOriginals, false)
		edit := newFile("IMG_E1234.jpg", entity.RootOriginals, false)

		PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+target.FileUID+"/unstack")

		var targetResult, editResult entity.File
		require.NoError(t, entity.UnscopedDb().First(&targetResult, "file_uid = ?", target.FileUID).Error)
		require.NoError(t, entity.UnscopedDb().First(&editResult, "file_uid = ?", edit.FileUID).Error)
		require.NotEqual(t, photo.ID, targetResult.PhotoID)
		assert.Equal(t, targetResult.PhotoID, editResult.PhotoID)
	})
	t.Run("ImportedCapture", func(t *testing.T) {
		app, router, _ := NewApiTest()
		PhotoUnstack(router)

		// Lens files renamed on import are identified by their original names.
		photo := entity.PhotoFixtures.Get("Photo04")
		files := []entity.File{
			{FileName: "2026/09/20260925_135937_07784009.insv", OriginalName: "VID_20220625_140410_00_008.insv"},
			{FileName: "2026/09/20260925_135937_07784009.00001.insv", OriginalName: "VID_20220625_140410_10_008.insv"},
		}

		for i := range files {
			files[i].FileUID = rnd.GenerateUID(entity.FileUID)
			files[i].PhotoID = photo.ID
			files[i].PhotoUID = photo.PhotoUID
			files[i].FileRoot = entity.RootOriginals
			files[i].FileHash = rnd.GenerateUID(entity.FileUID)
			require.NoError(t, files[i].Create())
			uid := files[i].FileUID
			t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&entity.File{}, "file_uid = ?", uid).Error })
		}

		for _, file := range files {
			r := PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+file.FileUID+"/unstack")
			assert.Equal(t, http.StatusBadRequest, r.Code, file.OriginalName)
		}
	})
	t.Run("SingleFileCapture", func(t *testing.T) {
		app, router, _ := NewApiTest()
		PhotoUnstack(router)

		// Photos with lens codes are single-file captures and pass the check.
		photo := entity.PhotoFixtures.Get("Photo04")

		for _, fileName := range []string{
			"2023/insta360/IMG_20231015_101112_00_123.insp",
			"2023/insta360/IMG_20231015_101112_10_124.insp",
		} {
			file := entity.File{
				FileUID:  rnd.GenerateUID(entity.FileUID),
				PhotoID:  photo.ID,
				PhotoUID: photo.PhotoUID,
				FileName: fileName,
				FileRoot: entity.RootOriginals,
				FileHash: rnd.GenerateUID(entity.FileUID),
			}
			require.NoError(t, file.Create())
			uid := file.FileUID
			t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&entity.File{}, "file_uid = ?", uid).Error })

			r := PerformRequest(app, "POST", "/api/v1/photos/"+photo.PhotoUID+"/files/"+file.FileUID+"/unstack")
			assert.Equal(t, http.StatusNotFound, r.Code, fileName)
		}
	})
	t.Run("NotVisibleFile", func(t *testing.T) {
		app, router, conf := NewApiTest()
		PhotoUnstack(router)
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		// CE grants updating pictures only to roles that see the whole library, so the test lets guests
		// update pictures within their shared scope.
		guest := entity.UserFixtures.Pointer("guest")
		role := guest.AclRole()
		acl.RulesMutex.Lock()
		prevPhotos, hadPhotos := acl.Rules[acl.ResourcePhotos][role]
		acl.Rules[acl.ResourcePhotos][role] = acl.Grant{acl.AccessShared: true, acl.AccessOwn: true, acl.ActionView: true, acl.ActionSearch: true, acl.ActionUpdate: true}
		acl.RulesMutex.Unlock()
		t.Cleanup(func() {
			acl.RulesMutex.Lock()
			defer acl.RulesMutex.Unlock()

			if hadPhotos {
				acl.Rules[acl.ResourcePhotos][role] = prevPhotos
			} else {
				delete(acl.Rules[acl.ResourcePhotos], role)
			}
		})

		sess, err := entity.AddClientSession("unstack-guest", conf.SessionMaxAge(), "*", authn.GrantPassword, guest)
		require.NoError(t, err)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(sess) })
		require.False(t, search.PhotoSessionSeesEverything(sess))

		file, err := query.FileByUID("fs6sg6bw45bnlqdw")
		require.NoError(t, err)
		visible, err := search.PhotoVisibleToSession(file.PhotoUID, sess)
		require.NoError(t, err)
		require.False(t, visible)

		// A file of a picture the session may not see is answered like a missing one, and neither is logged above debug.
		hook := captureLog(t)
		hidden := AuthenticatedRequest(app, http.MethodPost, "/api/v1/photos/"+file.PhotoUID+"/files/"+file.FileUID+"/unstack", sess.AuthToken())
		missing := AuthenticatedRequest(app, http.MethodPost, "/api/v1/photos/"+file.PhotoUID+"/files/fs6sg6bw45bnaaaa/unstack", sess.AuthToken())
		assert.Equal(t, http.StatusNotFound, hidden.Code)
		assert.Equal(t, http.StatusNotFound, missing.Code)
		assert.Equal(t, missing.Body.String(), hidden.Body.String())

		for _, e := range hook.AllEntries() {
			if strings.HasPrefix(e.Message, "photo:") {
				assert.Equal(t, logrus.DebugLevel, e.Level, e.Message)
			}
		}

		// A file of a picture the session may see passes the check: the primary file cannot be unstacked.
		own, err := query.FileByUID("fs6sg6bw15bnlqdw")
		require.NoError(t, err)
		require.True(t, own.FilePrimary)
		createdBy := own.Photo.CreatedBy
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", own.PhotoID).UpdateColumn("created_by", guest.UserUID).Error)
		t.Cleanup(func() {
			_ = entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", own.PhotoID).UpdateColumn("created_by", createdBy).Error
		})
		visible, err = search.PhotoVisibleToSession(own.PhotoUID, sess)
		require.NoError(t, err)
		require.True(t, visible)
		r := AuthenticatedRequest(app, http.MethodPost, "/api/v1/photos/"+own.PhotoUID+"/files/"+own.FileUID+"/unstack", sess.AuthToken())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("NotExistingFile", func(t *testing.T) {
		app, router, _ := NewApiTest()
		PhotoUnstack(router)
		hook := captureLog(t)

		// A malformed and an unknown file UID are answered alike and logged at debug level only.
		for _, fileUid := range []string{"xxx", "fs6sg6bw45bnaaaa"} {
			hook.Reset()
			r := PerformRequest(app, "POST", "/api/v1/photos/ps6sg6be2lvl0yh7/files/"+fileUid+"/unstack")
			assert.Equal(t, http.StatusNotFound, r.Code, fileUid)
			require.NotEmpty(t, hook.AllEntries(), fileUid)

			for _, e := range hook.AllEntries() {
				assert.Equal(t, logrus.DebugLevel, e.Level, e.Message)
			}
		}
		// t.Logf("RESP: %s", r.Body.String())
	})
}
