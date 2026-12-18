package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// testDbError is the error failDbTable makes the database return.
const testDbError = "database is locked (test-db-error)"

// failDbTable makes reads ("query") or updates ("update") of a table fail until the test ends.
func failDbTable(t *testing.T, op, table string) {
	t.Helper()

	name := "test:fail_" + op + "_" + rnd.Base36(8)

	callback := func(db *gorm.DB) {
		if db.Statement.Table == table {
			_ = db.AddError(errors.New(testDbError))
		}
	}

	switch op {
	case "query":
		// Scan, Row and Rows run the row callbacks, not the query callbacks.
		require.NoError(t, entity.Db().Callback().Query().Before("gorm:query").Register(name, callback))
		require.NoError(t, entity.Db().Callback().Row().Before("gorm:row").Register(name, callback))
		t.Cleanup(func() {
			_ = entity.Db().Callback().Query().Remove(name)
			_ = entity.Db().Callback().Row().Remove(name)
		})
	case "update":
		require.NoError(t, entity.Db().Callback().Update().Before("gorm:update").Register(name, callback))
		t.Cleanup(func() { _ = entity.Db().Callback().Update().Remove(name) })
	default:
		t.Fatalf("unknown operation %s", op)
	}
}

// assertGenericError checks that a response carries only the status and the localized message.
func assertGenericError(t *testing.T, w *httptest.ResponseRecorder, code int, id i18n.Message) {
	t.Helper()
	assert.Equal(t, code, w.Code)
	assert.Equal(t, i18n.Msg(id), gjson.Get(w.Body.String(), "error").String())
	assert.NotContains(t, w.Body.String(), "test-db-error")
}

func TestAbortSearchFailed(t *testing.T) {
	// respond returns the response of abortSearchFailed for the error.
	respond := func(err error) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		abortSearchFailed(c, "test", err)
		return w
	}

	t.Run("FilterError", func(t *testing.T) {
		w := respond(form.ParseQueryString(&form.SearchLabels{Query: "unknown:x"}))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "Unknown filter: unknown", gjson.Get(w.Body.String(), "error").String())
	})
	t.Run("SearchError", func(t *testing.T) {
		w := respond(search.ErrForbidden)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrForbidden), gjson.Get(w.Body.String(), "error").String())
	})
	t.Run("WrappedSearchError", func(t *testing.T) {
		w := respond(fmt.Errorf("%s: %w", testDbError, search.ErrNotFound))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrNotFound), gjson.Get(w.Body.String(), "error").String())
		assert.NotContains(t, w.Body.String(), "test-db-error")
	})
	t.Run("InternalError", func(t *testing.T) {
		assertGenericError(t, respond(fmt.Errorf("search: %w", errors.New(testDbError))), http.StatusBadRequest, i18n.ErrBadRequest)
	})
	t.Run("RequestErrorLoggedAtDebug", func(t *testing.T) {
		hook := captureLog(t)
		respond(search.ErrInvalidId)
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.DebugLevel, hook.LastEntry().Level)
		assert.Equal(t, "test: invalid ID specified", hook.LastEntry().Message)
	})
}

func TestAbortWithDetails(t *testing.T) {
	t.Run("Details", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		AbortWithDetails(c, http.StatusBadRequest, i18n.ErrInvalidPassword, errors.New("password must have at least 8 characters"))
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrInvalidPassword), gjson.Get(w.Body.String(), "error").String())
		assert.Equal(t, "password must have at least 8 characters", gjson.Get(w.Body.String(), "details").String())
	})
	t.Run("NoError", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		AbortWithDetails(c, http.StatusBadRequest, i18n.ErrBadRequest, nil)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.False(t, gjson.Get(w.Body.String(), "details").Exists())
	})
}

func TestError(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/zip", nil)
	Error(c, http.StatusInternalServerError, errors.New(testDbError), i18n.ErrZipFailed)
	assertGenericError(t, w, http.StatusInternalServerError, i18n.ErrZipFailed)
	assert.False(t, gjson.Get(w.Body.String(), "details").Exists())
}

// TestApiErrors checks the responses of handlers whose database query or update fails, and that the messages of
// search filters that cannot be parsed reach the caller.
func TestApiErrors(t *testing.T) {
	testentity.CleanupTestResetPhotoCounts(t)
	t.Run("SearchFilterMessage", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchLabels(router)
		SearchPhotos(router)
		SearchPhotosView(router)
		SearchGeo(router)

		for _, route := range []string{"/api/v1/labels?count=10", "/api/v1/photos?count=10", "/api/v1/photos/view?count=10", "/api/v1/geo?count=10", "/api/v1/geo/view?count=10"} {
			r := PerformRequest(app, http.MethodGet, route+"&q=unknown%3Ax")
			assert.Equal(t, http.StatusBadRequest, r.Code, route)
			assert.Equal(t, "Unknown filter: unknown", gjson.Get(r.Body.String(), "error").String(), route)
		}

		for _, route := range []string{"/api/v1/photos?count=10", "/api/v1/photos/view?count=10", "/api/v1/geo?count=10"} {
			r := PerformRequest(app, http.MethodGet, route+"&filter=unknown%3Ax")
			assert.Equal(t, http.StatusBadRequest, r.Code, route)
			assert.Equal(t, "Unknown filter: unknown", gjson.Get(r.Body.String(), "error").String(), route)
		}
	})
	t.Run("SearchUnusableId", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchPhotos(router)
		SearchPhotosView(router)
		SearchGeo(router)

		for _, route := range []string{"/api/v1/photos?count=10", "/api/v1/photos/view?count=10", "/api/v1/geo?count=10", "/api/v1/geo/view?count=10"} {
			for _, uid := range []string{"q=uid%3Aabc", "uid=550e8400-e29b-41d4-a716-446655440000"} {
				r := PerformRequest(app, http.MethodGet, route+"&"+uid)
				assert.Equal(t, http.StatusOK, r.Code, route)
				assert.Equal(t, "0", r.Header().Get("X-Count"), route)
			}
		}
	})
	t.Run("SearchQueryFailed", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchLabels(router)
		SearchAlbums(router)
		SearchSubjects(router)
		SearchFaces(router)
		SearchCameras(router)
		SearchLenses(router)
		SearchPhotos(router)
		SearchPhotosView(router)
		SearchGeo(router)

		for route, table := range map[string]string{
			"/api/v1/labels?count=10":      "labels",
			"/api/v1/albums?count=10":      "albums",
			"/api/v1/subjects?count=10":    "subjects",
			"/api/v1/faces?count=10":       "faces",
			"/api/v1/cameras?count=10":     "cameras",
			"/api/v1/lenses?count=10":      "lenses",
			"/api/v1/photos?count=10":      "files",
			"/api/v1/photos/view?count=10": "files",
			"/api/v1/geo?count=10":         "photos",
			"/api/v1/geo/view?count=10":    "photos",
		} {
			t.Run(table, func(t *testing.T) {
				failDbTable(t, "query", table)
				assertGenericError(t, PerformRequest(app, http.MethodGet, route), http.StatusBadRequest, i18n.ErrBadRequest)
			})
		}
	})
	t.Run("LikeLabelSaveFailed", func(t *testing.T) {
		app, router, _ := NewApiTest()
		LikeLabel(router)
		DislikeLabel(router)
		failDbTable(t, "update", "labels")
		assertGenericError(t, PerformRequest(app, http.MethodPost, "/api/v1/labels/ls6sg6b1wowuy3c9/like"), http.StatusInternalServerError, i18n.ErrSaveFailed)
		assertGenericError(t, PerformRequest(app, http.MethodDelete, "/api/v1/labels/ls6sg6b1wowuy3c9/like"), http.StatusInternalServerError, i18n.ErrSaveFailed)
	})
	t.Run("LikeSubjectSaveFailed", func(t *testing.T) {
		app, router, _ := NewApiTest()
		LikeSubject(router)
		DislikeSubject(router)
		failDbTable(t, "update", "subjects")
		assertGenericError(t, PerformRequest(app, http.MethodPost, "/api/v1/subjects/js6sg6b2h8njw0sx/like"), http.StatusInternalServerError, i18n.ErrSaveFailed)
		assertGenericError(t, PerformRequest(app, http.MethodDelete, "/api/v1/subjects/js6sg6b2h8njw0sx/like"), http.StatusInternalServerError, i18n.ErrSaveFailed)
	})
	t.Run("UpdateFaceSaveFailed", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateFace(router)
		failDbTable(t, "update", "faces")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/faces/PN6QO5INYTUSAATOFL43LL2ABAV5ACzk", `{"Hidden": true}`)
		assertGenericError(t, r, http.StatusInternalServerError, i18n.ErrSaveFailed)
		r = PerformRequestWithBody(app, http.MethodPut, "/api/v1/faces/PN6QO5INYTUSAATOFL43LL2ABAV5ACzk", `{"SubjUID": "js6sg6b1qekk9jx8"}`)
		assertGenericError(t, r, http.StatusInternalServerError, i18n.ErrSaveFailed)
	})
	t.Run("MomentsTimeQueryFailed", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetMomentsTime(router)
		failDbTable(t, "query", "photos")
		assertGenericError(t, PerformRequest(app, http.MethodGet, "/api/v1/moments/time"), http.StatusInternalServerError, i18n.ErrUnexpected)
	})
}
