package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// albumShareAlbumUID is the berlin-2019 fixture album; it contains Photo01 below.
const albumShareAlbumUID = "as6sg6bxpogaaba9"

// albumSharePhotoUID is Photo01, a member of the berlin-2019 album.
const albumSharePhotoUID = "ps6sg6be2lvl0yh8"

// albumSharesSetup registers the album share routes plus the album and photo detail
// routes a recipient uses to prove access, in password auth mode.
func albumSharesSetup(t *testing.T) (*gin.Engine, *gin.RouterGroup, *config.Config) {
	t.Helper()

	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	CreateAlbumShare(router)
	GetAlbumShares(router)
	DeleteAlbumShare(router)
	GetAlbum(router)
	GetPhoto(router)

	return app, router, conf
}

// albumShareUserToken creates a persisted user session for the named fixture user.
func albumShareUserToken(t *testing.T, conf *config.Config, userName string) string {
	t.Helper()

	user := entity.FindUserByName(userName)
	require.NotNil(t, user, "fixture user %s is missing", userName)

	sess := entity.NewSession(conf.SessionMaxAge(), 0)
	sess.SetUser(user)
	require.NoError(t, sess.Create())
	t.Cleanup(func() { assert.NoError(t, sess.Delete()) })

	return sess.AuthToken()
}

// albumShareCleanup captures any prior share row for a recipient and restores the
// previous state when the test ends.
func albumShareCleanup(t *testing.T, userUID, albumUID string) {
	t.Helper()

	prior := entity.FindUserShare(entity.UserShare{UserUID: userUID, ShareUID: albumUID})

	t.Cleanup(func() {
		if prior == nil {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserShare{}, "user_uid = ? AND share_uid = ?", userUID, albumUID).Error)
		} else {
			assert.NoError(t, entity.UnscopedDb().Save(prior).Error)
		}
		entity.FlushUserSessionCache(userUID)
	})
}

// albumShareList returns the direct shares listed for an album by an authorized token.
func albumShareList(t *testing.T, app *gin.Engine, albumPath, token string) []entity.UserShare {
	t.Helper()

	r := AuthenticatedRequest(app, http.MethodGet, albumPath+"/shares", token)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	var shares []entity.UserShare
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &shares))

	return shares
}

// TestCreateAlbumShare_GuestRecipientSeesAlbumAndPhoto shares the berlin-2019 album
// with the guest fixture user gandalf and proves the already connected recipient
// session can then open the album and a photo it contains.
func TestCreateAlbumShare_GuestRecipientSeesAlbumAndPhoto(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	// The recipient session exists before the share is created, so seeing the album
	// afterwards also proves the create path refreshes its cached shares.
	gandalfToken := albumShareUserToken(t, conf, "gandalf")
	r := AuthenticatedRequest(app, http.MethodGet, albumPath, gandalfToken)
	assert.Equal(t, http.StatusNotFound, r.Code)

	aliceToken := albumShareUserToken(t, conf, "alice")

	// The berlin-2019 fixture album already carries a direct share for alice, so the
	// list assertions below are relative to the pre-existing count.
	before := len(albumShareList(t, app, albumPath, aliceToken))

	r = AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q}`, gandalf.UserUID), aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	share := entity.FindUserShare(entity.UserShare{UserUID: gandalf.UserUID, ShareUID: albumShareAlbumUID})
	require.NotNil(t, share)
	assert.Equal(t, entity.PermView, share.Perm)
	assert.Empty(t, share.LinkUID)

	shares := albumShareList(t, app, albumPath, aliceToken)
	require.Len(t, shares, before+1)

	foundView := false
	for _, listed := range shares {
		if listed.ShareUID == albumShareAlbumUID && listed.Perm == entity.PermView {
			foundView = true
		}
	}
	assert.True(t, foundView)

	r = AuthenticatedRequest(app, http.MethodGet, albumPath, gandalfToken)
	assert.Equal(t, http.StatusOK, r.Code, r.Body.String())

	r = AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos/"+albumSharePhotoUID, gandalfToken)
	assert.Equal(t, http.StatusOK, r.Code, r.Body.String())
}

// TestCreateAlbumShare_NonCreatorRefused proves a guest who neither created the album
// nor holds library-wide access cannot share it with someone else.
func TestCreateAlbumShare_NonCreatorRefused(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	friend := entity.FindUserByName("friend")
	require.NotNil(t, friend)
	albumShareCleanup(t, friend.UserUID, albumShareAlbumUID)

	gandalfToken := albumShareUserToken(t, conf, "gandalf")
	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q}`, friend.UserUID), gandalfToken)

	assert.Equal(t, http.StatusForbidden, r.Code, r.Body.String())
	assert.Nil(t, entity.FindUserShare(entity.UserShare{UserUID: friend.UserUID, ShareUID: albumShareAlbumUID}))
}

// TestCreateAlbumShare_InvalidRecipients proves visitor, system, role-less and unknown
// accounts cannot be share recipients.
func TestCreateAlbumShare_InvalidRecipients(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	aliceToken := albumShareUserToken(t, conf, "alice")

	recipients := []struct {
		name    string
		userUID string
		code    int
	}{
		{"Visitor", entity.Visitor.UserUID, http.StatusBadRequest},
		{"System", entity.UnknownUser.UserUID, http.StatusBadRequest},
		{"RoleNone", entity.UserFixtures.Pointer("unauthorized").UserUID, http.StatusBadRequest},
		{"Unknown", rnd.GenerateUID(entity.UserUID), http.StatusNotFound},
	}

	for _, tc := range recipients {
		t.Run(tc.name, func(t *testing.T) {
			r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
				fmt.Sprintf(`{"UserUID":%q}`, tc.userUID), aliceToken)

			assert.Equal(t, tc.code, r.Code, r.Body.String())
			assert.Nil(t, entity.FindUserShare(entity.UserShare{UserUID: tc.userUID, ShareUID: albumShareAlbumUID}))
		})
	}
}

// TestCreateAlbumShare_PermNotViewRefused proves a direct share cannot grant more
// than view access.
func TestCreateAlbumShare_PermNotViewRefused(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	aliceToken := albumShareUserToken(t, conf, "alice")
	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q,"Perm":%d}`, gandalf.UserUID, entity.PermShare), aliceToken)

	assert.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())
	assert.Nil(t, entity.FindUserShare(entity.UserShare{UserUID: gandalf.UserUID, ShareUID: albumShareAlbumUID}))
}

// TestAlbumShare_ExpirationRespected proves an already expired direct share grants
// the recipient no access to the album.
func TestAlbumShare_ExpirationRespected(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	aliceToken := albumShareUserToken(t, conf, "alice")
	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q,"ExpiresAt":"2000-01-01T00:00:00Z"}`, gandalf.UserUID), aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	share := entity.FindUserShare(entity.UserShare{UserUID: gandalf.UserUID, ShareUID: albumShareAlbumUID})
	require.NotNil(t, share)
	assert.True(t, share.Expired())

	gandalfToken := albumShareUserToken(t, conf, "gandalf")
	r = AuthenticatedRequest(app, http.MethodGet, albumPath, gandalfToken)
	assert.Equal(t, http.StatusNotFound, r.Code, r.Body.String())
}

// TestDeleteAlbumShare_RevokesAccess proves revoking a direct share closes access for
// a recipient session that was already connected and using the share.
func TestDeleteAlbumShare_RevokesAccess(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	gandalfToken := albumShareUserToken(t, conf, "gandalf")
	aliceToken := albumShareUserToken(t, conf, "alice")
	before := len(albumShareList(t, app, albumPath, aliceToken))

	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q}`, gandalf.UserUID), aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	r = AuthenticatedRequest(app, http.MethodGet, albumPath, gandalfToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	r = AuthenticatedRequest(app, http.MethodDelete, albumPath+"/shares/"+gandalf.UserUID, aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	assert.Nil(t, entity.FindUserShare(entity.UserShare{UserUID: gandalf.UserUID, ShareUID: albumShareAlbumUID}))

	r = AuthenticatedRequest(app, http.MethodGet, albumPath, gandalfToken)
	assert.Equal(t, http.StatusNotFound, r.Code, r.Body.String())

	r = AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos/"+albumSharePhotoUID, gandalfToken)
	assert.Equal(t, http.StatusNotFound, r.Code, r.Body.String())

	// The pre-existing fixture share for alice remains listed; only the revoked
	// direct share is gone.
	assert.Len(t, albumShareList(t, app, albumPath, aliceToken), before)
}

// TestDeleteAlbumShare_LinkBornRowRefused proves a share row that was born from a
// share link cannot be revoked through the direct share endpoint.
func TestDeleteAlbumShare_LinkBornRowRefused(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	share := entity.NewUserShare(gandalf.UserUID, albumShareAlbumUID, entity.PermView, nil)
	share.LinkUID = shareFixture.LinkUID
	require.NotEmpty(t, share.LinkUID)
	require.NoError(t, share.Create())
	entity.FlushUserSessionCache(gandalf.UserUID)

	aliceToken := albumShareUserToken(t, conf, "alice")
	r := AuthenticatedRequest(app, http.MethodDelete, albumPath+"/shares/"+gandalf.UserUID, aliceToken)

	assert.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())

	stored := entity.FindUserShare(entity.UserShare{UserUID: gandalf.UserUID, ShareUID: albumShareAlbumUID})
	require.NotNil(t, stored)
	assert.Equal(t, share.LinkUID, stored.LinkUID)
}

// TestCreateAlbumShare_LinkBornRowConflict proves a direct share cannot take over
// a share row that was born from a share link: the link keeps its row.
func TestCreateAlbumShare_LinkBornRowConflict(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	share := entity.NewUserShare(gandalf.UserUID, albumShareAlbumUID, entity.PermView, nil)
	share.LinkUID = shareFixture.LinkUID
	require.NotEmpty(t, share.LinkUID)
	require.NoError(t, share.Create())
	entity.FlushUserSessionCache(gandalf.UserUID)

	aliceToken := albumShareUserToken(t, conf, "alice")
	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q}`, gandalf.UserUID), aliceToken)

	assert.Equal(t, http.StatusConflict, r.Code, r.Body.String())

	stored := entity.FindUserShare(entity.UserShare{UserUID: gandalf.UserUID, ShareUID: albumShareAlbumUID})
	require.NotNil(t, stored)
	assert.Equal(t, share.LinkUID, stored.LinkUID)
	assert.Equal(t, entity.PermView, stored.Perm)
}

// TestCreateAlbumShare_DirectRepostUpdatesExpiry proves re-sharing an album that
// already carries a direct share updates its expiration instead of failing.
func TestCreateAlbumShare_DirectRepostUpdatesExpiry(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	aliceToken := albumShareUserToken(t, conf, "alice")
	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q}`, gandalf.UserUID), aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	r = AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q,"ExpiresAt":"2030-01-01T00:00:00Z"}`, gandalf.UserUID), aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	stored := entity.FindUserShare(entity.UserShare{UserUID: gandalf.UserUID, ShareUID: albumShareAlbumUID})
	require.NotNil(t, stored)
	assert.Empty(t, stored.LinkUID)
	require.NotNil(t, stored.ExpiresAt)
	assert.Equal(t, 2030, stored.ExpiresAt.UTC().Year())
}

// TestAlbumShare_ExpiryEnforcedForLiveSession proves a share that lapses while
// its recipient session stays connected stops granting access on a later
// request, without waiting for the session cache to evict the stale share
// list. External row changes still rely on the flush-on-mutation discipline,
// as everywhere else; this covers time lapsing a loaded expiration.
func TestAlbumShare_ExpiryEnforcedForLiveSession(t *testing.T) {
	app, _, conf := albumSharesSetup(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID

	gandalf := entity.FindUserByName("gandalf")
	require.NotNil(t, gandalf)
	albumShareCleanup(t, gandalf.UserUID, albumShareAlbumUID)

	gandalfToken := albumShareUserToken(t, conf, "gandalf")
	aliceToken := albumShareUserToken(t, conf, "alice")

	expires := entity.Now().Add(2 * time.Second)
	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/shares",
		fmt.Sprintf(`{"UserUID":%q,"ExpiresAt":%q}`, gandalf.UserUID, expires.Format(time.RFC3339)), aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	r = AuthenticatedRequest(app, http.MethodGet, albumPath, gandalfToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	require.Eventually(t, func() bool {
		r := AuthenticatedRequest(app, http.MethodGet, albumPath, gandalfToken)
		return r.Code == http.StatusNotFound
	}, 15*time.Second, 100*time.Millisecond, "lapsed share still grants album access")

	r = AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos/"+albumSharePhotoUID, gandalfToken)
	assert.Equal(t, http.StatusNotFound, r.Code, r.Body.String())
}
