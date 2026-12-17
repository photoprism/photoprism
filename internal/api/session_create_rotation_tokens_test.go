package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// TestCreateSession_RotationTokens checks which preview and download tokens a sign-in that continues a session
// leaves valid: those of the replaced session are refused, those of the new session, of other sessions of the
// account, of app passwords and of clients keep working.
func TestCreateSession_RotationTokens(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionPreviewToken(t, conf)
	// Propagate makes the token helpers issue session-bound tokens rather than the public one.
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Propagate()
	t.Cleanup(func() { conf.Propagate() })
	CreateSession(router)
	GetSession(router)
	GetThumb(router)
	GetVideo(router)
	GetDownload(router)
	GetPhotoDownload(router)
	DownloadAlbum(router)
	ZipDownload(router)

	const password = "Rotate123!"
	const albumUID = "as6sg6bxpogaaba8"
	shareToken := entity.LinkFixtures["1jxf3jfn2k"].LinkToken
	unknownHash := rnd.Base36(40)
	testentity.CleanupTestSaveLinks(t, "1jxf3jfn2k")

	// newAccount creates an account that signs in with password.
	newAccount := func(t *testing.T) *entity.User {
		m := newUpdateTestUser(t, acl.RoleAdmin, false)
		require.NoError(t, entity.Db().Model(m).UpdateColumn("auth_method", "").Error)
		require.NoError(t, m.SetPassword(password))
		return m
	}

	// signIn posts the login form with the token in the header, if any, and returns the status and new token.
	signIn := func(t *testing.T, frm form.Login, token string) (int, string) {
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(frm), token)
		token = gjson.Get(r.Body.String(), "access_token").String()
		if token != "" {
			t.Cleanup(func() {
				if s, err := entity.FindSession(rnd.SessionID(token)); err == nil {
					_ = s.Delete()
				}
			})
		}
		return r.Code, token
	}

	// sessionTokens returns the preview and download tokens the session receives.
	sessionTokens := func(t *testing.T, token string) (preview, download string) {
		require.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodGet, "/api/v1/session", token).Code)
		sess, err := entity.FindSession(rnd.SessionID(token))
		require.NoError(t, err)
		preview, download = SessionPreviewToken(sess), SessionDownloadToken(sess)
		require.NotEmpty(t, preview)
		require.NotEmpty(t, download)
		return preview, download
	}

	// previewStatus returns the status of a thumbnail and a video request with the preview token.
	previewStatus := func(preview string) []int {
		return []int{
			PerformRequest(app, http.MethodGet, "/api/v1/t/"+unknownHash+"/"+preview+"/tile_500").Code,
			PerformRequest(app, http.MethodGet, "/api/v1/videos/"+unknownHash+"/"+preview+"/avc").Code,
		}
	}

	// downloadStatus returns the status of each download endpoint with the download token.
	downloadStatus := func(download string) []int {
		return []int{
			PerformRequest(app, http.MethodGet, "/api/v1/dl/"+unknownHash+"?t="+download).Code,
			PerformRequest(app, http.MethodGet, "/api/v1/photos/"+rnd.GenerateUID(entity.PhotoUID)+"/dl?t="+download).Code,
			PerformRequest(app, http.MethodGet, "/api/v1/albums/"+albumUID+"/dl?t="+download).Code,
			PerformRequest(app, http.MethodGet, "/api/v1/zip/"+rnd.Base36(16)+".zip?t="+download).Code,
		}
	}

	// assertRefused checks that every status is 403.
	assertRefused := func(t *testing.T, what string, codes []int) {
		t.Helper()
		for i, code := range codes {
			assert.Equal(t, http.StatusForbidden, code, "%s #%d", what, i)
		}
	}

	// assertAccepted checks that no status is 403.
	assertAccepted := func(t *testing.T, what string, codes []int) {
		t.Helper()
		for i, code := range codes {
			assert.NotEqual(t, http.StatusForbidden, code, "%s #%d", what, i)
		}
	}

	// newVisitor returns the token of a new link visitor session and its preview and download tokens, each used once.
	newVisitor := func(t *testing.T) (token, preview, download string) {
		code, token := signIn(t, form.Login{Token: shareToken}, "")
		require.Equal(t, http.StatusOK, code)
		preview, download = sessionTokens(t, token)
		assertAccepted(t, "visitor preview", previewStatus(preview))
		assertAccepted(t, "visitor download", downloadStatus(download))
		return token, preview, download
	}

	t.Run("VisitorSignsIn", func(t *testing.T) {
		m := newAccount(t)
		visitor, preview, download := newVisitor(t)
		visitorID := rnd.SessionID(visitor)

		code, token := signIn(t, form.Login{Username: m.UserName, Password: password}, visitor)
		require.Equal(t, http.StatusOK, code)
		assert.NotEqual(t, visitor, token)

		assertRefused(t, "visitor preview", previewStatus(preview))
		assertRefused(t, "visitor download", downloadStatus(download))
		assert.Empty(t, entity.PreviewToken.Keys(preview))
		_, err := entity.FindSession(visitorID)
		assert.Error(t, err)

		newPreview, newDownload := sessionTokens(t, token)
		assert.NotEqual(t, preview, newPreview)
		assert.Equal(t, m.PreviewToken, newPreview)
		assertAccepted(t, "new preview", previewStatus(newPreview))
		assertAccepted(t, "new download", downloadStatus(newDownload))
	})
	t.Run("VisitorInvalidPassword", func(t *testing.T) {
		m := newAccount(t)
		visitor, preview, download := newVisitor(t)

		code, _ := signIn(t, form.Login{Username: m.UserName, Password: "wrong-password"}, visitor)
		require.Equal(t, http.StatusUnauthorized, code)

		assertAccepted(t, "visitor preview", previewStatus(preview))
		assertAccepted(t, "visitor download", downloadStatus(download))
	})
	t.Run("AccountSignsInAgain", func(t *testing.T) {
		// Another device keeps its session and the account's preview token.
		m := newAccount(t)
		code, other := signIn(t, form.Login{Username: m.UserName, Password: password}, "")
		require.Equal(t, http.StatusOK, code)
		code, first := signIn(t, form.Login{Username: m.UserName, Password: password}, "")
		require.Equal(t, http.StatusOK, code)
		preview, firstDownload := sessionTokens(t, first)
		otherPreview, otherDownload := sessionTokens(t, other)
		require.Equal(t, preview, otherPreview)
		require.ElementsMatch(t, []string{rnd.SessionID(other), rnd.SessionID(first)}, entity.PreviewToken.Keys(preview))

		code, second := signIn(t, form.Login{Username: m.UserName, Password: password}, first)
		require.Equal(t, http.StatusOK, code)
		require.NotEqual(t, first, second)

		assert.ElementsMatch(t, []string{rnd.SessionID(other), rnd.SessionID(second)}, entity.PreviewToken.Keys(preview))
		assertAccepted(t, "account preview", previewStatus(preview))
		assertRefused(t, "replaced download", downloadStatus(firstDownload))
		assertAccepted(t, "other download", downloadStatus(otherDownload))

		// The preview token stays registered until the last session that holds it ends.
		require.NoError(t, entity.DeleteSession(&entity.Session{ID: rnd.SessionID(second)}))
		assertAccepted(t, "account preview", previewStatus(preview))
		require.NoError(t, entity.DeleteSession(&entity.Session{ID: rnd.SessionID(other)}))
		assert.Empty(t, entity.PreviewToken.Keys(preview))
		assertRefused(t, "account preview", previewStatus(preview))
	})
	t.Run("AppPasswordKeepsTokens", func(t *testing.T) {
		m := newAccount(t)
		appSess, err := entity.AddClientSession("Rotation Token Test App", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)
		t.Cleanup(func() { _ = appSess.Delete() })
		appToken := appSess.AuthToken()
		preview, download := sessionTokens(t, appToken)

		code, token := signIn(t, form.Login{Username: m.UserName, Password: password}, appToken)
		require.Equal(t, http.StatusOK, code)
		require.NotEqual(t, appToken, token)

		assertAccepted(t, "app password preview", previewStatus(preview))
		assertAccepted(t, "app password download", downloadStatus(download))
	})
	t.Run("ClientKeepsTokens", func(t *testing.T) {
		m := newAccount(t)
		client := newUpdateTestClientSession(t, acl.RoleClient, nil, "*")
		clientToken := client.AuthToken()
		preview, download := sessionTokens(t, clientToken)
		signed := PerformRequest(app, http.MethodGet, "/api/v1/t/"+unknownHash+"/"+PreviewSignedSegment+"/tile_500?t="+tokens.PreviewToken(client.ID, time.Now().Add(time.Hour))).Code
		require.NotEqual(t, http.StatusForbidden, signed)

		code, token := signIn(t, form.Login{Username: m.UserName, Password: password}, clientToken)
		require.Equal(t, http.StatusOK, code)
		require.NotEqual(t, clientToken, token)

		assertAccepted(t, "client preview", previewStatus(preview))
		assertAccepted(t, "client download", downloadStatus(download))
		assertAccepted(t, "client signed preview", []int{PerformRequest(app, http.MethodGet, "/api/v1/t/"+unknownHash+"/"+PreviewSignedSegment+"/tile_500?t="+tokens.PreviewToken(client.ID, time.Now().Add(time.Hour))).Code})
	})
}
