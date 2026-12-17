package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestBatchPhotosArchive checks selection archiving and request validation.
func TestBatchPhotosArchive(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	t.Run("Success", func(t *testing.T) {
		uids := []string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0ycc"}
		var photos []entity.Photo
		require.NoError(t, entity.UnscopedDb().Where("photo_uid IN (?)", uids).Find(&photos).Error)
		require.NotEmpty(t, photos)
		var links []entity.PhotoAlbum
		require.NoError(t, entity.UnscopedDb().Where("photo_uid IN (?)", uids).Find(&links).Error)
		require.NotEmpty(t, links)
		t.Cleanup(func() {
			for _, photo := range photos {
				assert.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).
					UpdateColumns(entity.Values{"deleted_at": photo.DeletedAt, "photo_quality": photo.PhotoQuality,
						"updated_at": photo.UpdatedAt}).Error)
			}
			for _, link := range links {
				assert.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).
					Where("photo_uid = ? AND album_uid = ?", link.PhotoUID, link.AlbumUID).
					UpdateColumn("hidden", link.Hidden).Error)
			}
		})
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid IN (?)", uids).
			UpdateColumns(entity.Values{"deleted_at": nil, "photo_quality": 3}).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("photo_uid IN (?)", uids).
			UpdateColumn("hidden", false).Error)
		app, router, _ := NewApiTest()
		GetPhoto(router)
		r := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh7")
		assert.Equal(t, http.StatusOK, r.Code)
		val := gjson.Get(r.Body.String(), "DeletedAt")
		assert.Empty(t, val.String())

		BatchPhotosArchive(router)
		r2 := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/archive", `{"photos": ["ps6sg6be2lvl0yh7", "ps6sg6be2lvl0ycc"]}`)
		val2 := gjson.Get(r2.Body.String(), "message")
		assert.Contains(t, val2.String(), "Selection archived")
		assert.Equal(t, http.StatusOK, r2.Code)
		for _, link := range links {
			var archived entity.PhotoAlbum
			require.NoError(t, entity.Db().Where("photo_uid = ? AND album_uid = ?", link.PhotoUID, link.AlbumUID).
				First(&archived).Error)
			assert.True(t, archived.Hidden)
		}

		r3 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh7")
		assert.Equal(t, http.StatusOK, r3.Code)
		val3 := gjson.Get(r3.Body.String(), "DeletedAt")
		assert.NotEmpty(t, val3.String())
	})
	t.Run("ArchiveDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosArchive(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, _ := batchDeleteTestPhoto(t, conf, folder, "visible")
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/archive", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID))
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())

		var result entity.Photo
		require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", photo.PhotoUID).First(&result).Error)
		assert.False(t, result.IsArchived())
	})
	t.Run("SkipsHidden", func(t *testing.T) {
		for _, sidecarYaml := range []bool{false, true} {
			app, router, conf := NewApiTest()
			BatchPhotosArchive(router)
			isolateDeleteStorage(t, conf)
			conf.Options().SidecarYaml = sidecarYaml
			folder := batchDeleteTestFolder(t, conf)
			normal, _ := batchDeleteTestPhoto(t, conf, folder, "normal")
			hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
			other, _ := batchDeleteTestPhoto(t, conf, folder, "other")
			batchDeleteTestHidden(t, hidden)

			album := entity.NewAlbum("Batch Archive "+rnd.Base36(6), entity.AlbumManual)
			require.NoError(t, album.Create())
			t.Cleanup(func() {
				_ = entity.UnscopedDb().Where("album_uid = ?", album.AlbumUID).Delete(&entity.PhotoAlbum{}).Error
				_ = entity.UnscopedDb().Unscoped().Delete(album).Error
			})
			require.NoError(t, entity.AddPhotoToAlbums(hidden.PhotoUID, []string{album.AlbumUID}))

			// assertHidden checks that the hidden photo is still hidden and still shown in its album.
			assertHidden := func(t *testing.T) {
				t.Helper()

				var row entity.Photo
				require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", hidden.PhotoUID).First(&row).Error)
				assert.True(t, row.IsHidden(), "sidecar yaml %t", sidecarYaml)

				var link entity.PhotoAlbum
				require.NoError(t, entity.UnscopedDb().Where("photo_uid = ? AND album_uid = ?", hidden.PhotoUID, album.AlbumUID).First(&link).Error)
				assert.False(t, link.Hidden, "sidecar yaml %t", sidecarYaml)
				assertBatchDeleteTestPhotoKept(t, hidden, hiddenFile)
			}

			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/archive", fmt.Sprintf(`{"photos": [%q, %q]}`, normal.PhotoUID, hidden.PhotoUID))
			require.Equal(t, http.StatusOK, r.Code, r.Body.String())

			var archived entity.Photo
			require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", normal.PhotoUID).First(&archived).Error)
			assert.True(t, archived.IsArchived(), "sidecar yaml %t", sidecarYaml)
			assertHidden(t)

			// A selection of hidden photos only has nothing to archive.
			r = PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/archive", fmt.Sprintf(`{"photos": [%q]}`, hidden.PhotoUID))
			assert.Equal(t, http.StatusBadRequest, r.Code)
			assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())
			assertHidden(t)

			// Archiving a photo again is accepted, as before.
			r = PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/archive", fmt.Sprintf(`{"photos": [%q]}`, normal.PhotoUID))
			assert.Equal(t, http.StatusOK, r.Code, r.Body.String())

			// Hidden photos reached through an album in the selection are skipped as well.
			r = PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/archive", fmt.Sprintf(`{"photos": [%q], "albums": [%q]}`, other.PhotoUID, album.AlbumUID))
			require.Equal(t, http.StatusOK, r.Code, r.Body.String())
			assertHidden(t)
		}
	})
	t.Run("MissingSelection", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosArchive(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/archive", `{"photos": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosArchive(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/archive", `{"photos": 123}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosArchive(router)

		body := `{"photos":["` + strings.Repeat("p", int(MaxSelectionRequestBytes)) + `"]}`
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/archive", body)

		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
}

func TestBatchPhotosRestore(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	t.Run("ArchiveDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosRestore(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, _ := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, photo.Archive())
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/restore", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID))
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())

		var result entity.Photo
		require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", photo.PhotoUID).First(&result).Error)
		assert.True(t, result.IsArchived())
	})
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		// Register routes.
		BatchPhotosArchive(router)
		GetPhoto(router)
		BatchPhotosRestore(router)

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("photo_uid = ? and album_uid = ?", "ps6sg6be2lvl0yh8", "as6sg6bxpogaaba9").UpdateColumn("hidden", false).Error)
		})

		r2 := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/archive", `{"photos": ["ps6sg6be2lvl0yh8", "ps6sg6be2lvl0ycc"]}`)
		val2 := gjson.Get(r2.Body.String(), "message")
		assert.Contains(t, val2.String(), "Selection archived")
		assert.Equal(t, http.StatusOK, r2.Code)

		r3 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh8")
		assert.Equal(t, http.StatusOK, r3.Code)
		val3 := gjson.Get(r3.Body.String(), "DeletedAt")
		assert.NotEmpty(t, val3.String())

		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/restore", `{"photos": ["ps6sg6be2lvl0yh8", "ps6sg6be2lvl0ycc"]}`)
		val := gjson.Get(r.Body.String(), "message")
		assert.Contains(t, val.String(), "Selection restored")
		assert.Equal(t, http.StatusOK, r.Code)

		r4 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh8")
		assert.Equal(t, http.StatusOK, r4.Code)
		val4 := gjson.Get(r4.Body.String(), "DeletedAt")
		assert.Empty(t, val4.String())
	})
	t.Run("MissingSelection", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosRestore(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/restore", `{"photos": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosRestore(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/restore", `{"photos": 123}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

func TestBatchAlbumsDelete(t *testing.T) {
	app, router, _ := NewApiTest()
	CreateAlbum(router)
	r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "BatchDelete", "Description": "To be deleted", "Notes": "", "Favorite": true}`)
	assert.Equal(t, http.StatusCreated, r.Code)
	uid := gjson.Get(r.Body.String(), "UID").String()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_slug = ?", "batchdelete").Error)
	})

	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		// Register routes.
		GetAlbum(router)
		BatchAlbumsDelete(router)

		r := PerformRequest(app, "GET", "/api/v1/albums/"+uid)
		val := gjson.Get(r.Body.String(), "Slug")
		assert.Equal(t, "batchdelete", val.String())

		r2 := PerformRequestWithBody(app, "POST", "/api/v1/batch/albums/delete", fmt.Sprintf(`{"albums": ["%s", "ps6sg6be2lvl0ycc"]}`, uid))
		val2 := gjson.Get(r2.Body.String(), "message")
		assert.Contains(t, val2.String(), i18n.Msg(i18n.MsgAlbumsDeleted))
		assert.Equal(t, http.StatusOK, r2.Code)

		r3 := PerformRequest(app, "GET", "/api/v1/albums/"+uid)
		val3 := gjson.Get(r3.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrAlbumNotFound), val3.String())
		assert.Equal(t, http.StatusNotFound, r3.Code)
	})
	t.Run("NoAlbumsSelected", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchAlbumsDelete(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/albums/delete", `{"albums": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrNoAlbumsSelected), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchAlbumsDelete(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/albums/delete", `{"albums": 123}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchAlbumsDelete(router)

		body := `{"albums":["` + strings.Repeat("a", int(MaxSelectionRequestBytes)) + `"]}`
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/albums/delete", body)

		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
}

func TestBatchPhotosPrivate(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		// Register routes.
		GetPhoto(router)
		BatchPhotosPrivate(router)

		r := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh8")
		assert.Equal(t, http.StatusOK, r.Code)
		val := gjson.Get(r.Body.String(), "Private")
		assert.Equal(t, "false", val.String())

		r2 := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/private", `{"photos": ["ps6sg6be2lvl0yh8", "ps6sg6be2lvl0ycc"]}`)
		val2 := gjson.Get(r2.Body.String(), "message")
		assert.Contains(t, val2.String(), "Selection marked as private")
		assert.Equal(t, http.StatusOK, r2.Code)

		r3 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh8")
		assert.Equal(t, http.StatusOK, r3.Code)
		val3 := gjson.Get(r3.Body.String(), "Private")
		assert.Equal(t, "true", val3.String())

		// Toggling again makes the pictures public, which also restores the fixtures.
		r4 := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/private", `{"photos": ["ps6sg6be2lvl0yh8", "ps6sg6be2lvl0ycc"]}`)
		assert.Equal(t, http.StatusOK, r4.Code)

		r5 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh8")
		assert.Equal(t, http.StatusOK, r5.Code)
		assert.Equal(t, "false", gjson.Get(r5.Body.String(), "Private").String())
	})
	t.Run("MissingSelection", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosPrivate(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/private", `{"photos": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosPrivate(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/private", `{"photos": 123}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

func TestBatchLabelsDelete(t *testing.T) {
	testentity.CleanupTestResetPhotoCounts(t)
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		// Register routes.
		SearchLabels(router)
		BatchLabelsDelete(router)

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Label{ID: 1000004}).UpdateColumn("deleted_at", nil).Error)
			require.NoError(t, entity.UnscopedDb().Create(&entity.PhotoLabel{PhotoID: 1000004, LabelID: 1000004, LabelSrc: entity.SrcImage, Uncertainty: 20, Topicality: 0, NSFW: 0}).Error)
		})

		r := PerformRequest(app, "GET", "/api/v1/labels?count=15")
		val := gjson.Get(r.Body.String(), `#(Name=="Batch Delete").Slug`)
		assert.Equal(t, val.String(), "batch-delete")

		r2 := PerformRequestWithBody(app, "POST", "/api/v1/batch/labels/delete", `{"labels": ["ls6sg6b1wowuy3c6", "ps6sg6be2lvl0ycc"]}`)

		var resp i18n.Response

		if err := json.Unmarshal(r2.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}

		assert.True(t, resp.Success())
		assert.Equal(t, i18n.Msg(i18n.MsgLabelsDeleted), resp.Message)
		assert.Equal(t, i18n.Msg(i18n.MsgLabelsDeleted), resp.String())
		assert.Equal(t, http.StatusOK, r2.Code)
		assert.Equal(t, http.StatusOK, resp.Code)

		r3 := PerformRequest(app, "GET", "/api/v1/labels?count=15")
		val3 := gjson.Get(r3.Body.String(), `#(Name=="BatchDelete").Slug`)
		assert.Equal(t, val3.String(), "")
	})
	t.Run("NoLabelsSelected", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchLabelsDelete(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/labels/delete", `{"labels": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrNoLabelsSelected), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchLabelsDelete(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/labels/delete", `{"labels": 123}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchLabelsDelete(router)

		body := `{"labels":["` + strings.Repeat("l", int(MaxSelectionRequestBytes)) + `"]}`
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/labels/delete", body)

		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
}

func TestBatchPhotosApprove(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		// Register routes.
		GetPhoto(router)
		BatchPhotosApprove(router)

		testentity.CleanupTestResetPhotoCounts(t)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id in (?,?)", 1000026, 1000027).Error)
			require.NoError(t, entity.UnscopedDb().Save(entity.PhotoFixtures.Pointer("Photo26")).Error)
			require.NoError(t, entity.UnscopedDb().Save(entity.PhotoFixtures.Pointer("Photo27")).Error)
		})

		r := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0y50")
		assert.Equal(t, http.StatusOK, r.Code)
		val := gjson.Get(r.Body.String(), "Quality")
		assert.Equal(t, "1", val.String())
		val4 := gjson.Get(r.Body.String(), "EditedAt")
		assert.Empty(t, val4.String())

		r2 := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/approve", `{"photos": ["ps6sg6be2lvl0y50", "ps6sg6be2lvl0y90"]}`)
		val2 := gjson.Get(r2.Body.String(), "message")
		assert.Contains(t, val2.String(), "Selection approved")
		assert.Equal(t, http.StatusOK, r2.Code)

		r3 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0y50")
		assert.Equal(t, http.StatusOK, r3.Code)
		val5 := gjson.Get(r3.Body.String(), "Quality")
		assert.Equal(t, "7", val5.String())
		val6 := gjson.Get(r3.Body.String(), "EditedAt")
		assert.NotEmpty(t, val6.String())
	})
	t.Run("MissingSelection", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosApprove(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/approve", `{"photos": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosApprove(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/approve", `{"photos": 123}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

// batchDeleteTestFolder returns a new originals folder for batch delete tests and removes it,
// along with the rows of the photos created in it, when the test ends.
func batchDeleteTestFolder(t *testing.T, conf *config.Config) string {
	t.Helper()

	folder := "zz-batch-delete-" + rnd.Base36(8)
	dir := filepath.Join(conf.OriginalsPath(), folder)
	require.NoError(t, fs.MkdirAll(dir))

	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
		db := entity.UnscopedDb()
		ids := db.Table(entity.Photo{}.TableName()).Select("id").Where("photo_path = ?", folder).Session(&gorm.Session{})
		_ = db.Where("photo_id IN (?)", ids).Delete(&entity.PhotoLabel{}).Error
		_ = db.Where("photo_id IN (?)", ids).Delete(&entity.Details{}).Error
		_ = db.Where("file_name LIKE ?", folder+"/%").Delete(&entity.File{}).Error
		_ = db.Where("photo_path = ?", folder).Delete(&entity.Photo{}).Error
	})

	return folder
}

// batchDeleteAuditEntries captures audit entries until the test ends, and returns a function that lists the
// messages of those that mention folder.
func batchDeleteAuditEntries(t *testing.T, folder string) func() []string {
	t.Helper()

	hook := captureAuditLog(t)

	return func() (result []string) {
		for _, entry := range hook.AllEntries() {
			if strings.Contains(entry.Message, folder) {
				result = append(result, entry.Message)
			}
		}

		return result
	}
}

// isolateDeleteStorage points the originals and sidecar folders to temporary folders for the duration
// of a test, so a permanent delete can only remove files the test created.
func isolateDeleteStorage(t *testing.T, conf *config.Config) {
	t.Helper()

	options := *conf.Options()
	t.Cleanup(func() {
		*conf.Options() = options
		conf.Propagate()
	})
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()
	conf.Propagate()
}

// batchDeleteTestHidden marks a photo created by batchDeleteTestPhoto as hidden because of a file error.
func batchDeleteTestHidden(t *testing.T, photo *entity.Photo) {
	t.Helper()

	require.NoError(t, photo.Update("photo_quality", -1))
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_id = ?", photo.ID).
		UpdateColumn("file_error", "broken file").Error)
	require.True(t, photo.IsHidden())
}

// batchDeleteTestPhoto creates a photo with an original file in folder and returns it with the file's
// absolute path, so batch delete tests do not permanently remove shared fixtures.
func batchDeleteTestPhoto(t *testing.T, conf *config.Config, folder, name string) (*entity.Photo, string) {
	t.Helper()

	photo := &entity.Photo{
		PhotoPath:    folder,
		PhotoName:    name,
		PhotoType:    entity.MediaImage,
		PhotoQuality: 3,
	}

	require.NoError(t, photo.Create())

	fileName := filepath.Join(conf.OriginalsPath(), folder, name+".jpg")
	require.NoError(t, fs.Copy("./testdata/london_160x160.jpg", fileName, true))

	file := &entity.File{
		PhotoID:     photo.ID,
		PhotoUID:    photo.PhotoUID,
		FileName:    folder + "/" + name + ".jpg",
		FileRoot:    entity.RootOriginals,
		FileHash:    rnd.GenerateUID(entity.FileUID),
		FileType:    fs.ImageJpeg.String(),
		FileMime:    "image/jpeg",
		FilePrimary: true,
	}

	require.NoError(t, file.Create())

	return photo, fileName
}

// batchDeleteTestPhotoExists reports whether the photo is still indexed.
func batchDeleteTestPhotoExists(t *testing.T, photo *entity.Photo) bool {
	t.Helper()

	var count int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", photo.PhotoUID).Count(&count).Error)

	return count > 0
}

// assertBatchDeleteTestPhotoKept asserts that the photo, its file, and its original were left unchanged.
func assertBatchDeleteTestPhotoKept(t *testing.T, photo *entity.Photo, fileName string) {
	t.Helper()

	var result entity.Photo

	if !assert.NoError(t, entity.UnscopedDb().First(&result, "photo_uid = ?", photo.PhotoUID).Error, photo.PhotoName) {
		return
	}

	assert.Equal(t, !photo.DeletedAt.Valid, !result.DeletedAt.Valid, photo.PhotoName)
	assert.Equal(t, photo.PhotoQuality, result.PhotoQuality, photo.PhotoName)

	var files int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_id = ? AND deleted_at IS NULL", result.ID).Count(&files).Error)
	assert.EqualValues(t, 1, files, photo.PhotoName)
	assert.FileExists(t, fileName)
}

// batchDeleteGuestSession returns a session of the guest fixture that may delete pictures within its shared scope,
// with a function that lets it see hidden pictures; the auth mode and rules are restored when the test ends.
func batchDeleteGuestSession(t *testing.T, conf *config.Config) (sess *entity.Session, guest *entity.User, seeHidden func()) {
	t.Helper()

	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	guest = entity.UserFixtures.Pointer("guest")
	role := guest.AclRole()

	// grant replaces the rule of the guest role for a resource until the test ends.
	grant := func(resource acl.Resource, g acl.Grant) {
		acl.RulesMutex.Lock()
		prev, had := acl.Rules[resource][role]
		acl.Rules[resource][role] = g
		acl.RulesMutex.Unlock()
		t.Cleanup(func() {
			acl.RulesMutex.Lock()
			defer acl.RulesMutex.Unlock()

			if had {
				acl.Rules[resource][role] = prev
			} else {
				delete(acl.Rules[resource], role)
			}
		})
	}

	// CE grants deleting pictures only to roles that see the whole library, so guests are allowed to
	// delete pictures within their shared scope.
	grant(acl.ResourcePhotos, acl.Grant{acl.AccessShared: true, acl.AccessOwn: true, acl.ActionView: true, acl.ActionSearch: true, acl.ActionDelete: true})

	sess, err := entity.AddClientSession("batch-delete-guest", conf.SessionMaxAge(), "*", authn.GrantPassword, guest)
	require.NoError(t, err)
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(sess) })
	require.False(t, search.PhotoSessionSeesEverything(sess))
	require.False(t, search.SessionSeesHidden(sess))

	// With access to all files, guests see hidden pictures.
	seeHidden = func() { grant(acl.ResourceFiles, acl.Grant{acl.AccessAll: true, acl.ActionView: true}) }

	return sess, guest, seeHidden
}

func TestBatchPhotosDelete(t *testing.T) {
	testentity.CleanupTestResetPhotoCounts(t)
	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	t.Run("RequestedState", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
		normal, normalFile := batchDeleteTestPhoto(t, conf, folder, "normal")
		removed, removedFile := batchDeleteTestPhoto(t, conf, folder, "removed")
		require.NoError(t, archived.Archive())
		batchDeleteTestHidden(t, hidden)
		require.NoError(t, removed.Archive())
		require.NoError(t, removed.Update("photo_quality", -1))
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })
		uids := fmt.Sprintf(`[%q, %q, %q, %q]`, archived.PhotoUID, hidden.PhotoUID, normal.PhotoUID, removed.PhotoUID)
		audited := batchDeleteAuditEntries(t, folder)

		// Only hidden pictures are deleted when they are requested.
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": `+uids+`, "state": "hidden"}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, hidden))
		assert.NoFileExists(t, hiddenFile)
		assertBatchDeleteTestPhotoKept(t, archived, archivedFile)
		assertBatchDeleteTestPhotoKept(t, normal, normalFile)
		assertBatchDeleteTestPhotoKept(t, removed, removedFile)

		// Archived pictures are deleted by default.
		r = PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": `+uids+`}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, archived))
		assert.NoFileExists(t, archivedFile)
		assertBatchDeleteTestPhotoKept(t, normal, normalFile)
		assertBatchDeleteTestPhotoKept(t, removed, removedFile)

		// The audit entries name the requested state, archived by default.
		entries := audited()
		require.Len(t, entries, 2)
		assert.True(t, strings.HasSuffix(entries[0], "state hidden"), entries[0])
		assert.True(t, strings.HasSuffix(entries[1], "state archived"), entries[1])
	})
	t.Run("ArchivedByDefault", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
		require.NoError(t, archived.Archive())
		batchDeleteTestHidden(t, hidden)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })

		// A selection that still holds hidden pictures deletes only the archived ones.
		for _, state := range []string{"", `, "state": ""`, `, "state": null`, `, "state": "archived"`} {
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q]%s}`, hidden.PhotoUID, state))
			assert.Equal(t, http.StatusBadRequest, r.Code)
			assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())
		}

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q, %q]}`, archived.PhotoUID, hidden.PhotoUID))
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, archived))
		assert.NoFileExists(t, archivedFile)
		assertBatchDeleteTestPhotoKept(t, hidden, hiddenFile)
	})
	t.Run("InvalidState", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, archived.Archive())
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })

		for _, body := range []string{
			fmt.Sprintf(`{"photos": [%q], "state": "removed"}`, archived.PhotoUID),
			`{"all": true, "state": "hidden"}`,
		} {
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", body)
			assert.Equal(t, http.StatusBadRequest, r.Code, body)
			assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), body)
		}

		assertBatchDeleteTestPhotoKept(t, archived, archivedFile)
	})
	t.Run("HiddenWithArchiveEnabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
		batchDeleteTestHidden(t, hidden)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true })

		// While pictures can be archived, hidden pictures are not deleted.
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q], "state": "hidden"}`, hidden.PhotoUID))
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())
		assertBatchDeleteTestPhotoKept(t, hidden, hiddenFile)
	})
	t.Run("HiddenRequestedArchivedSelected", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, archived.Archive())
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })

		// A selection that holds only archived pictures has nothing to delete for a hidden request.
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q], "state": "hidden"}`, archived.PhotoUID))
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())
		assertBatchDeleteTestPhotoKept(t, archived, archivedFile)
	})
	t.Run("HiddenDeleteDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
		batchDeleteTestHidden(t, hidden)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false; f.Delete = false })

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q], "state": "hidden"}`, hidden.PhotoUID))
		assert.Equal(t, http.StatusForbidden, r.Code)
		assertBatchDeleteTestPhotoKept(t, hidden, hiddenFile)
	})
	t.Run("SharedScope", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })
		sess, guest, seeHidden := batchDeleteGuestSession(t, conf)

		folder := batchDeleteTestFolder(t, conf)
		ownArchived, ownArchivedFile := batchDeleteTestPhoto(t, conf, folder, "own-archived")
		ownHidden, ownHiddenFile := batchDeleteTestPhoto(t, conf, folder, "own-hidden")
		otherArchived, otherArchivedFile := batchDeleteTestPhoto(t, conf, folder, "other-archived")
		otherHidden, otherHiddenFile := batchDeleteTestPhoto(t, conf, folder, "other-hidden")
		for _, p := range []*entity.Photo{ownArchived, ownHidden} {
			require.NoError(t, p.Update("created_by", guest.UserUID))
		}
		require.NoError(t, ownArchived.Archive())
		require.NoError(t, otherArchived.Archive())
		batchDeleteTestHidden(t, ownHidden)
		batchDeleteTestHidden(t, otherHidden)

		uids := fmt.Sprintf(`[%q, %q, %q, %q]`, ownArchived.PhotoUID, ownHidden.PhotoUID, otherArchived.PhotoUID, otherHidden.PhotoUID)

		// Record which state the re-check of each row selects.
		var rechecked []string
		orig := deletablePhoto
		deletablePhoto = func(id uint, cond string) (*entity.Photo, error) {
			rechecked = append(rechecked, cond)
			return orig(id, cond)
		}
		t.Cleanup(func() { deletablePhoto = orig })

		// Guests do not see hidden pictures, so a hidden request is refused and only their own archived picture is deleted.
		require.False(t, search.SessionSeesHidden(sess))
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": `+uids+`, "state": "hidden"}`, sess.AuthToken())
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": `+uids+`}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, ownArchived))
		assert.NoFileExists(t, ownArchivedFile)
		assertBatchDeleteTestPhotoKept(t, ownHidden, ownHiddenFile)
		assertBatchDeleteTestPhotoKept(t, otherArchived, otherArchivedFile)
		assertBatchDeleteTestPhotoKept(t, otherHidden, otherHiddenFile)
		assert.Equal(t, []string{entity.PhotoArchivedCond}, rechecked)

		// With access to all files, guests see hidden pictures and may delete their own.
		seeHidden()
		require.True(t, search.SessionSeesHidden(sess))

		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": `+uids+`, "state": "hidden"}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, ownHidden))
		assert.NoFileExists(t, ownHiddenFile)
		assert.Equal(t, []string{entity.PhotoArchivedCond, entity.PhotoHiddenCond}, rechecked)
		assertBatchDeleteTestPhotoKept(t, otherArchived, otherArchivedFile)
		assertBatchDeleteTestPhotoKept(t, otherHidden, otherHiddenFile)
	})
	t.Run("DeleteDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, fileName := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, photo.Archive())
		setFeatures(t, func(f *customize.FeatureSettings) { f.Delete = false })

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID))
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())

		assert.True(t, batchDeleteTestPhotoExists(t, photo))
		assert.FileExists(t, fileName)
	})
	t.Run("ArchiveDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, fileName := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, photo.Archive())
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.False(t, batchDeleteTestPhotoExists(t, photo))
		assert.NoFileExists(t, fileName)
	})
	t.Run("ErrNoItemsSelected", func(t *testing.T) {
		app, router, _ := NewApiTest()
		BatchPhotosDelete(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/delete", `{"photos": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("NoneArchived", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo1, file1 := batchDeleteTestPhoto(t, conf, folder, "visible1")
		photo2, file2 := batchDeleteTestPhoto(t, conf, folder, "visible2")

		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q, %q]}`, photo1.PhotoUID, photo2.PhotoUID))
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())

		assertBatchDeleteTestPhotoKept(t, photo1, file1)
		assertBatchDeleteTestPhotoKept(t, photo2, file2)
	})
	t.Run("Mixed", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		visible, visibleFile := batchDeleteTestPhoto(t, conf, folder, "visible")
		require.NoError(t, archived.Archive())

		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q, %q]}`, visible.PhotoUID, archived.PhotoUID))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, i18n.Msg(i18n.MsgPermanentlyDeleted), gjson.Get(r.Body.String(), "message").String())

		assert.False(t, batchDeleteTestPhotoExists(t, archived))
		assert.NoFileExists(t, archivedFile)
		assertBatchDeleteTestPhotoKept(t, visible, visibleFile)
	})
	t.Run("AllArchived", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo1, file1 := batchDeleteTestPhoto(t, conf, folder, "archived1")
		photo2, file2 := batchDeleteTestPhoto(t, conf, folder, "archived2")
		require.NoError(t, photo1.Archive())
		require.NoError(t, photo2.Archive())

		// The archive also lists pictures with the lowest quality score.
		require.NoError(t, photo2.Update("photo_quality", 0))

		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q, %q]}`, photo1.PhotoUID, photo2.PhotoUID))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, i18n.Msg(i18n.MsgPermanentlyDeleted), gjson.Get(r.Body.String(), "message").String())

		assert.False(t, batchDeleteTestPhotoExists(t, photo1))
		assert.False(t, batchDeleteTestPhotoExists(t, photo2))
		assert.NoFileExists(t, file1)
		assert.NoFileExists(t, file2)
	})
	t.Run("OtherSelectionFields", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		selected, selectedFile := batchDeleteTestPhoto(t, conf, folder, "selected")
		labelArchived, labelArchivedFile := batchDeleteTestPhoto(t, conf, folder, "label-archived")
		labelVisible, labelVisibleFile := batchDeleteTestPhoto(t, conf, folder, "label-visible")
		albumVisible, albumVisibleFile := batchDeleteTestPhoto(t, conf, folder, "album-visible")

		label := entity.NewLabel("Batch Delete "+rnd.Base36(8), 0)
		require.NoError(t, label.Create())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(label).Error })

		for _, p := range []*entity.Photo{labelArchived, labelVisible} {
			require.NoError(t, entity.NewPhotoLabel(p.ID, label.ID, 0, entity.SrcManual).Create())
		}

		album := entity.NewAlbum("Batch Delete "+rnd.Base36(8), entity.AlbumManual)
		require.NoError(t, album.Create())
		t.Cleanup(func() {
			_ = entity.UnscopedDb().Where("album_uid = ?", album.AlbumUID).Delete(&entity.PhotoAlbum{}).Error
			_ = entity.UnscopedDb().Delete(album).Error
		})
		require.NoError(t, entity.NewPhotoAlbum(albumVisible.PhotoUID, album.AlbumUID).Create())

		require.NoError(t, labelArchived.Archive())

		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/delete",
			fmt.Sprintf(`{"photos": [%q], "labels": [%q], "albums": [%q]}`, selected.PhotoUID, label.LabelUID, album.AlbumUID))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, i18n.Msg(i18n.MsgPermanentlyDeleted), gjson.Get(r.Body.String(), "message").String())

		assert.False(t, batchDeleteTestPhotoExists(t, labelArchived))
		assert.NoFileExists(t, labelArchivedFile)

		for p, fileName := range map[*entity.Photo]string{selected: selectedFile, labelVisible: labelVisibleFile, albumVisible: albumVisibleFile} {
			assertBatchDeleteTestPhotoKept(t, p, fileName)
		}

		var labels, albums int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoLabel{}).Where("photo_id = ? AND label_id = ?", labelVisible.ID, label.ID).Count(&labels).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("photo_uid = ? AND album_uid = ? AND hidden = FALSE", albumVisible.PhotoUID, album.AlbumUID).Count(&albums).Error)
		assert.EqualValues(t, 1, labels)
		assert.EqualValues(t, 1, albums)
	})
	t.Run("Removed", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		removed, removedFile := batchDeleteTestPhoto(t, conf, folder, "removed")
		require.NoError(t, removed.Archive())
		require.NoError(t, removed.Update("photo_quality", -1))

		r := PerformRequestWithBody(app, "POST", "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q]}`, removed.PhotoUID))
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())

		assertBatchDeleteTestPhotoKept(t, removed, removedFile)
	})
}

func TestDeletePhotosPermanently(t *testing.T) {
	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	t.Run("StaleSelection", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		restored, restoredFile := batchDeleteTestPhoto(t, conf, folder, "restored")
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, restored.Archive())
		require.NoError(t, archived.Archive())

		// Keep the photos as they were selected, then restore one of them.
		selected := entity.Photos{new(entity.Photo), new(entity.Photo)}
		*selected[0], *selected[1] = *restored, *archived
		require.NoError(t, restored.Restore())

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		deleted, numFiles := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), selected, deleteArchived, form.StateArchived)

		require.Len(t, deleted, 1)
		assert.Equal(t, archived.PhotoUID, deleted[0].PhotoUID)
		assert.Equal(t, 1, numFiles)
		assert.False(t, batchDeleteTestPhotoExists(t, archived))
		assert.NoFileExists(t, archivedFile)
		assertBatchDeleteTestPhotoKept(t, restored, restoredFile)
	})
	t.Run("CurrentRow", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		renamed, oldFile := batchDeleteTestPhoto(t, conf, folder, "old")
		require.NoError(t, renamed.Archive())
		selected := entity.Photos{new(entity.Photo)}
		*selected[0] = *renamed

		// Rename the selected photo and add another one with its former name and a sidecar file.
		require.NoError(t, renamed.Update("photo_name", "renamed"))
		renamedFile := filepath.Join(conf.OriginalsPath(), folder, "renamed.jpg")
		require.NoError(t, os.Rename(oldFile, renamedFile))
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_id = ?", renamed.ID).
			UpdateColumn("file_name", folder+"/renamed.jpg").Error)
		other, otherFile := batchDeleteTestPhoto(t, conf, folder, "old")
		yamlFile, _, err := other.YamlFileName(conf.OriginalsPath(), conf.SidecarPath())
		require.NoError(t, err)
		require.NoError(t, fs.WriteString(yamlFile, "Title: Other\n"))
		t.Cleanup(func() { _ = os.Remove(yamlFile) })

		audit := batchDeleteAuditEntries(t, folder)

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		deleted, _ := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), selected, deleteArchived, form.StateArchived)

		require.Len(t, deleted, 1)
		assert.Equal(t, "renamed", deleted[0].PhotoName)

		// The audit entry names the path of the photo that is deleted and the requested state.
		audited := audit()
		require.Len(t, audited, 1)
		assert.Equal(t, "audit: 192.0.2.1 › 'alice' › delete › "+folder+"/renamed* › state archived", audited[0])
		assert.False(t, batchDeleteTestPhotoExists(t, renamed))
		assert.NoFileExists(t, renamedFile)
		assert.FileExists(t, yamlFile)
		assertBatchDeleteTestPhotoKept(t, other, otherFile)
	})
	t.Run("AuditSpecialCharacters", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, _ := batchDeleteTestPhoto(t, conf, folder, "100%d › x")
		require.NoError(t, photo.Archive())
		audit := batchDeleteAuditEntries(t, folder)

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		deleted, _ := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), entity.Photos{photo}, deleteArchived, form.StateAny)
		require.Len(t, deleted, 1)

		// A percent sign is logged literally, and a field separator only inside the quoted path.
		audited := audit()
		require.Len(t, audited, 1)
		assert.Equal(t, "audit: 192.0.2.1 › 'alice' › delete › '"+folder+"/100%d › x*' › state any", audited[0])
	})
	t.Run("Removed", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		removed, removedFile := batchDeleteTestPhoto(t, conf, folder, "removed")
		require.NoError(t, removed.Archive())
		selected := entity.Photos{new(entity.Photo)}
		*selected[0] = *removed
		require.NoError(t, removed.Update("photo_quality", -1))

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		deleted, numFiles := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), selected, deleteArchived, form.StateArchived)

		assert.Empty(t, deleted)
		assert.Equal(t, 0, numFiles)
		assertBatchDeleteTestPhotoKept(t, removed, removedFile)
	})
	t.Run("ArchivedNotRequested", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, fileName := batchDeleteTestPhoto(t, conf, folder, "archived")
		batchDeleteTestHidden(t, photo)
		selected := entity.Photos{new(entity.Photo)}
		*selected[0] = *photo

		// The selected photo was hidden; its current row is archived.
		require.NoError(t, photo.Update("photo_quality", 3))
		require.NoError(t, photo.Archive())

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		deleted, numFiles := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), selected, deleteHidden, form.StateHidden)
		assert.Empty(t, deleted)
		assert.Equal(t, 0, numFiles)
		assertBatchDeleteTestPhotoKept(t, photo, fileName)

		deleted, _ = deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), selected, deleteArchived, form.StateArchived)
		require.Len(t, deleted, 1)
		assert.False(t, batchDeleteTestPhotoExists(t, photo))
		assert.NoFileExists(t, fileName)
	})
	t.Run("HiddenNotRequested", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, fileName := batchDeleteTestPhoto(t, conf, folder, "hidden")
		require.NoError(t, photo.Archive())
		selected := entity.Photos{new(entity.Photo)}
		*selected[0] = *photo

		// The selected photo was archived; its current row is hidden.
		require.NoError(t, photo.Restore())
		batchDeleteTestHidden(t, photo)

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		deleted, numFiles := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), selected, deleteArchived, form.StateArchived)
		assert.Empty(t, deleted)
		assert.Equal(t, 0, numFiles)
		assertBatchDeleteTestPhotoKept(t, photo, fileName)

		deleted, _ = deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), selected, deleteHidden, form.StateHidden)
		require.Len(t, deleted, 1)
		assert.False(t, batchDeleteTestPhotoExists(t, photo))
		assert.NoFileExists(t, fileName)
	})
	t.Run("ReadError", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		first, firstFile := batchDeleteTestPhoto(t, conf, folder, "first")
		second, secondFile := batchDeleteTestPhoto(t, conf, folder, "second")
		require.NoError(t, first.Archive())
		require.NoError(t, second.Archive())

		// Fail reading the first photo; the second must not be reached either.
		calls := 0
		orig := deletablePhoto
		deletablePhoto = func(id uint, cond string) (*entity.Photo, error) {
			calls++
			return nil, errors.New("read failed")
		}
		t.Cleanup(func() { deletablePhoto = orig })

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		deleted, numFiles := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), entity.Photos{first, second}, deleteArchived, form.StateArchived)

		assert.Empty(t, deleted)
		assert.Equal(t, 0, numFiles)
		assert.Equal(t, 1, calls)
		assertBatchDeleteTestPhotoKept(t, first, firstFile)
		assertBatchDeleteTestPhotoKept(t, second, secondFile)
	})
	t.Run("Empty", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		deleted, numFiles := deletePhotosPermanently(c, entity.SessionFixtures.Pointer("alice"), nil, deleteArchived, form.StateArchived)
		assert.Empty(t, deleted)
		assert.Equal(t, 0, numFiles)
	})
}
