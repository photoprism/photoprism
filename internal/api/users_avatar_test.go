package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/http/header"
)

func TestUploadUserAvatar(t *testing.T) {
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Model(&entity.User{}).Where("id = 1").UpdateColumns(entity.Values{"login_at": nil, "thumb": "", "thumb_src": ""}).Error)
	})
	t.Run("InvalidRequestBody", func(t *testing.T) {
		app, router, _ := NewApiTest()
		adminUid := entity.Admin.UserUID
		reqUrl := fmt.Sprintf("/api/v1/users/%s/avatar", adminUid)
		UploadUserAvatar(router)
		r := PerformRequestWithBody(app, "POST", reqUrl, "{foo:123}")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("SettingsDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.Options().DisableSettings = true

		adminUid := entity.Admin.UserUID
		reqUrl := fmt.Sprintf("/api/v1/users/%s/avatar", adminUid)
		UploadUserAvatar(router)

		r := PerformRequestWithBody(app, "POST", reqUrl, "{}")
		assert.Equal(t, http.StatusForbidden, r.Code)
		conf.Options().DisableSettings = false
	})
	t.Run("BobCannotChangeAlice", func(t *testing.T) {
		app, router, conf := NewApiTest()
		adminUid := entity.Admin.UserUID

		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)

		reqUrl := fmt.Sprintf("/api/v1/users/%s/avatar", adminUid)
		UploadUserAvatar(router)

		authToken := AuthenticateUser(t, app, router, "bob", "Bobbob123!")
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.UserFixtures.Pointer("bob")).Error)
		})

		r := AuthenticatedRequestWithBody(app, http.MethodPost, reqUrl, `{}`, authToken)

		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("AnimatedPng", func(t *testing.T) {
		app, router, conf := NewApiTest()
		adminUid := entity.Admin.UserUID

		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)

		reqUrl := fmt.Sprintf("/api/v1/users/%s/avatar", adminUid)
		UploadUserAvatar(router)
		authToken := AuthenticateAdmin(t, app, router)

		apng, err := os.ReadFile("testdata/animated.png")
		if err != nil {
			t.Fatal(err)
		}

		body, ctype, err := buildMultipart(map[string][]byte{"avatar.png": apng})
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodPost, reqUrl, body)
		req.Header.Set("Content-Type", ctype)
		header.SetAuthorization(req, authToken)

		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, conf := NewApiTest()
		adminUid := entity.Admin.UserUID

		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)

		reqUrl := fmt.Sprintf("/api/v1/users/%s/avatar", adminUid)
		UploadUserAvatar(router)
		authToken := AuthenticateAdmin(t, app, router)

		tooLarge := bytes.Repeat([]byte("A"), 22*1024*1024)
		body, ctype, err := buildMultipart(map[string][]byte{"avatar.jpg": tooLarge})
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(http.MethodPost, reqUrl, body)
		req.Header.Set("Content-Type", ctype)
		header.SetAuthorization(req, authToken)

		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	})
}

// TestUploadUserAvatar_Credentials checks which client sessions may change the avatar of an account.
func TestUploadUserAvatar_Credentials(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	defer conf.SetAuthMode(config.AuthModePublic)
	UploadUserAvatar(router)

	jpg, err := os.ReadFile("testdata/face_160x160.jpg")
	require.NoError(t, err)

	// upload sends the avatar for the account with the specified token and returns the response status.
	upload := func(uid, token string) int {
		body, ctype, buildErr := buildMultipart(map[string][]byte{"avatar.jpg": jpg})
		require.NoError(t, buildErr)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+uid+"/avatar", body)
		req.Header.Set("Content-Type", ctype)
		header.SetAuthorization(req, token)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w.Code
	}

	t.Run("AppPasswordOwnAccount", func(t *testing.T) {
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		sess := newUpdateTestAppPassword(t, owner, "*")

		assert.Equal(t, http.StatusOK, upload(owner.UserUID, sess.AuthToken()))
		assert.NotEmpty(t, entity.FindUserByUID(owner.UserUID).Thumb)
	})
	t.Run("ClientWithoutAccount", func(t *testing.T) {
		other := newUpdateTestUser(t, acl.RoleAdmin, false)

		// An admin role without access to all accounts may not change the avatar of another account.
		sess := newUpdateTestClientSession(t, acl.RoleAdmin, nil, "*")
		assert.Equal(t, http.StatusForbidden, upload(other.UserUID, sess.AuthToken()))
		assert.Empty(t, entity.FindUserByUID(other.UserUID).Thumb)

		// The portal role manages all accounts.
		sess = newUpdateTestClientSession(t, acl.RolePortal, nil, "*")
		assert.Equal(t, http.StatusOK, upload(other.UserUID, sess.AuthToken()))
		assert.NotEmpty(t, entity.FindUserByUID(other.UserUID).Thumb)
	})
}

// TestUploadUserAvatar_ClusterJWT checks that a Portal cluster JWT with the users scope changes the avatar of an account.
func TestUploadUserAvatar_ClusterJWT(t *testing.T) {
	fx := newPortalJWTFixture(t, "users-avatar-manage")
	fx.nodeConf.Options().JWTScope = "cluster users"
	get.SetConfig(fx.nodeConf)

	other := newUpdateTestUser(t, acl.RoleAdmin, false)

	app, router, _ := NewApiTest()
	UploadUserAvatar(router)

	spec := fx.defaultClaimsSpec()
	spec.Scope = []string{"cluster", "users"}
	token := fx.issue(t, spec)

	jpg, err := os.ReadFile("testdata/face_160x160.jpg")
	require.NoError(t, err)
	body, ctype, err := buildMultipart(map[string][]byte{"avatar.jpg": jpg})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+other.UserUID+"/avatar", body)
	req.Header.Set("Content-Type", ctype)
	header.SetAuthorization(req, token)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotEmpty(t, entity.FindUserByUID(other.UserUID).Thumb)
}
