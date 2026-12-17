package api

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
)

func TestUploadToService(t *testing.T) {
	t.Run("ShareDisabled", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UploadToService(router)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Share = false })
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/services/1000000/upload", `{"folder": "/Photos"}`)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UploadToService(router)
		r := PerformRequest(app, "POST", "/api/v1/services/1000000/upload")
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("AccountNotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UploadToService(router)
		r := PerformRequest(app, "POST", "/api/v1/services/999000/upload")
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrAccountNotFound), val.String())
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	// Covers the file selection, which the cases above never reach: they abort in AccountByID or
	// BindJSON, both of which run before it.
	t.Run("EmptySelection", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UploadToService(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/services/1000000/upload", `{"folder": "/Photos"}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrEntityNotFound), val.String())
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("InvalidSelection", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UploadToService(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/services/1000000/upload", `{"folder": "/Photos", "selection": {"photos": [""]}}`)
		assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

// TestShareAliases checks the remote destinations assigned below a selected folder.
func TestShareAliases(t *testing.T) {
	newFile := func(hash string) *entity.File {
		return &entity.File{
			FileName:  "alias-helper.jpg",
			FileType:  "jpg",
			FileHash:  hash,
			MediaType: entity.MediaImage,
			Photo:     &entity.Photo{PhotoTitle: "Alias Helper", TakenAtLocal: time.Date(2026, 9, 17, 10, 30, 0, 0, time.UTC)},
		}
	}
	file := newFile("deadbeef00000000000000000000000000000920")
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "Uploads/Trip/20260917-103000-Alias-Helper.jpg", newShareAliases().Resolve(file, "Uploads/Trip"))
	})
	t.Run("RootFolder", func(t *testing.T) {
		assert.Equal(t, "20260917-103000-Alias-Helper.jpg", newShareAliases().Resolve(file, ""))
	})
	t.Run("Collision", func(t *testing.T) {
		aliases := newShareAliases()
		aliases.Keep("Uploads/Trip/20260917-103000-Alias-Helper.jpg")
		assert.Equal(t, "Uploads/Trip/20260917-103000-Alias-Helper (1).jpg", aliases.Resolve(file, "Uploads/Trip"))
		aliases.Keep("uploads/TRIP/20260917-103000-Alias-Helper (1).jpg")
		assert.Equal(t, "Uploads/Trip/20260917-103000-Alias-Helper (2).jpg", aliases.Resolve(file, "Uploads/Trip"))
	})
	// The sequence number advances past every name already assigned, whoever assigned it.
	t.Run("TakenSequence", func(t *testing.T) {
		aliases := newShareAliases()
		aliases.Keep("Uploads/Trip/20260917-103000-Alias-Helper.jpg")
		for seq := 1; seq < 5; seq++ {
			aliases.Keep(fmt.Sprintf("Uploads/Trip/20260917-103000-Alias-Helper (%d).jpg", seq))
		}
		assert.Equal(t, "Uploads/Trip/20260917-103000-Alias-Helper (5).jpg", aliases.Resolve(file, "Uploads/Trip"))
	})
	// Assigning many equal names keeps them unique without rescanning the numbers already used.
	t.Run("Sequence", func(t *testing.T) {
		aliases := newShareAliases()
		for seq := range 10 {
			alias := aliases.Resolve(newFile(fmt.Sprintf("deadbeef%032d", 920+seq)), "Uploads/Trip")
			assert.False(t, aliases.taken[strings.ToLower(alias)], alias)
			aliases.Keep(alias)
		}
		assert.Equal(t, 10, len(aliases.taken))
		assert.Equal(t, 9, aliases.next["uploads/trip/20260917-103000-alias-helper.jpg"])
	})
	// A missing file hash yields a generated name, which needs no sequence number to stay unique.
	t.Run("GeneratedName", func(t *testing.T) {
		alias := newShareAliases().Resolve(newFile(""), "Uploads/Trip")
		require.Equal(t, "Uploads/Trip", path.Dir(alias))
		assert.Equal(t, ".jpg", path.Ext(alias))
		assert.NotEqual(t, alias, newShareAliases().Resolve(newFile(""), "Uploads/Trip"))
	})
}

// TestUploadToServiceAliases checks the remote names queued for selected files.
func TestUploadToServiceAliases(t *testing.T) {
	app, router, _ := NewApiTest()
	UploadToService(router)
	require.NoError(t, mutex.ShareWorker.Start())
	t.Cleanup(mutex.ShareWorker.Stop)
	photo := entity.NewPhoto(false)
	photo.PhotoTitle = "Alias Control"
	photo.TakenAt = time.Date(2026, 9, 17, 10, 30, 0, 0, time.UTC)
	photo.TakenAtLocal = photo.TakenAt
	photo.PhotoQuality = 3
	require.NoError(t, photo.Save())
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&photo)
	})
	// The first three files share a preferred alias, while the fourth has a name of its own.
	var files []*entity.File
	for i, fileType := range []string{"jpg", "jpg", "jpg", "png"} {
		file := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals, FileName: fmt.Sprintf("alias-%d.%s", i, fileType), FileType: fileType, MediaType: entity.MediaImage, FileHash: fmt.Sprintf("deadbeef%032d", 910+i), FilePrimary: i == 0}
		require.NoError(t, file.Create())
		files = append(files, file)
	}
	// uploadAliases queues the selection against a new service and returns the remote names.
	uploadAliases := func(t *testing.T, name, folder string) []string {
		account := entity.Service{AccName: name, AccURL: "http://127.0.0.1/", AccType: "webdav", AccShare: true}
		require.NoError(t, entity.Db().Create(&account).Error)
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.FileShare{}, "service_id = ?", account.ID)
			entity.UnscopedDb().Unscoped().Delete(&account)
		})
		uri := fmt.Sprintf("/api/v1/services/%d/upload", account.ID)
		body := fmt.Sprintf(`{"selection":{"photos":[%q]},"folder":%q}`, photo.PhotoUID, folder)
		result := PerformRequestWithBody(app, http.MethodPost, uri, body)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		var shares []entity.FileShare
		require.NoError(t, entity.Db().Where("service_id = ?", account.ID).Find(&shares).Error)
		names := make([]string, 0, len(shares))
		for _, share := range shares {
			names = append(names, share.RemoteName)
		}
		return names
	}
	t.Run("NestedFolder", func(t *testing.T) {
		names := uploadAliases(t, "Alias Control Nested", "Uploads/Trip")
		require.Len(t, names, 4)
		assert.ElementsMatch(t, []string{
			path.Join("Uploads/Trip", files[0].ShareBase(0)),
			path.Join("Uploads/Trip", files[0].ShareBase(1)),
			path.Join("Uploads/Trip", files[0].ShareBase(2)),
			path.Join("Uploads/Trip", files[3].ShareBase(0)),
		}, names)
		for _, name := range names {
			assert.Equal(t, "Uploads/Trip", path.Dir(name))
		}
	})
	// A destination with a parent-directory segment is rejected before any file is queued.
	t.Run("UnsafeFolder", func(t *testing.T) {
		account := entity.Service{AccName: "Alias Control Unsafe", AccURL: "http://127.0.0.1/", AccType: "webdav", AccShare: true}
		require.NoError(t, entity.Db().Create(&account).Error)
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.FileShare{}, "service_id = ?", account.ID)
			entity.UnscopedDb().Unscoped().Delete(&account)
		})
		uri := fmt.Sprintf("/api/v1/services/%d/upload", account.ID)
		for _, folder := range []string{"../outside", "Uploads/../../outside", `..\outside`} {
			body := fmt.Sprintf(`{"selection":{"photos":[%q]},"folder":%q}`, photo.PhotoUID, folder)
			result := PerformRequestWithBody(app, http.MethodPost, uri, body)
			require.Equal(t, http.StatusBadRequest, result.Code, folder)
		}
		var count int64
		require.NoError(t, entity.Db().Model(&entity.FileShare{}).Where("service_id = ?", account.ID).Count(&count).Error)
		assert.EqualValues(t, 0, count)
	})
	// The remote decides which file and folder names it accepts, so a long one is queued.
	t.Run("LongFolder", func(t *testing.T) {
		folder := strings.Repeat("f", 120) + "/" + strings.Repeat("g", 300)
		names := uploadAliases(t, "Alias Control Long", folder)
		require.Len(t, names, 4)
		for _, name := range names {
			assert.Greater(t, len(name), 255)
			assert.Equal(t, folder, path.Dir(name))
		}
	})
	// Long titles are shortened, and names that are equal after that still get names of their own.
	t.Run("LongTitles", func(t *testing.T) {
		var uids []string
		for i, suffix := range []string{"A", "B"} {
			p := entity.NewPhoto(false)
			p.PhotoTitle = strings.Repeat("東京タワー", 39) + suffix
			p.TakenAt = time.Date(2026, 9, 17, 10, 30, 0, 0, time.UTC)
			p.TakenAtLocal = p.TakenAt
			p.PhotoQuality = 3
			require.NoError(t, p.Save())
			t.Cleanup(func() {
				entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", p.ID)
				entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", p.ID)
				entity.UnscopedDb().Unscoped().Delete(&p)
			})
			f := &entity.File{PhotoID: p.ID, PhotoUID: p.PhotoUID, FileRoot: entity.RootOriginals, FileName: fmt.Sprintf("long-title-%d.jpg", i),
				FileType: "jpg", MediaType: entity.MediaImage, FileHash: fmt.Sprintf("deadbeef%032d", 950+i), FilePrimary: true}
			require.NoError(t, f.Create())
			uids = append(uids, p.PhotoUID)
		}
		account := entity.Service{AccName: "Alias Control Long Titles", AccURL: "http://127.0.0.1/", AccType: "webdav", AccShare: true}
		require.NoError(t, entity.Db().Create(&account).Error)
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.FileShare{}, "service_id = ?", account.ID)
			entity.UnscopedDb().Unscoped().Delete(&account)
		})
		uri := fmt.Sprintf("/api/v1/services/%d/upload", account.ID)
		body := fmt.Sprintf(`{"selection":{"photos":[%q,%q]},"folder":"Uploads"}`, uids[0], uids[1])
		result := PerformRequestWithBody(app, http.MethodPost, uri, body)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		var names []string
		require.NoError(t, entity.Db().Model(&entity.FileShare{}).Where("service_id = ?", account.ID).Pluck("remote_name", &names).Error)
		require.Len(t, names, 2)
		assert.NotEqual(t, names[0], names[1])
		for _, name := range names {
			assert.LessOrEqual(t, len(path.Base(name)), fs.NameMaxLen, name)
			assert.Equal(t, ".jpg", path.Ext(name))
		}
	})
	// Names up to the limit are queued, longer ones are skipped with one warning.
	t.Run("AliasAtLimit", func(t *testing.T) {
		base := files[3].ShareBase(0)
		rest := entity.RemoteNameMaxLen - 1 - len(base)
		folder := strings.Repeat(strings.Repeat("f", 200)+"/", 4)
		folder += strings.Repeat("g", rest-len(folder))
		require.Len(t, path.Join(folder, base), entity.RemoteNameMaxLen)

		hook := captureLog(t)
		names := uploadAliases(t, "Alias Control Limit", folder)
		assert.ElementsMatch(t, []string{path.Join(folder, files[0].ShareBase(0)), path.Join(folder, base)}, names)

		var warnings []string
		for _, e := range hook.AllEntries() {
			if e.Level == logrus.WarnLevel {
				warnings = append(warnings, e.Message)
			}
		}
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "skipped 2 files because their remote names are too long")
	})
	// A folder that leaves no room for file names below it is rejected like an unsafe one.
	t.Run("FolderTooLong", func(t *testing.T) {
		account := entity.Service{AccName: "Alias Control Too Long", AccURL: "http://127.0.0.1/", AccType: "webdav", AccShare: true}
		require.NoError(t, entity.Db().Create(&account).Error)
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.FileShare{}, "service_id = ?", account.ID)
			entity.UnscopedDb().Unscoped().Delete(&account)
		})
		uri := fmt.Sprintf("/api/v1/services/%d/upload", account.ID)
		limit := strings.Repeat(strings.Repeat("f", 200)+"/", 5) + strings.Repeat("g", 19)
		require.Len(t, limit, entity.RemoteNameMaxLen)
		body := fmt.Sprintf(`{"selection":{"photos":[%q]},"folder":%q}`, photo.PhotoUID, limit)
		result := PerformRequestWithBody(app, http.MethodPost, uri, body)
		require.Equal(t, http.StatusBadRequest, result.Code)
		var count int64
		require.NoError(t, entity.Db().Model(&entity.FileShare{}).Where("service_id = ?", account.ID).Count(&count).Error)
		assert.EqualValues(t, 0, count)
		// One byte shorter, the folder is accepted, while no file name fits below it.
		body = fmt.Sprintf(`{"selection":{"photos":[%q]},"folder":%q}`, photo.PhotoUID, limit[:len(limit)-1])
		result = PerformRequestWithBody(app, http.MethodPost, uri, body)
		require.Equal(t, http.StatusOK, result.Code)
		assert.JSONEq(t, "[]", result.Body.String())
	})
	t.Run("RootFolder", func(t *testing.T) {
		names := uploadAliases(t, "Alias Control Root", "")
		require.Len(t, names, 4)
		assert.ElementsMatch(t, []string{
			files[0].ShareBase(0),
			files[0].ShareBase(1),
			files[0].ShareBase(2),
			files[3].ShareBase(0),
		}, names)
		for _, name := range names {
			assert.Equal(t, ".", path.Dir(name))
		}
	})
}

// TestUploadToServiceReservedPaths checks original paths before remote aliases are queued.
func TestUploadToServiceReservedPaths(t *testing.T) {
	app, router, conf := NewApiTest()
	previous := conf.Options().OriginalsPath
	conf.Options().OriginalsPath = filepath.Join(t.TempDir(), ".config", "originals")
	t.Cleanup(func() {
		conf.Options().OriginalsPath = previous
		_ = os.RemoveAll(filepath.Join(conf.OriginalsPath(), ".config"))
	})
	require.NoError(t, fs.MkdirAll(filepath.Join(conf.OriginalsPath(), ".config")))
	require.NoError(t, os.WriteFile(filepath.Join(conf.OriginalsPath(), ".config/private.jpg"), []byte("control"), fs.ModeFile))
	require.NoError(t, os.Symlink(filepath.Join(conf.OriginalsPath(), ".config/private.jpg"), filepath.Join(conf.OriginalsPath(), "alias.jpg")))
	UploadToService(router)
	require.NoError(t, mutex.ShareWorker.Start())
	t.Cleanup(mutex.ShareWorker.Stop)
	account := entity.Service{AccName: "Reserved Path Control", AccURL: "http://127.0.0.1/", AccType: "webdav", AccShare: true, ShareSize: "original"}
	require.NoError(t, entity.Db().Create(&account).Error)
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.FileShare{}, "service_id = ?", account.ID)
		entity.UnscopedDb().Unscoped().Delete(&account)
	})
	photo := entity.NewPhoto(false)
	photo.PhotoQuality = 3
	require.NoError(t, photo.Save())
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&photo)
	})
	var files []*entity.File
	for i, name := range []string{".config/private.jpg", "alias.jpg", "ordinary.jpg"} {
		file := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals, FileName: name, FileType: "jpg", MediaType: entity.MediaImage, FileHash: fmt.Sprintf("%040d", 900+i), FilePrimary: true}
		require.NoError(t, file.Create())
		files = append(files, file)
	}
	uri := fmt.Sprintf("/api/v1/services/%d/upload", account.ID)
	result := PerformRequestWithBody(app, http.MethodPost, uri, `{"selection":{"photos":["`+photo.PhotoUID+`"]},"folder":"ordinary"}`)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	assert.Equal(t, int64(2), gjson.GetBytes(result.Body.Bytes(), "#").Int())
	var shares []entity.FileShare
	require.NoError(t, entity.Db().Where("service_id = ?", account.ID).Find(&shares).Error)
	require.Len(t, shares, 2)
	assert.ElementsMatch(t, []uint{files[1].ID, files[2].ID}, []uint{shares[0].FileID, shares[1].FileID})
	result = PerformRequestWithBody(app, http.MethodPost, uri, `{"selection":{"photos":["`+photo.PhotoUID+`"]},"folder":".ssh"}`)
	require.Equal(t, http.StatusBadRequest, result.Code)
	assert.Equal(t, int64(0), gjson.GetBytes(result.Body.Bytes(), "#").Int())
	var count int64
	require.NoError(t, entity.Db().Model(&entity.FileShare{}).Where("service_id = ?", account.ID).Count(&count).Error)
	assert.EqualValues(t, 2, count)
}

func TestUploadToServiceYaml(t *testing.T) {
	app, router, conf := NewApiTest()
	previous := conf.Options().OriginalsPath
	conf.Options().OriginalsPath = t.TempDir()
	t.Cleanup(func() { conf.Options().OriginalsPath = previous })
	UploadToService(router)
	require.NoError(t, mutex.ShareWorker.Start())
	t.Cleanup(mutex.ShareWorker.Stop)
	account := entity.Service{AccName: "YAML Control", AccURL: "http://127.0.0.1/", AccType: "webdav", AccShare: true}
	require.NoError(t, entity.Db().Create(&account).Error)
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.FileShare{}, "service_id = ?", account.ID)
		entity.UnscopedDb().Unscoped().Delete(&account)
	})
	photo := entity.NewPhoto(false)
	photo.PhotoQuality = 3
	require.NoError(t, photo.Save())
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&photo)
	})
	jpeg := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals, FileName: "yaml-control.jpg", FileType: "jpg", MediaType: entity.MediaImage, FileHash: fmt.Sprintf("%040d", 960), FilePrimary: true}
	require.NoError(t, jpeg.Create())
	yaml := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals, FileName: "yaml-control.yml", FileType: "yml", MediaType: "sidecar", FileSidecar: true, FileHash: fmt.Sprintf("%040d", 961)}
	require.NoError(t, yaml.Create())
	uri := fmt.Sprintf("/api/v1/services/%d/upload", account.ID)
	body := `{"selection":{"photos":["` + photo.PhotoUID + `"]},"folder":"/"}`
	shared := func(t *testing.T) (result []uint) {
		var shares []entity.FileShare
		require.NoError(t, entity.Db().Where("service_id = ?", account.ID).Find(&shares).Error)
		seen := make(map[uint]bool)
		for _, s := range shares {
			if !seen[s.FileID] {
				seen[s.FileID] = true
				result = append(result, s.FileID)
			}
		}
		return result
	}
	t.Run("Disabled", func(t *testing.T) {
		require.NoError(t, account.Update("SyncYaml", -1))
		result := PerformRequestWithBody(app, http.MethodPost, uri, body)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		assert.Equal(t, int64(1), gjson.GetBytes(result.Body.Bytes(), "#").Int())
		assert.ElementsMatch(t, []uint{jpeg.ID}, shared(t))
	})
	t.Run("Default", func(t *testing.T) {
		require.NoError(t, account.Update("SyncYaml", 0))
		result := PerformRequestWithBody(app, http.MethodPost, uri, body)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		assert.Equal(t, int64(2), gjson.GetBytes(result.Body.Bytes(), "#").Int())
		assert.ElementsMatch(t, []uint{jpeg.ID, yaml.ID}, shared(t))
	})
	t.Run("Enabled", func(t *testing.T) {
		require.NoError(t, account.Update("SyncYaml", 1))
		result := PerformRequestWithBody(app, http.MethodPost, uri, body)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		assert.Equal(t, int64(2), gjson.GetBytes(result.Body.Bytes(), "#").Int())
		assert.ElementsMatch(t, []uint{jpeg.ID, yaml.ID}, shared(t))
	})
}
