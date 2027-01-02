package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/mail"
)

// albumInvitesSetup registers the album invite routes in password auth mode.
func albumInvitesSetup(t *testing.T) (*gin.Engine, *gin.RouterGroup, *config.Config) {
	t.Helper()

	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	CreateAlbumInvite(router)
	GetAlbumInvites(router)
	DeleteAlbumInvite(router)
	AcceptAlbumInvite(router)
	GetAlbum(router)

	return app, router, conf
}

// mailCapture records SendInviteMail calls.
type mailCapture struct {
	to      string
	subject string
	body    string
	calls   int
}

// stubInviteMail replaces the mail seam and restores it when the test ends.
func stubInviteMail(t *testing.T) *mailCapture {
	t.Helper()

	cap := &mailCapture{}
	old := SendInviteMail
	SendInviteMail = func(conf *config.Config, to, subject, body string) error {
		cap.calls++
		cap.to, cap.subject, cap.body = to, subject, body
		return nil
	}
	t.Cleanup(func() { SendInviteMail = old })

	return cap
}

// albumInviteCreate creates an invite via the API and returns its UID,
// accept URL and raw token.
func albumInviteCreate(t *testing.T, app *gin.Engine, albumPath, token, email string) (string, string, string) {
	t.Helper()

	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/invites",
		fmt.Sprintf(`{"Email":%q}`, email), token)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	var resp struct {
		UID       string `json:"UID"`
		AcceptUrl string `json:"AcceptUrl"`
	}
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &resp))
	require.NotEmpty(t, resp.UID)
	require.Contains(t, resp.AcceptUrl, "/invites/")

	trimmed := strings.TrimSuffix(resp.AcceptUrl, "/accept")
	require.NotEqual(t, resp.AcceptUrl, trimmed)
	raw := trimmed[strings.LastIndex(trimmed, "/")+1:]
	require.GreaterOrEqual(t, len(raw), 32)

	return resp.UID, resp.AcceptUrl, raw
}

// albumInviteCleanup removes an invite row when the test ends.
func albumInviteCleanup(t *testing.T, uid string) {
	t.Helper()

	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.Invite{}, "uid = ?", uid).Error)
	})
}

// albumInviteRemoveUser deletes a user created by a test with its rows.
func albumInviteRemoveUser(t *testing.T, uid string) {
	t.Helper()

	db := entity.UnscopedDb()
	assert.NoError(t, db.Delete(&entity.UserDetails{}, "user_uid = ?", uid).Error)
	assert.NoError(t, db.Delete(&entity.UserSettings{}, "user_uid = ?", uid).Error)
	assert.NoError(t, db.Delete(&entity.Password{}, "uid = ?", uid).Error)
	assert.NoError(t, db.Delete(&entity.User{}, "user_uid = ?", uid).Error)
}

// albumInviteAccept calls the public accept endpoint without any session.
func albumInviteAccept(t *testing.T, app *gin.Engine, token, body string) *httptest.ResponseRecorder {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, "/api/v1/invites/"+token+"/accept", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	return w
}

func TestCreateAlbumInvite_SendsMail(t *testing.T) {
	app, _, conf := albumInvitesSetup(t)
	cap := stubInviteMail(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	aliceToken := albumShareUserToken(t, conf, "alice")

	uid, acceptURL, raw := albumInviteCreate(t, app, albumPath, aliceToken, "newbie@example.com")
	albumInviteCleanup(t, uid)

	assert.Equal(t, 1, cap.calls)
	assert.Equal(t, "newbie@example.com", cap.to)
	assert.NotEmpty(t, cap.subject)
	assert.Contains(t, cap.body, acceptURL)
	assert.Contains(t, acceptURL, raw)
}

func TestCreateAlbumInvite_NonManagerForbidden(t *testing.T) {
	app, _, conf := albumInvitesSetup(t)
	stubInviteMail(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	gandalfToken := albumShareUserToken(t, conf, "gandalf")

	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/invites",
		`{"Email":"x@example.com"}`, gandalfToken)
	assert.Equal(t, http.StatusForbidden, r.Code, r.Body.String())
}

func TestCreateAlbumInvite_SmtpDisabled503(t *testing.T) {
	app, _, conf := albumInvitesSetup(t)
	old := SendInviteMail
	SendInviteMail = func(conf *config.Config, to, subject, body string) error {
		return mail.ErrDisabled
	}
	t.Cleanup(func() { SendInviteMail = old })

	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	aliceToken := albumShareUserToken(t, conf, "alice")

	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/invites",
		`{"Email":"x@example.com"}`, aliceToken)
	assert.Equal(t, http.StatusServiceUnavailable, r.Code, r.Body.String())
}

func TestCreateAlbumInvite_PastExpiry400(t *testing.T) {
	app, _, conf := albumInvitesSetup(t)
	stubInviteMail(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	aliceToken := albumShareUserToken(t, conf, "alice")

	r := AuthenticatedRequestWithBody(app, http.MethodPost, albumPath+"/invites",
		`{"Email":"x@example.com","ExpiresAt":"2000-01-01T00:00:00Z"}`, aliceToken)
	assert.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())
}

func TestGetAlbumInvites_ListsCreated(t *testing.T) {
	app, _, conf := albumInvitesSetup(t)
	stubInviteMail(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	aliceToken := albumShareUserToken(t, conf, "alice")

	uid, _, raw := albumInviteCreate(t, app, albumPath, aliceToken, "listed@example.com")
	albumInviteCleanup(t, uid)

	r := AuthenticatedRequest(app, http.MethodGet, albumPath+"/invites", aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	assert.Contains(t, r.Body.String(), "listed@example.com")
	assert.NotContains(t, r.Body.String(), raw)
}

func TestDeleteAlbumInvite_RevokesToken(t *testing.T) {
	app, _, conf := albumInvitesSetup(t)
	stubInviteMail(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	aliceToken := albumShareUserToken(t, conf, "alice")

	_, _, raw := albumInviteCreate(t, app, albumPath, aliceToken, "gone@example.com")

	r := AuthenticatedRequest(app, http.MethodDelete, albumPath+"/invites/"+raw, aliceToken)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	w := albumInviteAccept(t, app, raw, `{"Name":"revoked-one","Password":"InviteePass123!"}`)
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

func TestAcceptAlbumInvite_CreatesUserAndShare(t *testing.T) {
	app, _, conf := albumInvitesSetup(t)
	stubInviteMail(t)
	albumPath := "/api/v1/albums/" + albumShareAlbumUID
	aliceToken := albumShareUserToken(t, conf, "alice")

	uid, _, raw := albumInviteCreate(t, app, albumPath, aliceToken, "joiner@example.com")
	albumInviteCleanup(t, uid)

	name := fmt.Sprintf("invitee-%d", time.Now().UnixNano())
	w := albumInviteAccept(t, app, raw,
		fmt.Sprintf(`{"Name":%q,"Password":"InviteePass123!"}`, name))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	user := entity.FindUserByName(name)
	require.NotNil(t, user)
	t.Cleanup(func() { albumInviteRemoveUser(t, user.UserUID) })

	share := entity.FindUserShare(entity.UserShare{UserUID: user.UserUID, ShareUID: albumShareAlbumUID})
	require.NotNil(t, share)
	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserShare{}, "user_uid = ? AND share_uid = ?", user.UserUID, albumShareAlbumUID).Error)
		entity.FlushUserSessionCache(user.UserUID)
	})

	token := albumShareUserToken(t, conf, name)
	r := AuthenticatedRequest(app, http.MethodGet, albumPath, token)
	assert.Equal(t, http.StatusOK, r.Code, r.Body.String())

	replay := albumInviteAccept(t, app, raw,
		fmt.Sprintf(`{"Name":%q,"Password":"InviteePass123!"}`, name+"-two"))
	assert.Equal(t, http.StatusNotFound, replay.Code, replay.Body.String())
}

func TestAcceptAlbumInvite_UnknownToken404(t *testing.T) {
	app, _, _ := albumInvitesSetup(t)

	w := albumInviteAccept(t, app, "0123456789abcdef0123456789abcdef",
		`{"Name":"ghost-one","Password":"InviteePass123!"}`)
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	assert.Nil(t, entity.FindUserByName("ghost-one"))
}

func TestAcceptAlbumInvite_Expired404(t *testing.T) {
	app, _, _ := albumInvitesSetup(t)
	stubInviteMail(t)

	inv, raw, err := entity.NewInvite(albumShareAlbumUID, "old@example.com",
		time.Now().Add(-time.Hour), "alice")
	require.NoError(t, err)
	require.NoError(t, inv.Create())
	albumInviteCleanup(t, inv.UID)

	w := albumInviteAccept(t, app, raw,
		`{"Name":"expired-one","Password":"InviteePass123!"}`)
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	assert.Nil(t, entity.FindUserByName("expired-one"))
}
