package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/fs"
)

// holdFacesLock takes the migration lock for the duration of a test.
func holdFacesLock(t *testing.T, conf *config.Config) {
	t.Helper()

	lock, err := mutex.AcquireFileLock(conf.FacesLockFile(), "faces migration")
	require.NoError(t, err)
	t.Cleanup(lock.Release)
}

// expireFacesLock writes a lock file whose holder stopped renewing it, which is what a killed
// migration leaves behind.
func expireFacesLock(t *testing.T, conf *config.Config) {
	t.Helper()

	state := mutex.FileLockState{
		Action:    "faces migration",
		PID:       os.Getpid(),
		Host:      "test",
		UpdatedAt: time.Now().Add(-time.Hour),
		ExpiresAt: time.Now().Add(-time.Hour),
	}

	b, err := json.Marshal(state)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(conf.FacesLockFile(), b, fs.ModeFile))
	t.Cleanup(func() { _ = os.Remove(conf.FacesLockFile()) })
}

// markerFixtureUIDs returns the file and marker of the fixture photo the write tests edit.
func markerFixtureUIDs(t *testing.T, app http.Handler, router *gin.RouterGroup) (fileUID, markerUID string) {
	t.Helper()

	GetPhoto(router)

	r := PerformRequest(app, "GET", "/api/v1/photos/ps6sg6be2lvl0y11")
	require.Equal(t, http.StatusOK, r.Code)

	fileUID = gjson.Get(r.Body.String(), "Files.0.UID").String()
	markerUID = gjson.Get(r.Body.String(), "Files.0.Markers.0.UID").String()

	require.NotEmpty(t, fileUID)
	require.NotEmpty(t, markerUID)

	return fileUID, markerUID
}

// cleanupKeywords removes any Keyword listed, and any PhotoKeywords associated.
func cleanupKeywords(t *testing.T, keywords ...string) {
	t.Cleanup(func() {
		for _, kw := range keywords {
			var k entity.Keyword
			if entity.UnscopedDb().First(&k, "keyword = ?", kw).Error == nil {
				require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoKeyword{}, "keyword_id = ?", k.ID).Error)
				require.NoError(t, entity.UnscopedDb().Delete(&entity.Keyword{}, "keyword = ?", kw).Error)
			}
		}
		entity.FlushKeywordCache()
	})
}

// cleanupLabels removes any Label listed by LabelSlug, and the Category and any PhotoLabels associated.
func cleanupLabels(t *testing.T, labels ...string) {
	t.Cleanup(func() {
		for _, lb := range labels {
			var l entity.Label
			require.NoError(t, entity.UnscopedDb().Where("label_slug = ?", lb).First(&l).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Category{}, "label_id = ?", l.ID).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "label_id = ?", l.ID).Error)
			require.NoError(t, entity.UnscopedDb().Delete(&l).Error)
		}
		entity.FlushLabelCache()
	})
}

// cleanupPhoto04 replaces records associated with Photo04.
func cleanupPhoto04(t *testing.T) {
	cleanupKeywords(t, "batch", "corn", "delete", "jens", "mander", "mccornface")
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Details{PhotoID: 1000004}).Error)
		require.NoError(t, entity.UnscopedDb().Create(entity.PhotoKeywordFixtures.Pointer("1")).Error)
		require.NoError(t, entity.UnscopedDb().Create(entity.PhotoKeywordFixtures.Pointer("41")).Error)
		require.NoError(t, entity.UnscopedDb().Save(entity.PhotoFixtures.Pointer("Photo04")).Error)
	})
}

// TestFaceMigrationRefusesWrites covers the gate on the marker and subject write paths. A migration
// replaces every cluster in one transaction, so an edit made while it runs is overwritten with no
// error anywhere - the refusal is what makes that visible.
func TestFaceMigrationRefusesWrites(t *testing.T) {
	t.Run("UpdateMarker", func(t *testing.T) {
		app, router, conf := NewApiTest()
		UpdateMarker(router)
		_, markerUID := markerFixtureUIDs(t, app, router)

		holdFacesLock(t, conf)

		r := PerformRequestWithBody(app, "PUT", fmt.Sprintf("/api/v1/markers/%s", markerUID), `{"SubjSrc": "manual", "Name": "Jens Mander"}`)
		assert.Equal(t, http.StatusConflict, r.Code)
		assert.Contains(t, r.Body.String(), "migration")
	})
	t.Run("ClearMarkerSubject", func(t *testing.T) {
		app, router, conf := NewApiTest()
		ClearMarkerSubject(router)
		_, markerUID := markerFixtureUIDs(t, app, router)

		holdFacesLock(t, conf)

		r := PerformRequestWithBody(app, "DELETE", fmt.Sprintf("/api/v1/markers/%s/subject", markerUID), "")
		assert.Equal(t, http.StatusConflict, r.Code)
	})
	t.Run("CreateMarker", func(t *testing.T) {
		app, router, conf := NewApiTest()
		CreateMarker(router)
		fileUID, _ := markerFixtureUIDs(t, app, router)

		holdFacesLock(t, conf)

		body := fmt.Sprintf(`{"FileUID": %q, "MarkerType": "face", "X": 0.3, "Y": 0.26, "W": 0.54, "H": 0.36}`, fileUID)
		r := PerformRequestWithBody(app, "POST", "/api/v1/markers", body)
		assert.Equal(t, http.StatusConflict, r.Code)
	})
	t.Run("UpdateSubject", func(t *testing.T) {
		app, router, conf := NewApiTest()
		UpdateSubject(router)

		holdFacesLock(t, conf)

		r := PerformRequestWithBody(app, "PUT", "/api/v1/subjects/js6sg6b1qekk9jx8", `{"Name": "Renamed While Migrating"}`)
		assert.Equal(t, http.StatusConflict, r.Code)
	})
	t.Run("UpdateFace", func(t *testing.T) {
		// The fifth path a person edits people through: hiding a cluster and naming one both
		// write rows the finalize replaces, and a subject written mid-run rolls it back.
		app, router, conf := NewApiTest()
		UpdateFace(router)

		holdFacesLock(t, conf)

		r := PerformRequestWithBody(app, "PUT", "/api/v1/faces/PN6QO5INYTUSAATOFL43LL2ABAV5ACzk", `{"SubjUID": "js6sg6b1qekk9jx8"}`)
		assert.Equal(t, http.StatusConflict, r.Code)
	})
	t.Run("UnauthorizedBeforeRefused", func(t *testing.T) {
		// The gate sits behind the authorization check, so a caller without a session learns
		// nothing about what the instance is doing.
		app, router, conf := NewApiTest()
		UpdateMarker(router)
		_, markerUID := markerFixtureUIDs(t, app, router)

		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		holdFacesLock(t, conf)

		r := PerformRequestWithBody(app, "PUT", fmt.Sprintf("/api/v1/markers/%s", markerUID), `{"MarkerInvalid": false}`)
		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("ExpiredLockDoesNotRefuse", func(t *testing.T) {
		// A killed migration leaves its file behind, and a file-exists check would wedge every
		// write path until somebody deleted it by hand.
		app, router, conf := NewApiTest()
		UpdateMarker(router)
		cleanupPhoto04(t)
		_, markerUID := markerFixtureUIDs(t, app, router)

		expireFacesLock(t, conf)

		r := PerformRequestWithBody(app, "PUT", fmt.Sprintf("/api/v1/markers/%s", markerUID), `{"MarkerInvalid": false}`)
		assert.NotEqual(t, http.StatusConflict, r.Code)
	})
	t.Run("NoLockDoesNotRefuse", func(t *testing.T) {
		restoreSubjectFixtures(t, "john-doe")

		app, router, _ := NewApiTest()
		UpdateSubject(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.PhotoFixtures.Pointer("Photo04")).Error)
		})

		r := PerformRequestWithBody(app, "PUT", "/api/v1/subjects/js6sg6b1qekk9jx8", `{"Name": "Not Migrating"}`)
		assert.Equal(t, http.StatusOK, r.Code)
	})
}
