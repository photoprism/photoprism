package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// TestSearchHandlers_QueryOnly checks that the search endpoints bind their forms from the URL query only;
// a request body does not change the response.
func TestSearchHandlers_QueryOnly(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	testentity.CleanupTestResetPhotoCounts(t)
	for _, register := range []func(*gin.RouterGroup){
		SearchPhotos, SearchPhotosView, SearchGeo, SearchAlbums, SearchLabels, SearchFoldersOriginals,
		SearchFoldersImport, SearchSubjects, SearchFaces, SearchCameras, SearchLenses, SearchServices,
		FindUserSessions,
	} {
		register(router)
	}

	admin := entity.FindUserByName("admin")
	require.NotNil(t, admin)
	s := entity.NewSession(conf.SessionMaxAge(), conf.SessionTimeout()).SetUser(admin)
	require.NoError(t, s.Create())
	t.Cleanup(func() { _ = s.Delete() })
	for _, target := range []string{
		"/api/v1/photos?count=10&q=cat",
		"/api/v1/photos/view?count=10",
		"/api/v1/geo?count=10",
		"/api/v1/geo/json?count=10",
		"/api/v1/albums?count=10&type=album",
		"/api/v1/labels?count=10",
		"/api/v1/folders/originals?count=10&uncached=true",
		"/api/v1/folders/import?count=10&uncached=true",
		"/api/v1/subjects?count=10",
		"/api/v1/faces?count=10",
		"/api/v1/cameras?count=10",
		"/api/v1/lenses?count=10",
		"/api/v1/services?count=10",
		"/api/v1/users/" + admin.UserUID + "/sessions?count=10",
	} {
		t.Run(target, func(t *testing.T) {
			tempDir := t.TempDir()
			t.Setenv("TMPDIR", tempDir)
			want := AuthenticatedRequest(app, http.MethodGet, target, s.AuthToken())
			require.Equal(t, http.StatusOK, want.Code, want.Body.String())
			req := newMultipartSearchRequest(t, http.MethodGet, target)
			header.SetAuthorization(req, s.AuthToken())
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			assert.Equal(t, want.Code, w.Code, w.Body.String())
			assert.Equal(t, want.Header().Get("X-Count"), w.Header().Get("X-Count"))
			assert.Equal(t, 0, countTempFiles(t, tempDir))
		})
	}
}
