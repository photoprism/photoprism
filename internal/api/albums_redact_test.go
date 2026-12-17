package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// TestAlbumRecords_CreatedBy checks that album records name their creator only to sessions with full album detail.
func TestAlbumRecords_CreatedBy(t *testing.T) {
	testentity.CleanupTestSaveSessions(t, "visitor")
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	GetAlbum(router)
	SearchAlbums(router)
	GetPhoto(router)
	CreateAlbum(router)
	UpdateAlbum(router)
	AddPhotosToAlbum(router)

	const albumUID = "as6sg6bxpogaaba8" // shared with the visitor fixture
	const photoUID = "ps6sg6be2lvl0yh7" // a picture in that album
	alice := entity.UserFixtures.Pointer("alice")

	album := entity.FindAlbum(entity.Album{AlbumUID: albumUID})
	require.NotNil(t, album)
	prevCreatedBy := album.CreatedBy
	require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", albumUID).UpdateColumn("created_by", alice.UserUID).Error)
	entity.FlushAlbumCache()
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", albumUID).UpdateColumn("created_by", prevCreatedBy).Error)
		entity.FlushAlbumCache()
	})

	// userToken returns the token of a new session of the account.
	userToken := func(t *testing.T, u *entity.User) string {
		sess := entity.NewSession(unix.Hour, 0).SetUser(u)
		require.NoError(t, sess.Create())
		t.Cleanup(func() { _ = sess.Delete() })
		return sess.AuthToken()
	}

	adminToken := userToken(t, alice)
	visitorToken := entity.SessionFixtures.Pointer("visitor").AuthToken()

	guestUser := entity.NewUser()
	guestUser.UserName = "redact-guest-" + rnd.Base36(6)
	guestUser.UserRole = "guest"
	guestUser.CanLogin = true
	require.NoError(t, guestUser.Create())
	share := entity.NewUserShare(guestUser.UserUID, albumUID, entity.PermView, nil)
	require.NoError(t, share.Save())
	guestUser.RefreshShares()
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(share)
		entity.UnscopedDb().Unscoped().Delete(&entity.Session{}, "user_uid = ?", guestUser.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.UserDetails{}, "user_uid = ?", guestUser.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.UserSettings{}, "user_uid = ?", guestUser.UserUID)
		entity.UnscopedDb().Unscoped().Delete(guestUser)
		entity.FlushUserSessionCache(guestUser.UserUID)
	})
	guestToken := userToken(t, guestUser)

	// getAlbum returns the album record as the session sees it.
	getAlbum := func(t *testing.T, token string) gjson.Result {
		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/albums/"+albumUID, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		body := gjson.Parse(r.Body.String())
		require.Equal(t, albumUID, body.Get("UID").String())
		return body
	}

	// photoAlbum returns the record of the album among the albums of the picture as the session sees it.
	photoAlbum := func(t *testing.T, token string) gjson.Result {
		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos/"+photoUID, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		a := gjson.Get(r.Body.String(), fmt.Sprintf(`Albums.#(UID==%q)`, albumUID))
		require.True(t, a.Exists(), r.Body.String())
		return a
	}

	t.Run("Admin", func(t *testing.T) {
		assert.Equal(t, alice.UserUID, getAlbum(t, adminToken).Get("CreatedBy").String())
		assert.Equal(t, alice.UserUID, photoAlbum(t, adminToken).Get("CreatedBy").String())
	})
	t.Run("Visitor", func(t *testing.T) {
		assert.False(t, getAlbum(t, visitorToken).Get("CreatedBy").Exists())
		assert.False(t, photoAlbum(t, visitorToken).Get("CreatedBy").Exists())
	})
	t.Run("Guest", func(t *testing.T) {
		assert.False(t, getAlbum(t, guestToken).Get("CreatedBy").Exists())
		assert.False(t, photoAlbum(t, guestToken).Get("CreatedBy").Exists())
	})
	t.Run("SearchResults", func(t *testing.T) {
		for _, token := range []string{adminToken, visitorToken, guestToken} {
			r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/albums?count=1000&type=album", token)
			require.Equal(t, http.StatusOK, r.Code, r.Body.String())
			found := gjson.Get(r.Body.String(), fmt.Sprintf(`#(UID==%q)`, albumUID))
			require.True(t, found.Exists(), r.Body.String())
			assert.False(t, found.Get("CreatedBy").Exists())
		}
	})
	// An app password that may change albums but not view them gets album records without their creator.
	writer, err := entity.AddClientSession("Redact Test App", unix.Hour, "albums write", authn.GrantPassword, alice)
	require.NoError(t, err)
	t.Cleanup(func() { _ = writer.Delete() })
	require.False(t, writer.SeesFullDetail(acl.ResourceAlbums))

	t.Run("CreateWithoutAlbumDetail", func(t *testing.T) {
		sess := writer

		title := "Redact Create " + rnd.Base36(8)
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.Album{}, "album_title = ?", title)
			entity.FlushAlbumCache()
		})
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/albums", fmt.Sprintf(`{"Title":%q}`, title), sess.AuthToken())
		require.Contains(t, []int{http.StatusOK, http.StatusCreated}, r.Code, r.Body.String())
		assert.False(t, gjson.Get(r.Body.String(), "CreatedBy").Exists())

		var created entity.Album
		require.NoError(t, entity.UnscopedDb().Where("album_title = ?", title).First(&created).Error)
		assert.Equal(t, alice.UserUID, created.CreatedBy)
	})
	t.Run("WriteWithoutAlbumDetail", func(t *testing.T) {
		own := entity.NewUserAlbum("Redact Write "+rnd.Base36(8), entity.AlbumManual, "", alice.UserUID)
		require.NoError(t, own.Create())
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "album_uid = ?", own.AlbumUID)
			entity.UnscopedDb().Unscoped().Delete(own)
			entity.FlushAlbumCache()
		})

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/albums/"+own.AlbumUID, fmt.Sprintf(`{"Title":%q}`, own.AlbumTitle), writer.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, own.AlbumUID, gjson.Get(r.Body.String(), "UID").String())
		assert.False(t, gjson.Get(r.Body.String(), "CreatedBy").Exists())

		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/albums/"+own.AlbumUID+"/photos", fmt.Sprintf(`{"photos":[%q]}`, photoUID), writer.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, own.AlbumUID, gjson.Get(r.Body.String(), "album.UID").String())
		assert.False(t, gjson.Get(r.Body.String(), "album.CreatedBy").Exists())

		r = AuthenticatedRequest(app, http.MethodGet, "/api/v1/albums/"+own.AlbumUID, adminToken)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, alice.UserUID, gjson.Get(r.Body.String(), "CreatedBy").String())
	})
	t.Run("AdminAfterRedaction", func(t *testing.T) {
		// Reduced responses leave the stored and cached records intact.
		assert.Equal(t, alice.UserUID, getAlbum(t, adminToken).Get("CreatedBy").String())
		assert.Equal(t, alice.UserUID, photoAlbum(t, adminToken).Get("CreatedBy").String())
	})
}
