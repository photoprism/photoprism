package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestCancelImport(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CancelImport(router)
		r := PerformRequest(app, "DELETE", "/api/v1/import")

		var resp i18n.Response

		if err := json.Unmarshal(r.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}

		assert.True(t, resp.Success())
		assert.Equal(t, i18n.Msg(i18n.MsgImportCanceled), resp.Message)
		assert.Equal(t, i18n.Msg(i18n.MsgImportCanceled), resp.String())
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, http.StatusOK, resp.Code)
	})
}

func TestStartImport(t *testing.T) {
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("id = ?", 1000003).UpdateColumn("thumb", "").Error)
	})
	t.Run("ReadOnlyMode", func(t *testing.T) {
		app, router, config := NewApiTest()
		config.Options().ReadOnly = true
		StartImport(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/import/test", "{foo:123}")

		assert.Equal(t, http.StatusForbidden, r.Code)
		config.Options().ReadOnly = false
	})
	t.Run("QuotaExceeded", func(t *testing.T) {
		app, router, config := NewApiTest()
		config.Options().FilesQuota = 1
		StartImport(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/import/test", "{foo:123}")

		assert.Equal(t, http.StatusInsufficientStorage, r.Code)
		config.Options().FilesQuota = 0
	})
	t.Run("UnsupportedDest", func(t *testing.T) {
		app, router, config := NewApiTest()
		dest := config.Options().ImportDest
		t.Cleanup(func() { config.Options().ImportDest = dest })
		config.Options().ImportDest = "a:b"
		StartImport(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/import/", `{"move":false}`)

		assert.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())
	})
	t.Run("FaceMigrationRunning", func(t *testing.T) {
		app, router, conf := NewApiTest()

		dir := filepath.Join(conf.ImportPath(), "migration-test-"+rnd.Base36(8))
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		// A picture the import would move, so that nothing being moved shows it did not run.
		staged := filepath.Join(dir, "migration-test.jpg")
		require.NoError(t, fs.Copy("./testdata/cat_224x224.jpg", staged, false))

		lock, err := mutex.AcquireFileLock(conf.FacesLockFile(), "faces migration")
		require.NoError(t, err)
		t.Cleanup(lock.Release)

		StartImport(router)
		sub := event.Subscribe("notify.*")
		defer event.Unsubscribe(sub)

		r := PerformRequestWithBody(app, "POST", "/api/v1/import/"+filepath.Base(dir), `{"move":true}`)
		assert.Equal(t, http.StatusConflict, r.Code, r.Body.String())

		var resp i18n.Response
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &resp))
		assert.Equal(t, i18n.Msg(i18n.ErrMigrationInProgress), resp.Error)
		assert.FileExists(t, staged, "nothing is moved")

		// The import is neither announced nor reported as completed.
		select {
		case msg := <-sub.Receiver:
			t.Fatalf("unexpected notification %s %v", msg.Name, msg.Fields)
		case <-time.After(100 * time.Millisecond):
		}
	})
	t.Run("FaceMigrationAfterAuthorization", func(t *testing.T) {
		app, router, conf := NewApiTest()

		prevAuthMode := conf.AuthMode()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(prevAuthMode) })

		denied, err := entity.AddClientSession("import-lock-test", conf.SessionMaxAge(), "people", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(denied) })

		lock, err := mutex.AcquireFileLock(conf.FacesLockFile(), "faces migration")
		require.NoError(t, err)
		t.Cleanup(lock.Release)

		StartImport(router)

		r := PerformRequestWithBody(app, "POST", "/api/v1/import/", "{}")
		assert.Equal(t, http.StatusUnauthorized, r.Code, r.Body.String())

		r = AuthenticatedRequestWithBody(app, "POST", "/api/v1/import/", "{}", denied.AuthToken())
		assert.Equal(t, http.StatusForbidden, r.Code, r.Body.String())
	})
	t.Run("ImportPathInOriginals", func(t *testing.T) {
		app, router, config := NewApiTest()
		importPath := config.Options().ImportPath
		t.Cleanup(func() { config.Options().ImportPath = importPath })
		config.Options().ImportPath = config.OriginalsPath()
		StartImport(router)
		sub := event.Subscribe("notify.info")
		t.Cleanup(func() { event.Unsubscribe(sub) })
		r := PerformRequestWithBody(app, "POST", "/api/v1/import/", `{"move":false}`)

		assert.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())

		// The import is not announced.
		select {
		case msg := <-sub.Receiver:
			t.Fatalf("unexpected notification %v", msg.Fields)
		case <-time.After(100 * time.Millisecond):
		}
	})
}

func TestStartImportAlbums(t *testing.T) {
	cleanupTestPhotoCounts(t)
	cleanupTestThumbnails(t)
	var maxPhotoID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Select("max(id)").Scan(&maxPhotoID).Error)
	var maxKeywordID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Keyword{}).Select("max(id)").Scan(&maxKeywordID).Error)
	var maxLabelID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Select("max(id)").Scan(&maxLabelID).Error)
	var maxAlbumID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Select("max(id)").Scan(&maxAlbumID).Error)
	cleanupRefreshSubjects(t, "dangling", "jane-doe")
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id > ? or label_id > ?", maxPhotoID, maxLabelID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "photo_id > ? or keyword_id > ?", maxPhotoID, maxKeywordID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id > ?", maxPhotoID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Keyword{}, "id > ?", maxKeywordID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Label{}, "id > ?", maxLabelID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Photo{}, "id > ?", maxPhotoID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "id > ?", maxAlbumID).Error)
		albumList := []string{"april-1990", "california-usa", "california-duplicate-1", "california-duplicate-2"}
		for _, al := range albumList {
			require.NoError(t, entity.UnscopedDb().Save(entity.AlbumFixtures.Pointer(al)).Error)
		}
		faceList := []string{"actress-1", "actor-1", "john-doe", "joe-biden", "jane-doe", "fa-gr"}
		for _, fl := range faceList {
			require.NoError(t, entity.UnscopedDb().Save(entity.FaceFixtures.Pointer(fl)).Error)
		}
		folderList := []string{"1990/04", "2007/12"}
		for _, fl := range folderList {
			require.NoError(t, entity.UnscopedDb().Save(entity.FolderFixtures.Pointer(fl)).Error)
		}
		datePath := fmt.Sprintf("%4d/%2d", time.Now().Year(), time.Now().Month())
		require.NoError(t, entity.UnscopedDb().Delete(entity.Folder{}, "path = ? or path like ?", datePath, "zz-import-%").Error)
		markerList := []string{"1000003-4", "ms6sg6b14ahkyd24", "fa-gr-2", "actress-a-2", "actor-a-2", "actor-a-3", "actor-a-4", "1000003-5", "fa-gr-3", "actress-a-3", "actor-a-1", "1000003-6", "ma-ba-1", "fa-gr-1", "actress-a-1", "1000003-2"}
		for _, ml := range markerList {
			require.NoError(t, entity.UnscopedDb().Save(entity.MarkerFixtures.Pointer(ml)).Error)
		}
		entity.FlushKeywordCache()
		entity.FlushLabelCache()
		entity.FlushAlbumCache()
	})
	app, router, conf := NewApiTest()
	StartImport(router)
	options := *conf.Options()
	mode := conf.AuthMode()
	t.Cleanup(func() { *conf.Options() = options; conf.SetAuthMode(mode) })
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().StoragePath = t.TempDir()
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()
	conf.Options().ImportPath = t.TempDir()
	conf.Options().ImportAllow = ""
	user := entity.UserFixtures.Pointer("alice")
	sess := clientCredentialSession(t, conf, "client", "*", user)

	// Import a folder of the import path; only the album that exists receives the imported picture.
	album := entity.NewUserAlbum("Import Target "+rnd.Base36(6), entity.AlbumManual, "", user.UserUID)
	require.NoError(t, album.Create())
	t.Cleanup(func() { _ = entity.UnscopedDb().Unscoped().Delete(album).Error })
	missing := rnd.GenerateUID(entity.AlbumUID)

	folder := "zz-import-" + rnd.Base36(8)
	dir := filepath.Join(conf.ImportPath(), folder)
	require.NoError(t, fs.MkdirAll(dir))
	filename := filepath.Join(dir, "import.jpg")
	require.NoError(t, os.WriteFile(filename, NewTestJpeg(t, 155, 105), fs.ModeFile))
	hash := fs.Hash(filename)
	t.Cleanup(func() {
		file, err := entity.FirstFileByHash(hash)
		if err != nil {
			return
		}
		entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "photo_uid = ?", file.PhotoUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", file.PhotoID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", file.PhotoID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Photo{}, "id = ?", file.PhotoID)
		os.RemoveAll(dir)
	})

	body := fmt.Sprintf(`{"albums":[%q, %q]}`, missing, album.AlbumUID)
	result := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/import/"+folder, body, sess.AuthToken())
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())

	file, err := entity.FirstFileByHash(hash)
	require.NoError(t, err)

	var count int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("photo_uid = ? AND album_uid = ?", file.PhotoUID, album.AlbumUID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("album_uid = ?", missing).Count(&count).Error)
	assert.EqualValues(t, 0, count)
}

func TestStartImportAlbumsSkipped(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	app, router, conf := NewApiTest()
	StartImport(router)
	options := *conf.Options()
	mode := conf.AuthMode()
	t.Cleanup(func() { *conf.Options() = options; conf.SetAuthMode(mode) })
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().StoragePath = t.TempDir()
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()
	conf.Options().ImportPath = t.TempDir()
	conf.Options().ImportAllow = ""
	user := entity.UserFixtures.Pointer("alice")
	sess := clientCredentialSession(t, conf, "client", "files", user)
	title := "Import Skipped " + rnd.Base36(6)

	// The picture is imported without changing albums.
	folder := "zz-import-" + rnd.Base36(8)
	dir := filepath.Join(conf.ImportPath(), folder)
	require.NoError(t, fs.MkdirAll(dir))
	filename := filepath.Join(dir, "import.jpg")
	require.NoError(t, os.WriteFile(filename, NewTestJpeg(t, 161, 111), fs.ModeFile))
	hash := fs.Hash(filename)
	t.Cleanup(func() {
		_ = entity.UnscopedDb().Unscoped().Delete(&entity.Album{}, "album_title = ?", title).Error
		file, err := entity.FirstFileByHash(hash)
		if err != nil {
			return
		}
		entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "photo_uid = ?", file.PhotoUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", file.PhotoID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", file.PhotoID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Photo{}, "id = ?", file.PhotoID)
	})

	audit := captureAuditLog(t)
	body := fmt.Sprintf(`{"albums":[%q]}`, title)
	result := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/import/"+folder, body, sess.AuthToken())
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())

	file, err := entity.FirstFileByHash(hash)
	require.NoError(t, err)

	var count int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("photo_uid = ?", file.PhotoUID).Count(&count).Error)
	assert.EqualValues(t, 0, count)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_title = ?", title).Count(&count).Error)
	assert.EqualValues(t, 0, count)

	var messages []string
	for _, e := range audit.AllEntries() {
		messages = append(messages, e.Message)
	}
	assert.Contains(t, messages, fmt.Sprintf("audit: 0.0.0.0 › session %s › import files › change albums › denied", sess.RefID))
}

func TestStartImportUploadFolder(t *testing.T) {
	app, router, conf := NewApiTest()
	StartImport(router)
	options := *conf.Options()
	mode := conf.AuthMode()
	t.Cleanup(func() { *conf.Options() = options; conf.SetAuthMode(mode) })
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().StoragePath = t.TempDir()
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()
	conf.Options().ImportPath = t.TempDir()
	conf.Options().ImportAllow = ""

	// stage returns the hash of a picture written to the given folder of the import path.
	stage := func(t *testing.T, folder string, w, h int) string {
		dir := filepath.Join(conf.ImportPath(), folder)
		require.NoError(t, fs.MkdirAll(dir))
		filename := filepath.Join(dir, "import.jpg")
		require.NoError(t, os.WriteFile(filename, NewTestJpeg(t, w, h), fs.ModeFile))
		hash := fs.Hash(filename)
		t.Cleanup(func() {
			file, err := entity.FirstFileByHash(hash)
			if err != nil {
				return
			}
			entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", file.PhotoID)
			entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", file.PhotoID)
			entity.UnscopedDb().Unscoped().Delete(&entity.Photo{}, "id = ?", file.PhotoID)
			os.RemoveAll(dir)
		})
		return hash
	}

	cleanupTestPhotoCounts(t)
	cleanupTestThumbnails(t)
	var maxPhotoID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Select("max(id)").Scan(&maxPhotoID).Error)
	var maxKeywordID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Keyword{}).Select("max(id)").Scan(&maxKeywordID).Error)
	var maxLabelID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Select("max(id)").Scan(&maxLabelID).Error)
	var maxAlbumID int
	require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Select("max(id)").Scan(&maxAlbumID).Error)
	cleanupRefreshSubjects(t, "dangling", "jane-doe")
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id > ? or label_id > ?", maxPhotoID, maxLabelID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "photo_id > ? or keyword_id > ?", maxPhotoID, maxKeywordID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id > ?", maxPhotoID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Keyword{}, "id > ?", maxKeywordID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Label{}, "id > ?", maxLabelID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Photo{}, "id > ?", maxPhotoID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "id > ?", maxAlbumID).Error)
		albumList := []string{"april-1990", "california-usa", "california-duplicate-1", "california-duplicate-2"}
		for _, al := range albumList {
			require.NoError(t, entity.UnscopedDb().Save(entity.AlbumFixtures.Pointer(al)).Error)
		}
		faceList := []string{"actress-1", "actor-1", "john-doe", "joe-biden", "jane-doe", "fa-gr"}
		for _, fl := range faceList {
			require.NoError(t, entity.UnscopedDb().Save(entity.FaceFixtures.Pointer(fl)).Error)
		}
		folderList := []string{"1990/04", "2007/12"}
		for _, fl := range folderList {
			require.NoError(t, entity.UnscopedDb().Save(entity.FolderFixtures.Pointer(fl)).Error)
		}
		datePath := fmt.Sprintf("%4d/%2d", time.Now().Year(), time.Now().Month())
		require.NoError(t, entity.UnscopedDb().Delete(entity.Folder{}, "path = ? or path like ?", datePath, "upload/%").Error)
		markerList := []string{"1000003-4", "ms6sg6b14ahkyd24", "fa-gr-2", "actress-a-2", "actor-a-2", "actor-a-3", "actor-a-4", "1000003-5", "fa-gr-3", "actress-a-3", "actor-a-1", "1000003-6", "ma-ba-1", "fa-gr-1", "actress-a-1", "1000003-2"}
		for _, ml := range markerList {
			require.NoError(t, entity.UnscopedDb().Save(entity.MarkerFixtures.Pointer(ml)).Error)
		}
		entity.FlushKeywordCache()
		entity.FlushLabelCache()
		entity.FlushAlbumCache()
	})

	t.Run("Admin", func(t *testing.T) {
		// A folder named upload is imported like any other folder of the import path.
		sess := clientCredentialSession(t, conf, "client", "*", entity.UserFixtures.Pointer("alice"))
		token := rnd.Base36(10)
		hash := stage(t, "upload/"+token, 163, 113)
		result := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/import/upload/"+token, `{}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		_, err := entity.FirstFileByHash(hash)
		assert.NoError(t, err)
	})
	t.Run("Contributor", func(t *testing.T) {
		role := acl.RoleContributor
		if _, ok := acl.UserRoles[role.String()]; !ok {
			acl.UserRoles[role.String()] = role
			t.Cleanup(func() { delete(acl.UserRoles, role.String()) })
		}
		if _, ok := acl.Rules[acl.ResourceFiles][role]; !ok {
			acl.Rules[acl.ResourceFiles][role] = acl.GrantUploadAccess
			t.Cleanup(func() { delete(acl.Rules[acl.ResourceFiles], role) })
		}

		user := &entity.User{UserName: "contrib" + rnd.Base36(6), UserRole: role.String(), UploadPath: "inbox", CanLogin: true}
		require.NoError(t, user.Create())
		t.Cleanup(func() {
			_ = entity.UnscopedDb().Unscoped().Delete(&entity.UserDetails{}, "user_uid = ?", user.UserUID).Error
			_ = entity.UnscopedDb().Unscoped().Delete(&entity.UserSettings{}, "user_uid = ?", user.UserUID).Error
			_ = entity.UnscopedDb().Unscoped().Delete(user).Error
		})
		sess := clientCredentialSession(t, conf, "client", "*", user)

		// Importing needs permission to manage files, also for uploads staged in the import path.
		token := rnd.Base36(10)
		hash := stage(t, "upload/"+sess.RefID+token, 165, 115)
		result := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/import/upload/"+token, `{}`, sess.AuthToken())
		assert.Equal(t, http.StatusForbidden, result.Code)
		_, err := entity.FirstFileByHash(hash)
		assert.Error(t, err)
	})
}
