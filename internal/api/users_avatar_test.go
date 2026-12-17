package api

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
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

		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		reqUrl := fmt.Sprintf("/api/v1/users/%s/avatar", adminUid)
		UploadUserAvatar(router)

		authToken := AuthenticateUser(t, app, router, "bob", "Bobbob123!")
		testentity.CleanupTestSaveUsers(t, "bob")

		r := AuthenticatedRequestWithBody(app, http.MethodPost, reqUrl, `{}`, authToken)

		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("AnimatedPng", func(t *testing.T) {
		app, router, conf := NewApiTest()
		adminUid := entity.Admin.UserUID

		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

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
	t.Run("LargeFileNotBuffered", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		app, router, conf := NewApiTest()
		adminUid := entity.Admin.UserUID

		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		reqUrl := fmt.Sprintf("/api/v1/users/%s/avatar", adminUid)
		UploadUserAvatar(router)
		authToken := AuthenticateAdmin(t, app, router)

		// A JPEG followed by padding, so the part exceeds the in-memory threshold of the parser.
		large := append(NewTestJpeg(t, 160, 160), bytes.Repeat([]byte("A"), 16<<20)...)
		body, ctype, err := buildMultipart(map[string][]byte{"avatar.jpg": large})
		require.NoError(t, err)

		spy := &tempFileSpy{r: body, dir: tempDir}
		req := httptest.NewRequest(http.MethodPost, reqUrl, spy)
		req.Header.Set("Content-Type", ctype)
		header.SetAuthorization(req, authToken)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())

		// The part was written to a temporary file while the body was read, and it is gone afterwards.
		assert.Equal(t, 1, spy.seen)
		assert.Zero(t, countTempFiles(t, tempDir))
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, conf := NewApiTest()
		adminUid := entity.Admin.UserUID

		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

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
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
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

// countTempFiles counts the temporary multipart files in dir.
func countTempFiles(t *testing.T, dir string) int {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "multipart-*"))
	require.NoError(t, err)
	return len(matches)
}

// tempFileSpy is a request body that records how many temporary multipart files exist in dir when
// its last bytes are read, i.e. while the form is parsed and before the handler continues.
type tempFileSpy struct {
	r    *bytes.Buffer
	dir  string
	seen int
}

// Read implements io.Reader.
func (s *tempFileSpy) Read(p []byte) (int, error) {
	if s.r.Len() <= len(p) {
		if matches, err := filepath.Glob(filepath.Join(s.dir, "multipart-*")); err == nil {
			s.seen = len(matches)
		}
	}

	return s.r.Read(p)
}

// openTempFiles counts the open file descriptors of the process that refer to temporary multipart files.
func openTempFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("file descriptors not readable: %v", err)
	}
	n := 0
	for _, e := range entries {
		if target, linkErr := os.Readlink(filepath.Join("/proc/self/fd", e.Name())); linkErr == nil && strings.Contains(filepath.Base(target), "multipart-") {
			n++
		}
	}
	return n
}

func TestDetectUploadedFileType(t *testing.T) {
	parse := func(t *testing.T, data []byte) *multipart.FileHeader {
		t.Helper()
		body, ctype, err := buildMultipart(map[string][]byte{"avatar.jpg": data})
		require.NoError(t, err)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", body)
		c.Request.Header.Set("Content-Type", ctype)
		f, err := multipartForm(c)
		require.NoError(t, err)
		t.Cleanup(func() { _ = f.RemoveAll() })
		return f.File["files"][0]
	}

	t.Run("Success", func(t *testing.T) {
		mimeType, err := detectUploadedFileType(parse(t, NewTestJpeg(t, 32, 32)))
		require.NoError(t, err)
		assert.True(t, mimeType.Is(header.ContentTypeJpeg))
	})
	t.Run("TempFileClosed", func(t *testing.T) {
		file := parse(t, append(NewTestJpeg(t, 32, 32), bytes.Repeat([]byte("A"), int(MaxMultipartMemoryBytes))...))
		before := openTempFiles(t)
		mimeType, err := detectUploadedFileType(file)
		require.NoError(t, err)
		assert.True(t, mimeType.Is(header.ContentTypeJpeg))
		assert.Equal(t, before, openTempFiles(t))
	})
	t.Run("TempFileRemoved", func(t *testing.T) {
		data := append(NewTestJpeg(t, 32, 32), bytes.Repeat([]byte("A"), int(MaxMultipartMemoryBytes))...)
		body, ctype, err := buildMultipart(map[string][]byte{"avatar.jpg": data})
		require.NoError(t, err)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", body)
		c.Request.Header.Set("Content-Type", ctype)
		f, err := multipartForm(c)
		require.NoError(t, err)
		require.NoError(t, f.RemoveAll())
		_, err = detectUploadedFileType(f.File["files"][0])
		assert.Error(t, err)
	})
}
