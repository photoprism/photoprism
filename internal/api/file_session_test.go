package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/pkg/authn"
)

// restrictedFileSession returns a guest session with full access to files that sees only its own and shared
// pictures; the rules and the session are restored after the test.
func restrictedFileSession(t *testing.T, conf *config.Config) *entity.Session {
	t.Helper()

	guest := entity.UserFixtures.Pointer("guest")
	role := guest.AclRole()

	acl.RulesMutex.Lock()
	prevFiles, hadFiles := acl.Rules[acl.ResourceFiles][role]
	prevPhotos, hadPhotos := acl.Rules[acl.ResourcePhotos][role]
	acl.Rules[acl.ResourceFiles][role] = acl.GrantFullAccess
	acl.Rules[acl.ResourcePhotos][role] = acl.Grant{acl.AccessShared: true, acl.AccessOwn: true, acl.ActionView: true, acl.ActionSearch: true}
	acl.RulesMutex.Unlock()

	t.Cleanup(func() {
		acl.RulesMutex.Lock()
		defer acl.RulesMutex.Unlock()

		if hadFiles {
			acl.Rules[acl.ResourceFiles][role] = prevFiles
		} else {
			delete(acl.Rules[acl.ResourceFiles], role)
		}

		if hadPhotos {
			acl.Rules[acl.ResourcePhotos][role] = prevPhotos
		} else {
			delete(acl.Rules[acl.ResourcePhotos], role)
		}
	})

	sess, err := entity.AddClientSession("file-scope-guest", conf.SessionMaxAge(), "*", authn.GrantPassword, guest)
	require.NoError(t, err)
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(sess) })
	require.False(t, search.PhotoSessionSeesEverything(sess))

	return sess
}

// ownFixturePicture makes the guest the creator of the picture of the file until the test ends.
func ownFixturePicture(t *testing.T, fileUid string) *entity.File {
	t.Helper()

	f := entity.File{}
	require.NoError(t, entity.UnscopedDb().Preload("Photo").Where("file_uid = ?", fileUid).First(&f).Error)
	require.NotNil(t, f.Photo)

	createdBy := f.Photo.CreatedBy
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", f.PhotoID).UpdateColumn("created_by", entity.UserFixtures.Pointer("guest").UserUID).Error)
	t.Cleanup(func() {
		_ = entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", f.PhotoID).UpdateColumn("created_by", createdBy).Error
	})

	return &f
}

func TestFindSessionFile(t *testing.T) {
	_, _, conf := NewApiTest()
	restricted := restrictedFileSession(t, conf)
	admin := entity.SessionFixtures.Pointer("alice")

	// find calls findSessionFile and returns the file, the status, and whether it was found.
	find := func(s *entity.Session, fileUid string) (*entity.File, int, bool) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		file, ok := findSessionFile(c, s, fileUid, "test", "find")
		return file, w.Code, ok
	}

	t.Run("FullAccess", func(t *testing.T) {
		file, _, ok := find(admin, "fs6sg6bw45bnlqdw")
		require.True(t, ok)
		assert.Equal(t, "fs6sg6bw45bnlqdw", file.FileUID)
	})
	t.Run("NotFound", func(t *testing.T) {
		hook := captureLog(t)

		for _, s := range []*entity.Session{admin, restricted} {
			for _, fileUid := range []string{"", "fs6sg6bw45bnaaaa"} {
				file, code, ok := find(s, fileUid)
				assert.False(t, ok, fileUid)
				assert.Nil(t, file, fileUid)
				assert.Equal(t, http.StatusNotFound, code, fileUid)
			}
		}

		require.NotEmpty(t, hook.AllEntries())

		for _, e := range hook.AllEntries() {
			assert.Equal(t, logrus.DebugLevel, e.Level, e.Message)
		}
	})
	t.Run("NotVisible", func(t *testing.T) {
		hook := captureLog(t)
		file, code, ok := find(restricted, "fs6sg6bw45bnlqdw")
		assert.False(t, ok)
		assert.Nil(t, file)
		assert.Equal(t, http.StatusNotFound, code)
		require.NotEmpty(t, hook.AllEntries())

		for _, e := range hook.AllEntries() {
			assert.Equal(t, logrus.DebugLevel, e.Level, e.Message)
		}
	})
	t.Run("Visible", func(t *testing.T) {
		own := ownFixturePicture(t, "fs6sg6bw15bnlqdw")
		file, _, ok := find(restricted, own.FileUID)
		require.True(t, ok)
		assert.Equal(t, own.FileUID, file.FileUID)
	})
}

func TestFindPhotoFile(t *testing.T) {
	admin := entity.SessionFixtures.Pointer("alice")
	file := entity.FileFixtures.Get("bridge.jpg")
	require.NotEmpty(t, file.PhotoUID)

	// find calls findPhotoFile and returns the file, the status, and whether it was found.
	find := func(photoUid, fileUid string) (*entity.File, int, bool) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		found, ok := findPhotoFile(c, admin, photoUid, fileUid, "test", "find")
		return found, w.Code, ok
	}

	t.Run("Member", func(t *testing.T) {
		found, _, ok := find(file.PhotoUID, file.FileUID)
		require.True(t, ok)
		assert.Equal(t, file.FileUID, found.FileUID)
	})
	t.Run("OtherPhoto", func(t *testing.T) {
		hook := captureLog(t)
		found, code, ok := find("ps6sg6be2lvl0yh0", file.FileUID)
		assert.False(t, ok)
		assert.Nil(t, found)
		assert.Equal(t, http.StatusNotFound, code)
		require.NotEmpty(t, hook.AllEntries())
		assert.Equal(t, logrus.DebugLevel, hook.AllEntries()[0].Level)
	})
	t.Run("NoPhoto", func(t *testing.T) {
		found, code, ok := find("", file.FileUID)
		assert.False(t, ok)
		assert.Nil(t, found)
		assert.Equal(t, http.StatusNotFound, code)
	})
	t.Run("NoFile", func(t *testing.T) {
		found, code, ok := find(file.PhotoUID, "")
		assert.False(t, ok)
		assert.Nil(t, found)
		assert.Equal(t, http.StatusNotFound, code)
	})
}

// TestFileScopeMutations checks that the file and marker mutations answer a file or marker outside the session's
// scope like a missing one.
func TestFileScopeMutations(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	ChangeFileOrientation(router)
	DeleteFile(router)
	CreateMarker(router)
	UpdateMarker(router)
	ClearMarkerSubject(router)

	token := restrictedFileSession(t, conf).AuthToken()

	// The hidden file and marker belong to pictures the guest may not see.
	const hiddenFile, missingFile = "fs6sg6bw45bnlqdw", "fs6sg6bw45bnaaaa"
	const hiddenMarker, missingMarker = "ms6sg6b1qekk9jx8", "ms6sg6b1qekkaaaa"
	markerBody := func(fileUid string) string {
		return `{"FileUID": "` + fileUid + `", "X": 0.1, "Y": 0.1, "W": 0.2, "H": 0.2, "Src": "manual", "Type": "face"}`
	}

	for name, req := range map[string]func(uid string) *httptest.ResponseRecorder{
		"ChangeFileOrientation": func(uid string) *httptest.ResponseRecorder {
			return AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/photos/ps6sg6be2lvl0yh7/files/"+uid+"/orientation", `{"Orientation": 3}`, token)
		},
		"DeleteFile": func(uid string) *httptest.ResponseRecorder {
			return AuthenticatedRequest(app, http.MethodDelete, "/api/v1/photos/ps6sg6be2lvl0yh7/files/"+uid, token)
		},
		"CreateMarker": func(uid string) *httptest.ResponseRecorder {
			return AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/markers", markerBody(uid), token)
		},
	} {
		t.Run(name, func(t *testing.T) {
			hidden, missing := req(hiddenFile), req(missingFile)
			assert.Equal(t, http.StatusNotFound, hidden.Code)
			assert.Equal(t, http.StatusNotFound, missing.Code)
			assert.Equal(t, missing.Body.String(), hidden.Body.String())
		})
	}

	// A hidden file is answered alike whether the request names its picture or another one.
	t.Run("DeleteFilePhotoMismatch", func(t *testing.T) {
		own := AuthenticatedRequest(app, http.MethodDelete, "/api/v1/photos/ps6sg6be2lvl0yh7/files/"+hiddenFile, token)
		other := AuthenticatedRequest(app, http.MethodDelete, "/api/v1/photos/ps6sg6be2lvl0yh8/files/"+hiddenFile, token)
		assert.Equal(t, http.StatusNotFound, own.Code)
		assert.Equal(t, http.StatusNotFound, other.Code)
		assert.Equal(t, other.Body.String(), own.Body.String())
	})

	for name, req := range map[string]func(uid string) *httptest.ResponseRecorder{
		"UpdateMarker": func(uid string) *httptest.ResponseRecorder {
			return AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+uid, `{"Review": false}`, token)
		},
		"ClearMarkerSubject": func(uid string) *httptest.ResponseRecorder {
			return AuthenticatedRequest(app, http.MethodDelete, "/api/v1/markers/"+uid+"/subject", token)
		},
	} {
		t.Run(name, func(t *testing.T) {
			hidden, missing := req(hiddenMarker), req(missingMarker)
			assert.Equal(t, http.StatusNotFound, hidden.Code)
			assert.Equal(t, http.StatusNotFound, missing.Code)
			assert.Equal(t, missing.Body.String(), hidden.Body.String())
		})
	}
}
