package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/pkg/i18n"
)

func TestGetAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetAlbum(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8")
		val := gjson.Get(r.Body.String(), "Slug")
		assert.Equal(t, "holiday-2030", val.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("Invalid", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetAlbum(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/999000")
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, "Album not found", val.String())
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("GuestDeniedNotShared", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		GetAlbum(router)
		sessId := AuthenticateUser(t, app, router, "gandalf", "Gandalf123!")
		testentity.CleanupTestSaveUsers(t, "gandalf")
		// An album outside the guest's shared scope is reported as not found.
		r := AuthenticatedRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8", sessId)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}

func TestCreateAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "New created album", "Notes": "", "Favorite": true}`)
		val := gjson.Get(r.Body.String(), "Slug")
		assert.Equal(t, "new-created-album", val.String())
		val2 := gjson.Get(r.Body.String(), "Favorite")
		assert.Equal(t, "true", val2.String())
		uid := gjson.Get(r.Body.String(), "UID").String()
		assert.NotEmpty(t, uid)
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", uid).Error) })
		assert.Equal(t, "/api/v1/albums/"+uid, r.Header().Get("Location"))
		assert.Equal(t, http.StatusCreated, r.Code)
	})
	t.Run("Invalid", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": 333, "Description": "Created via unit test", "Notes": "", "Favorite": true}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateAlbum(router)
		body := `{"Title":"` + strings.Repeat("a", 300*1024) + `"}`
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums", body)
		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
}
func TestUpdateAlbum(t *testing.T) {
	testentity.CleanupTestSaveAlbums(t, "christmas2030")
	app, router, _ := NewApiTest()
	CreateAlbum(router)
	r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "Update", "Description": "To be updated", "Notes": "", "Favorite": true}`)
	assert.Equal(t, http.StatusCreated, r.Code)
	uid := gjson.Get(r.Body.String(), "UID").String()
	assert.NotEmpty(t, uid)
	t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", uid).Error) })
	assert.Equal(t, "/api/v1/albums/"+uid, r.Header().Get("Location"))

	t.Run("Successful", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbum(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, `{"Title": "Updated01", "Notes": "", "Favorite": false}`)
		val := gjson.Get(r.Body.String(), "Slug")
		assert.Equal(t, "updated01", val.String())
		val2 := gjson.Get(r.Body.String(), "Favorite")
		assert.Equal(t, "false", val2.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("Cover", func(t *testing.T) {
		// The web UI sets a cover to the hash of one of a picture's files.
		app, router, _ := NewApiTest()
		UpdateAlbum(router)
		hash := entity.FileFixtures.Get("exampleFileName.jpg").FileHash

		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, `{"Thumb": "`+hash+`", "ThumbSrc": "manual"}`)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, hash, gjson.Get(r.Body.String(), "Thumb").String())

		// The hash of a file that is not primary, such as a RAW original, is a cover as well.
		raw := entity.FileFixtures.Get("exampleDNGFile.dng")
		require.False(t, raw.FilePrimary)
		r = PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, `{"Thumb": "`+raw.FileHash+`", "ThumbSrc": "manual"}`)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, raw.FileHash, gjson.Get(r.Body.String(), "Thumb").String())

		r = PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, `{"Thumb": "`+hash+`", "ThumbSrc": "manual"}`)
		require.Equal(t, http.StatusOK, r.Code)

		for _, thumb := range []string{"thumb.jpg", strings.Repeat("0", 40)} {
			r = PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, `{"Thumb": "`+thumb+`", "ThumbSrc": "manual"}`)
			assert.Equal(t, http.StatusBadRequest, r.Code, thumb)
		}

		assert.Equal(t, hash, entity.FindAlbum(entity.Album{AlbumUID: uid}).Thumb)
	})
	t.Run("KeepsLegacyOrder", func(t *testing.T) {
		fixture := entity.AlbumFixtures.Get("christmas2030")
		t.Cleanup(func() {
			_ = entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", fixture.AlbumUID).
				UpdateColumns(entity.Values{"album_title": fixture.AlbumTitle, "album_slug": fixture.AlbumSlug, "album_order": fixture.AlbumOrder}).Error
			entity.FlushAlbumCache()
		})

		// Stores a legacy order, which an album keeps until the order itself is changed.
		require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", fixture.AlbumUID).
			UpdateColumn("album_order", "oldest").Error)
		entity.FlushAlbumCache()

		app, router, _ := NewApiTest()
		UpdateAlbum(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+fixture.AlbumUID, `{"Title": "Christmas 2030 Renamed"}`)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "oldest", gjson.Get(r.Body.String(), "Order").String())
		assert.Equal(t, "oldest", entity.FindAlbum(entity.Album{AlbumUID: fixture.AlbumUID}).AlbumOrder)

		r = PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+fixture.AlbumUID, `{"Order": "title-asc"}`)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "title", gjson.Get(r.Body.String(), "Order").String())
	})
	t.Run("PublishesEvent", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbum(router)

		sub := event.Subscribe("albums.updated")
		t.Cleanup(func() { event.Unsubscribe(sub) })

		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, `{"Description": "Event"}`)
		require.Equal(t, http.StatusOK, r.Code)

		select {
		case msg := <-sub.Receiver:
			assert.Equal(t, event.Data{"entities": []string{uid}}, msg.Fields)
		case <-time.After(2 * time.Second):
			t.Fatal("expected an albums.updated event")
		}
	})
	t.Run("TypeIgnored", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbum(router)

		for _, albumType := range []string{"moment", "calendar"} {
			r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, `{"Title": "Updated02", "Type": "`+albumType+`"}`)
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Equal(t, "album", gjson.Get(r.Body.String(), "Type").String(), albumType)
			assert.Equal(t, "Updated02", gjson.Get(r.Body.String(), "Title").String())

			found := entity.FindAlbum(entity.Album{AlbumUID: uid})
			require.NotNil(t, found)
			assert.Equal(t, "album", found.AlbumType, albumType)
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbum(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums"+uid, `{"Title": 333, "Description": "Created via unit test", "Notes": "", "Favorite": true}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbum(router)
		body := `{"Title":"` + strings.Repeat("a", 300*1024) + `"}`
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/"+uid, body)
		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbum(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/xxx", `{"Title": "Update03", "Description": "Created via unit test", "Notes": "", "Favorite": true}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, "Album not found", val.String())
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}
func TestDeleteAlbum(t *testing.T) {
	createApp, createRouter, _ := NewApiTest()
	CreateAlbum(createRouter)
	createResp := PerformRequestWithBody(createApp, "POST", "/api/v1/albums", `{"Title": "Delete", "Description": "To be deleted", "Notes": "", "Favorite": true}`)
	assert.Equal(t, http.StatusCreated, createResp.Code)
	albumUid := gjson.Get(createResp.Body.String(), "UID").String()
	assert.NotEmpty(t, albumUid)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", albumUid).Error)
	})
	assert.Equal(t, "/api/v1/albums/"+albumUid, createResp.Header().Get("Location"))

	t.Run("ExistingAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteAlbum(router)
		r := PerformRequest(app, "DELETE", "/api/v1/albums/"+albumUid)
		assert.Equal(t, http.StatusOK, r.Code)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", albumUid).Error)
		})
		val := gjson.Get(r.Body.String(), "Slug")
		assert.Equal(t, "delete", val.String())
		SearchAlbums(router)
		r2 := PerformRequest(app, "GET", "/api/v1/albums/"+albumUid)
		assert.Equal(t, http.StatusNotFound, r2.Code)
	})
	t.Run("NotExistingAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteAlbum(router)
		r := PerformRequest(app, "DELETE", "/api/v1/albums/999000")
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, "Album not found", val.String())
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("ExistingMoment", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteAlbum(router)
		r := PerformRequest(app, "DELETE", "/api/v1/albums/as6sg6bipotaaj10")
		assert.Equal(t, http.StatusOK, r.Code)
		testentity.CleanupTestSaveAlbums(t, "mexico")
		val := gjson.Get(r.Body.String(), "Slug")
		assert.Equal(t, "mexico", val.String())
		SearchAlbums(router)
		r2 := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bipotaaj10")
		assert.Equal(t, http.StatusNotFound, r2.Code)
	})
	t.Run("ForceDeleteManualAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateAlbum(router)
		DeleteAlbum(router)

		r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "ForceDelete", "Favorite": false}`)
		assert.Equal(t, http.StatusCreated, r.Code)
		uid := gjson.Get(r.Body.String(), "UID").String()
		slug := gjson.Get(r.Body.String(), "Slug").String()

		delResp := PerformRequest(app, "DELETE", "/api/v1/albums/"+uid+"?force=true")
		assert.Equal(t, http.StatusOK, delResp.Code)

		recreateResp := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "ForceDelete", "Favorite": false}`)
		assert.Equal(t, http.StatusCreated, recreateResp.Code)
		newUID := gjson.Get(recreateResp.Body.String(), "UID").String()
		newSlug := gjson.Get(recreateResp.Body.String(), "Slug").String()
		assert.NotEmpty(t, newUID)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", newUID).Error)
		})
		assert.Equal(t, "/api/v1/albums/"+newUID, recreateResp.Header().Get("Location"))

		assert.NotEmpty(t, uid)
		assert.NotEmpty(t, newUID)
		assert.NotEqual(t, uid, newUID)
		assert.Equal(t, slug, newSlug)
	})
}

func TestLikeAlbum(t *testing.T) {
	t.Run("NotExistingAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()

		LikeAlbum(router)

		r := PerformRequest(app, "POST", "/api/v1/albums/xxx/like")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("ExistingAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()

		LikeAlbum(router)
		r := PerformRequest(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/like")
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(entity.Album{}).Where("album_uid = 'as6sg6bxpogaaba7'").UpdateColumn("album_favorite", false).Error)
		})
		assert.Equal(t, http.StatusOK, r.Code)
		GetAlbum(router)
		r2 := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba7")
		val := gjson.Get(r2.Body.String(), "Favorite")
		assert.Equal(t, "true", val.String())
	})
}

func TestDislikeAlbum(t *testing.T) {
	t.Run("NotExistingAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()

		DislikeAlbum(router)

		r := PerformRequest(app, "DELETE", "/api/v1/albums/5678/like")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("ExistingAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()

		DislikeAlbum(router)

		r := PerformRequest(app, "DELETE", "/api/v1/albums/as6sg6bxpogaaba8/like")
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(entity.Album{}).Where("album_uid = 'as6sg6bxpogaaba8'").UpdateColumn("album_favorite", true).Error)
		})
		assert.Equal(t, http.StatusOK, r.Code)
		GetAlbum(router)
		r2 := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8")
		val := gjson.Get(r2.Body.String(), "Favorite")
		assert.Equal(t, "false", val.String())
	})
}

func TestAddPhotosToAlbum(t *testing.T) {
	app, router, _ := NewApiTest()
	CreateAlbum(router)
	r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "Add photos", "Description": "", "Notes": "", "Favorite": true}`)
	assert.Equal(t, http.StatusCreated, r.Code)
	uid := gjson.Get(r.Body.String(), "UID").String()
	assert.NotEmpty(t, uid)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", uid).Error)
	})
	testentity.CleanupTestResetPhotoCounts(t)
	assert.Equal(t, "/api/v1/albums/"+uid, r.Header().Get("Location"))

	t.Run("AddMultiplePhotos", func(t *testing.T) {
		app, router, _ := NewApiTest()
		AddPhotosToAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/photos", `{"photos": ["ps6sg6be2lvl0y12", "ps6sg6be2lvl0y11"]}`)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid = ?", uid).Error)
		})
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, i18n.Msg(i18n.MsgChangesSaved), val.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("AddSinglePhoto", func(t *testing.T) {
		app, router, _ := NewApiTest()
		AddPhotosToAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/photos", `{"photos": ["ps6sg6be2lvl0y12"]}`)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid = ?", uid).Error)
		})
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, i18n.Msg(i18n.MsgChangesSaved), val.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("AddToFilterAlbum", func(t *testing.T) {
		// An album with a filter stores no entry for an added picture and reports none as added.
		const filterAlbumUID = "as6sg6bipotaajfa" // "cows" moment album
		const reviewPhotoUID = "ps6sg6be2lvl0y50" // "Photo27", in review
		before, err := query.PhotoByUID(reviewPhotoUID)
		require.NoError(t, err)
		require.Less(t, before.PhotoQuality, 3)
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Where("album_uid = ? AND photo_uid = ?", filterAlbumUID, reviewPhotoUID).Delete(&entity.PhotoAlbum{}).Error)
		})
		app, router, _ := NewApiTest()
		AddPhotosToAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+filterAlbumUID+"/photos", `{"photos": ["`+reviewPhotoUID+`"]}`)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, gjson.Get(r.Body.String(), "added").Array())
		var count int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("album_uid = ? AND photo_uid = ?", filterAlbumUID, reviewPhotoUID).Count(&count).Error)
		assert.Zero(t, count)
		after, err := query.PhotoByUID(reviewPhotoUID)
		require.NoError(t, err)
		assert.Equal(t, before.PhotoQuality, after.PhotoQuality)
	})
	t.Run("AddPhotoFromReview", func(t *testing.T) {
		p, err := query.PhotoByUID("ps6sg6byk7wrbk44")

		if err != nil {
			t.Fatal(err)
		}

		assert.Less(t, p.PhotoQuality, 3)

		app, router, _ := NewApiTest()
		AddPhotosToAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/photos", `{"photos": ["ps6sg6byk7wrbk44"]}`)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid = ?", uid).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{}, "photo_id = ?", 1000052).Error)
			require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", 1000052).UpdateColumns(entity.Values{"photo_quality": 1, "edited_at": nil}).Error)
		})
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, i18n.Msg(i18n.MsgChangesSaved), val.String())
		assert.Equal(t, http.StatusOK, r.Code)

		p, err = query.PhotoByUID("ps6sg6byk7wrbk44")

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, p.PhotoQuality, 3)
	})
	t.Run("NoPhotosSelected", func(t *testing.T) {
		app, router, _ := NewApiTest()
		AddPhotosToAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/photos", `{"photos": []}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("Invalid", func(t *testing.T) {
		app, router, _ := NewApiTest()
		AddPhotosToAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/photos", `{"photos": [123, "ps6sg6be2lvl0yxx"]}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		AddPhotosToAlbum(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/xxx/photos", `{"photos": ["ps6sg6be2lvl0yxx"]}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}

func TestRemovePhotosFromAlbum(t *testing.T) {
	app, router, _ := NewApiTest()

	// Register routes.
	CreateAlbum(router)
	AddPhotosToAlbum(router)

	r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "Remove photos", "Description": "", "Notes": "", "Favorite": true}`)
	assert.Equal(t, http.StatusCreated, r.Code)
	uid := gjson.Get(r.Body.String(), "UID").String()
	assert.NotEmpty(t, uid)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", uid).Error)
	})
	assert.Equal(t, "/api/v1/albums/"+uid, r.Header().Get("Location"))

	r2 := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/photos", `{"photos": ["ps6sg6be2lvl0y12", "ps6sg6be2lvl0y11"]}`)
	assert.Equal(t, http.StatusOK, r2.Code)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid = ?", uid).Error)
	})

	t.Run("RemoveMultiplePhotos", func(t *testing.T) {
		app, router, _ := NewApiTest()
		RemovePhotosFromAlbum(router)
		r := PerformRequestWithBody(app, "DELETE", "/api/v1/albums/"+uid+"/photos", `{"photos": ["ps6sg6be2lvl0y12", "ps6sg6be2lvl0y11"]}`)
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, i18n.Msg(i18n.MsgChangesSaved), val.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("RemoveSinglePhoto", func(t *testing.T) {
		app, router, _ := NewApiTest()
		RemovePhotosFromAlbum(router)
		r := PerformRequestWithBody(app, "DELETE", "/api/v1/albums/"+uid+"/photos", `{"photos": ["ps6sg6be2lvl0y12"]}`)
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, i18n.Msg(i18n.MsgChangesSaved), val.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("NoPhotosSelected", func(t *testing.T) {
		app, router, _ := NewApiTest()
		RemovePhotosFromAlbum(router)
		r := PerformRequestWithBody(app, "DELETE", "/api/v1/albums/as6sg6bxpogaaba7/photos", `{"photos": []}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, "No items selected", val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("Invalid", func(t *testing.T) {
		app, router, _ := NewApiTest()
		RemovePhotosFromAlbum(router)
		r := PerformRequestWithBody(app, "DELETE", "/api/v1/albums/"+uid+"/photos", `{"photos": [123, "ps6sg6be2lvl0yxx"]}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("AlbumNotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		RemovePhotosFromAlbum(router)
		r := PerformRequestWithBody(app, "DELETE", "/api/v1/albums/xxx/photos", `{"photos": ["ps6sg6be2lvl0yxx"]}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}

func TestCloneAlbums(t *testing.T) {
	app, router, _ := NewApiTest()
	CreateAlbum(router)
	r := PerformRequestWithBody(app, "POST", "/api/v1/albums", `{"Title": "Clone Source", "Description": "To be cloned", "Notes": "", "Favorite": true}`)
	assert.Equal(t, http.StatusCreated, r.Code)
	uid := gjson.Get(r.Body.String(), "UID").String()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", uid).Error)
	})

	t.Run("CloneEmptyAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CloneAlbums(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/clone", `{"albums": ["`+uid+`"]}`)
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, "Album contents cloned", val.String())
		assert.Equal(t, http.StatusOK, r.Code)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid = ?", gjson.Get(r.Body.String(), "added.0.AlbumUID").String()).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", gjson.Get(r.Body.String(), "added.0.AlbumUID").String()).Error)
		})
	})
	t.Run("CloneAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CloneAlbums(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba9/clone", `{"albums": ["as6sg6bxpogaaba9"]}`)
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, "Album contents cloned", val.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("CloneMoment", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CloneAlbums(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bipotaah64/clone", `{"albums": ["as6sg6bipotaah64"]}`)
		val := gjson.Get(r.Body.String(), "message")
		assert.Equal(t, "Album contents cloned", val.String())
		assert.Equal(t, http.StatusOK, r.Code)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoAlbum{}, "album_uid = ?", gjson.Get(r.Body.String(), "added.0.AlbumUID").String()).Error)
		})
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CloneAlbums(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/123/clone", `{albums: ["123"]}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("BadRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CloneAlbums(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/"+uid+"/clone", `{albums: ["`+uid+`"]}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, "Unable to do that", val.String())
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}
