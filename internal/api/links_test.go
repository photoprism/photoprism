package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/i18n"
)

func TestCreateAlbumLink(t *testing.T) {
	t.Run("ShareDisabled", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateAlbumLink(router)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Share = false })

		before := len(entity.FindLinks("", "as6sg6bxpogaaba7"))
		resp := PerformRequestWithBody(app, http.MethodPost, "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0}`)
		assert.Equal(t, http.StatusForbidden, resp.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(resp.Body.String(), "error").String())
		assert.Len(t, entity.FindLinks("", "as6sg6bxpogaaba7"), before)
	})
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		var link entity.Link

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`)

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		if err := json.Unmarshal(resp.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, link.LinkUID)
		assert.NotEmpty(t, link.ShareUID)
		assert.NotEmpty(t, link.LinkToken)
		assert.Equal(t, 0, link.LinkExpires)
	})
	t.Run("IgnoresPassword", func(t *testing.T) {
		app, router, _ := NewApiTest()

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "stray-key").Error)
		})

		resp := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Password": "foobar", "Slug": "Stray Key", "Expires": 3600}`)

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		uid := gjson.Get(resp.Body.String(), "UID").String()
		assert.NotEmpty(t, uid)
		assert.Equal(t, "stray-key", gjson.Get(resp.Body.String(), "Slug").String())
		assert.Equal(t, int64(3600), gjson.Get(resp.Body.String(), "Expires").Int())
		assert.False(t, gjson.Get(resp.Body.String(), "VerifyPassword").Exists())
		assert.NotNil(t, entity.FindLink(uid))
		assert.Nil(t, entity.FindPassword(uid))
	})
	t.Run("UserPasswordAdmin", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")

		var link entity.Link

		CreateAlbumLink(router)
		testentity.CleanupTestUsersClearLoginAt(t, 5)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := AuthenticatedRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`, sessId)

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		if err := json.Unmarshal(resp.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, link.LinkUID)
		assert.NotEmpty(t, link.ShareUID)
		assert.NotEmpty(t, link.LinkToken)
		assert.Equal(t, 0, link.LinkExpires)
	})
	t.Run("UserPasswordGuest", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "gandalf", "Gandalf123!")

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.User{}).Where("id = ?", 10000028).UpdateColumn("login_at", entity.UserFixtures.Get("gandalf").LoginAt).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := AuthenticatedRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`, sessId)

		if resp.Code != http.StatusForbidden {
			t.Fatal(resp.Body.String())
		}

		val := gjson.Get(resp.Body.String(), "error")
		assert.Equal(t, "Permission denied", val.String())
	})
	t.Run("AliceAppPassword", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		var link entity.Link

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.SessionFixtures.Pointer("alice_app_password_full_access")).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := AuthenticatedRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`, "X3B6IU-hfeLG5-HpVxkT-ctCY3M")

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		if err := json.Unmarshal(resp.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, link.LinkUID)
		assert.NotEmpty(t, link.ShareUID)
		assert.NotEmpty(t, link.LinkToken)
		assert.Equal(t, 0, link.LinkExpires)
	})
	t.Run("UlfAppPassword", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		var link entity.Link

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.SessionFixtures.Pointer("alice_app_password_shares")).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := AuthenticatedRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`, "zlbkWC-vL4ORw-MvpDD7-mHrPW6")

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		if err := json.Unmarshal(resp.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, link.LinkUID)
		assert.NotEmpty(t, link.ShareUID)
		assert.NotEmpty(t, link.LinkToken)
		assert.Equal(t, 0, link.LinkExpires)
	})
	t.Run("AliceAppPasswordWebdav", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.SessionFixtures.Pointer("alice_app_password_webdav")).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := AuthenticatedRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`, "v2wS72-OkqEzm-MQ63Z2-TEhU0w")

		if resp.Code != http.StatusForbidden {
			t.Fatal(resp.Body.String())
		}

		val := gjson.Get(resp.Body.String(), "error")
		assert.Equal(t, "Permission denied", val.String())
	})
	t.Run("GandalfAppPasswordFullAccess", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.SessionFixtures.Pointer("gandalf_app_password_full_access")).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := AuthenticatedRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`, "5hKyGD-FZUP9p-z8dYit-SYhkGI")

		if resp.Code != http.StatusForbidden {
			t.Fatal(resp.Body.String())
		}

		val := gjson.Get(resp.Body.String(), "error")
		assert.Equal(t, "Permission denied", val.String())
	})
	t.Run("AccessToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		var link entity.Link

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.SessionFixtures.Pointer("access_token_full_access")).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		resp := AuthenticatedRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`, "8e154d323800393faf5177ce7392116feebbf674e6c2d39e")

		if resp.Code != http.StatusOK {
			t.Fatal(resp.Body.String())
		}

		if err := json.Unmarshal(resp.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, link.LinkUID)
		assert.NotEmpty(t, link.ShareUID)
		assert.NotEmpty(t, link.LinkToken)
		assert.Equal(t, 0, link.LinkExpires)
	})
	t.Run("AlbumDoesNotExist", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateAlbumLink(router)
		resp := PerformRequestWithBody(app, "POST", "/api/v1/albums/xxx/links", `{"Expires": 0, "CanEdit": true}`)

		if resp.Code != http.StatusNotFound {
			t.Fatal(resp.Body.String())
		}

		val := gjson.Get(resp.Body.String(), "error")
		assert.Equal(t, "Album not found", val.String())
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()

		CreateAlbumLink(router)

		resp := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": "abc", "CanEdit": true}`)

		if resp.Code != http.StatusBadRequest {
			t.Fatal(resp.Body.String())
		}
	})
}

func TestUpdateAlbumLink(t *testing.T) {
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "stray-key").Error)
	})

	app, router, _ := NewApiTest()

	CreateAlbumLink(router)

	r := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`)

	if r.Code != http.StatusOK {
		t.Fatal(r.Body.String())
	}
	val2 := gjson.Get(r.Body.String(), "Expires")
	assert.Equal(t, "0", val2.String())
	uid := gjson.Get(r.Body.String(), "UID").String()

	t.Run("ShareDisabled", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Share = false })

		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/albums/as6sg6bxpogaaba7/links/"+uid, `{"Expires": 8000}`)
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())

		link := entity.FindLink(uid)
		require.NotNil(t, link)
		assert.Equal(t, 0, link.LinkExpires)
	})
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/as6sg6bxpogaaba7/links/"+uid, `{"Token": "newToken", "Expires": 8000}`)
		val := gjson.Get(r.Body.String(), "Token")
		assert.Equal(t, "newtoken", val.String())
		val2 := gjson.Get(r.Body.String(), "Expires")
		assert.Equal(t, "8000", val2.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("IgnoresPassword", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/as6sg6bxpogaaba7/links/"+uid, `{"Token": "strayKey", "Slug": "Stray Key", "Expires": 7200, "Password": "1234nhfhfd"}`)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "straykey", gjson.Get(r.Body.String(), "Token").String())
		assert.Equal(t, "stray-key", gjson.Get(r.Body.String(), "Slug").String())
		assert.Equal(t, int64(7200), gjson.Get(r.Body.String(), "Expires").Int())
		assert.False(t, gjson.Get(r.Body.String(), "VerifyPassword").Exists())
		assert.Nil(t, entity.FindPassword(uid))
	})
	t.Run("InvalidToken", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/as6sg6bxpogaaba7/links/"+uid, `{"Token": "not a token!", "Expires": 8000}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("UnknownLink", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/as6sg6bxpogaaba7/links/ss6sg6bxpogaaba9", `{"Expires": 8000}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("WrongAlbum", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/as6sg6bxpogaaba8/links/"+uid, `{"Expires": 8000}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("MalformedAlbumUID", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/x/links/"+uid, `{"Token": "attacker", "Expires": 0}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("BadRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateAlbumLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/albums/as6sg6bxpogaaba7/links/"+uid, `{"Token": "newToken", "Expires": "vgft", "xxx": "xxx"}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

func TestDeleteAlbumLink(t *testing.T) {
	app, router, _ := NewApiTest()

	CreateAlbumLink(router)

	r := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`)

	if r.Code != http.StatusOK {
		t.Fatal(r.Body.String())
	}
	uid := gjson.Get(r.Body.String(), "UID").String()

	GetAlbumLinks(router)
	r2 := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba7/links")
	len := gjson.Get(r2.Body.String(), "#")

	t.Run("UnknownLink", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteAlbumLink(router)
		r := PerformRequest(app, "DELETE", "/api/v1/albums/as6sg6bxpogaaba7/links/ss6sg6bxpogaaba9")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("MalformedAlbumUID", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteAlbumLink(router)
		r := PerformRequest(app, "DELETE", "/api/v1/albums/x/links/"+uid)
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("ShareDisabled", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateAlbumLink(router)
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		existing := gjson.Get(r.Body.String(), "UID").String()

		// Existing links can still be listed and deleted while sharing is disabled.
		setFeatures(t, func(f *customize.FeatureSettings) { f.Share = false })
		GetAlbumLinks(router)
		DeleteAlbumLink(router)
		r = PerformRequest(app, http.MethodGet, "/api/v1/albums/as6sg6bxpogaaba7/links")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Contains(t, r.Body.String(), existing)
		r = PerformRequest(app, http.MethodDelete, "/api/v1/albums/as6sg6bxpogaaba7/links/"+existing)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Nil(t, entity.FindLink(existing))
	})
	t.Run("SuccessfulDeletion", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteAlbumLink(router)
		r := PerformRequest(app, "DELETE", "/api/v1/albums/as6sg6bxpogaaba7/links/"+uid)
		assert.Equal(t, http.StatusOK, r.Code)
		GetAlbumLinks(router)
		r2 := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba7/links")
		len2 := gjson.Get(r2.Body.String(), "#")
		assert.Greater(t, len.Int(), len2.Int())
	})
}

func TestGetAlbumLinks(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		CreateAlbumLink(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Link{}, "share_uid = ? and share_slug = ?", "as6sg6bxpogaaba7", "").Error)
		})

		r := PerformRequestWithBody(app, "POST", "/api/v1/albums/as6sg6bxpogaaba7/links", `{"Expires": 0, "CanEdit": true}`)

		if r.Code != http.StatusOK {
			t.Fatal(r.Body.String())
		}
		GetAlbumLinks(router)
		r2 := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba7/links")
		len := gjson.Get(r2.Body.String(), "#")
		assert.GreaterOrEqual(t, len.Int(), int64(1))
		assert.Equal(t, http.StatusOK, r2.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetAlbumLinks(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/xxx/links")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}

/*
func TestCreatePhotoLink(t *testing.T) {
	t.Run("CreateShareLink", func(t *testing.T) {
		app, router, _ := NewApiTest()

		var link entity.Link

		CreatePhotoLink(router)

		resp := PerformRequestWithBody(app, "POST", "/api/v1/photos/ps6sg6be2lvl0yh7/links", `{"Expires":0,"CanEdit":true}`)
		log.Debugf("BODY: %s", resp.Body.String())
		assert.Equal(t, http.StatusOK, resp.Code)

		if err := json.Unmarshal(resp.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, link.LinkUID)
		assert.NotEmpty(t, link.ShareUID)
		assert.NotEmpty(t, link.LinkToken)
		assert.Equal(t, 0, link.LinkExpires)
		assert.False(t, link.CanComment)
		assert.True(t, link.CanEdit)
	})
	t.Run("PhotoNotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()

		CreatePhotoLink(router)

		resp := PerformRequestWithBody(app, "POST", "/api/v1/photos/xxx/links", `{"Expires": 0, "CanEdit": true}`)

		if resp.Code != http.StatusNotFound {
			t.Fatal(resp.Body.String())
		}
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreatePhotoLink(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/photos/ps6sg6be2lvl0yh7/links", `{"xxx": 123, "Expires": "abc", "CanEdit": "xxx"}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

func TestUpdatePhotoLink(t *testing.T) {
	app, router, _ := NewApiTest()

	CreatePhotoLink(router)

	r := PerformRequestWithBody(app, "POST", "/api/v1/photos/ps6sg6be2lvl0yh7/links", `{"Expires": 0, "CanEdit": true}`)

	if r.Code != http.StatusOK {
		t.Fatal(r.Body.String())
	}
	val2 := gjson.Get(r.Body.String(), "Expires")
	assert.Equal(t, "0", val2.String())
	uid := gjson.Get(r.Body.String(), "UID").String()

	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdatePhotoLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/photos/ps6sg6be2lvl0yh7/links/"+uid, `{"Token": "newToken", "Expires": 8000}`)
		val := gjson.Get(r.Body.String(), "Token")
		assert.Equal(t, "newtoken", val.String())
		val2 := gjson.Get(r.Body.String(), "Expires")
		assert.Equal(t, "8000", val2.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("BadRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdatePhotoLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/photos/ps6sg6be2lvl0yh7/links/"+uid, `{"Token": "newToken", "Expires": "vgft", "xxx": "xxx"}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

// TODO Fully assert once functionality exists
func TestDeletePhotoLink(t *testing.T) {
	app, router, _ := NewApiTest()

	CreatePhotoLink(router)

	r := PerformRequestWithBody(app, "POST", "/api/v1/photos/ps6sg6be2lvl0yh7/links", `{"Expires": 0, "CanEdit": true}`)

	if r.Code != http.StatusOK {
		t.Fatal(r.Body.String())
	}
	uid := gjson.Get(r.Body.String(), "UID").String()

	//GetPhotoLinks(router)
	//r2 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh7/links")
	//len := gjson.Get(r2.Body.String(), "#")

	t.Run("SuccessfulDeletion", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeletePhotoLink(router)
		r := PerformRequest(app, "DELETE", "/api/v1/photos/ps6sg6be2lvl0yh7/links/"+uid)
		assert.Equal(t, http.StatusOK, r.Code)
		GetPhotoLinks(router)
		r2 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh7/links")
		t.Log(r2)
		//len2 := gjson.Get(r2.Body.String(), "#")
		//assert.Greater(t, len.Int(), len2.Int())
	})
}

func TestGetPhotoLinks(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		CreatePhotoLink(router)

		r := PerformRequestWithBody(app, "POST", "/api/v1/photos/ps6sg6be2lvl0yh7/links", `{"Expires": 0, "CanEdit": true}`)
		if r.Code != http.StatusOK {
			t.Fatal(r.Body.String())
		}
		GetPhotoLinks(router)
		r2 := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0yh7/links")
		//len := gjson.Get(r2.Body.String(), "#")
		//assert.GreaterOrEqual(t, len.Int(), int64(1))
		assert.Equal(t, http.StatusOK, r2.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetPhotoLinks(router)
		r := PerformRequest(app, "GET", "/api/v1/photos/xxx/links")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}

func TestCreateLabelLink(t *testing.T) {
	t.Run("CreateShareLink", func(t *testing.T) {
		app, router, _ := NewApiTest()

		var link entity.Link

		CreateLabelLink(router)

		resp := PerformRequestWithBody(app, "POST", "/api/v1/labels/ls6sg6b1wowuy3c2/links", `{"Expires": 0, "CanEdit": true}`)
		assert.Equal(t, http.StatusOK, resp.Code)

		if err := json.Unmarshal(resp.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, link.LinkUID)
		assert.NotEmpty(t, link.ShareUID)
		assert.NotEmpty(t, link.LinkToken)
		assert.Equal(t, 0, link.LinkExpires)
		assert.False(t, link.CanComment)
		assert.True(t, link.CanEdit)
	})
	t.Run("LabelNotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateLabelLink(router)
		resp := PerformRequestWithBody(app, "POST", "/api/v1/labels/xxx/links", `{"Expires": 0, "CanEdit": true}`)

		if resp.Code != http.StatusNotFound {
			t.Fatal(resp.Body.String())
		}
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		CreateLabelLink(router)
		r := PerformRequestWithBody(app, "POST", "/api/v1/labels/ls6sg6b1wowuy3c2/links", `{"xxx": 123, "Expires": "abc", "CanEdit": "xxx"}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

func TestUpdateLabelLink(t *testing.T) {
	app, router, _ := NewApiTest()

	CreateLabelLink(router)

	r := PerformRequestWithBody(app, "POST", "/api/v1/labels/ls6sg6b1wowuy3c2/links", `{"Expires": 0, "CanEdit": true}`)

	if r.Code != http.StatusOK {
		t.Fatal(r.Body.String())
	}
	val2 := gjson.Get(r.Body.String(), "Expires")
	assert.Equal(t, "0", val2.String())
	uid := gjson.Get(r.Body.String(), "UID").String()

	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateLabelLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/labels/ls6sg6b1wowuy3c2/links/"+uid, `{"Token": "newToken", "Expires": 8000}`)
		val := gjson.Get(r.Body.String(), "Token")
		assert.Equal(t, "newtoken", val.String())
		val2 := gjson.Get(r.Body.String(), "Expires")
		assert.Equal(t, "8000", val2.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("BadRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateLabelLink(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/labels/ls6sg6b1wowuy3c2/links/"+uid, `{"Token": "newToken", "Expires": "vgft", "xxx": "xxx"}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}

func TestDeleteLabelLink(t *testing.T) {
	app, router, _ := NewApiTest()

	CreateLabelLink(router)

	r := PerformRequestWithBody(app, "POST", "/api/v1/labels/ls6sg6b1wowuy3c2/links", `{"Expires": 0, "CanEdit": true}`)

	if r.Code != http.StatusOK {
		t.Fatal(r.Body.String())
	}
	uid := gjson.Get(r.Body.String(), "UID").String()

	//GetLabelLinks(router)
	//r2 := PerformRequest(app, "GET", "/api/v1/labels/ls6sg6b1wowuy3c2/links")
	//len := gjson.Get(r2.Body.String(), "#")

	t.Run("SuccessfulDeletion", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteLabelLink(router)
		r := PerformRequest(app, "DELETE", "/api/v1/labels/ls6sg6b1wowuy3c2/links/"+uid)
		assert.Equal(t, http.StatusOK, r.Code)
		//GetLabelLinks(router)
		//r2 := PerformRequest(app, "GET", "/api/v1/labels/ls6sg6b1wowuy3c2/links")
		//len2 := gjson.Get(r2.Body.String(), "#")
		//assert.Greater(t, len.Int(), len2.Int())
	})
}

func TestGetLabelLinks(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()

		CreateLabelLink(router)

		r := PerformRequestWithBody(app, "POST", "/api/v1/labels/ls6sg6b1wowuy3c2/links", `{"Expires": 0, "CanEdit": true}`)

		if r.Code != http.StatusOK {
			t.Fatal(r.Body.String())
		}
		GetLabelLinks(router)
		r2 := PerformRequest(app, "GET", "/api/v1/labels/ls6sg6b1wowuy3c2/links")
		//len := gjson.Get(r2.Body.String(), "#")
		//assert.GreaterOrEqual(t, len.Int(), int64(1))
		assert.Equal(t, http.StatusOK, r2.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetLabelLinks(router)
		r := PerformRequest(app, "GET", "/api/v1/labels/xxx/links")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}
*/

func TestLinkToken(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "newtoken", linkToken("newToken"))
		assert.Equal(t, "a-b_c:1", linkToken("  A-B_c:1  "))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", linkToken(""))
		assert.Equal(t, "", linkToken("   "))
	})
	t.Run("TooShort", func(t *testing.T) {
		assert.Equal(t, "", linkToken("a"))
		assert.Equal(t, "", linkToken(strings.Repeat("a", LinkTokenMinLength-1)))
		assert.NotEmpty(t, linkToken(strings.Repeat("a", LinkTokenMinLength)))
	})
	t.Run("InvalidCharacters", func(t *testing.T) {
		assert.Equal(t, "", linkToken("not a token!"))
		assert.Equal(t, "", linkToken("...."))
		assert.Equal(t, "", linkToken("token/../etc"))
	})
	t.Run("TooLong", func(t *testing.T) {
		assert.Equal(t, "", linkToken(strings.Repeat("a", 161)))
	})
}

func TestFindRequestLink(t *testing.T) {
	newContext := func(uid, link string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Params = gin.Params{{Key: "uid", Value: uid}, {Key: "link", Value: link}}
		return c
	}

	fixture := entity.LinkFixtures["1jxf3jfn2k"]

	t.Run("Success", func(t *testing.T) {
		link := findRequestLink(newContext(fixture.ShareUID, fixture.LinkUID))
		if assert.NotNil(t, link) {
			assert.Equal(t, fixture.ShareUID, link.ShareUID)
		}
	})
	t.Run("UnknownLink", func(t *testing.T) {
		assert.Nil(t, findRequestLink(newContext(fixture.ShareUID, "ss6sg6bxpogaaba9")))
	})
	t.Run("InvalidLink", func(t *testing.T) {
		assert.Nil(t, findRequestLink(newContext(fixture.ShareUID, "xxx")))
	})
	t.Run("WrongParent", func(t *testing.T) {
		assert.Nil(t, findRequestLink(newContext("as6sg6bxpogaaba1", fixture.LinkUID)))
	})
	t.Run("NoParent", func(t *testing.T) {
		assert.Nil(t, findRequestLink(newContext("", fixture.LinkUID)))
	})
	t.Run("MalformedParent", func(t *testing.T) {
		assert.Nil(t, findRequestLink(newContext("x", fixture.LinkUID)))
		assert.Nil(t, findRequestLink(newContext(strings.Repeat("a", 65), fixture.LinkUID)))
	})
}
