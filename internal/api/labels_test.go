package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestUpdateLabel(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateLabel(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.LabelFixtures.Pointer("updateLabel")).Error)
		})
		testentity.CleanupTestResetPhotoCounts(t)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/labels/ls6sg6b1wowuy3c7", `{"Name": "Updated01", "Priority": 2, "Favorite": true}`)
		val := gjson.Get(r.Body.String(), "Name")
		assert.Equal(t, "Updated01", val.String())
		val2 := gjson.Get(r.Body.String(), "CustomSlug")
		assert.Equal(t, "updated01", val2.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateLabel(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/labels/ls6sg6b1wowuy3c7", `{"Name": 123, "Priority": 4, "Uncertainty": 80}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("Cover", func(t *testing.T) {
		// The web UI sets a cover to the hash of one of a picture's files.
		label := entity.NewLabel("Update Label Cover "+rnd.Base36(8), 0)
		require.NoError(t, label.Create())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(label).Error })

		app, router, _ := NewApiTest()
		UpdateLabel(router)
		hash := entity.FileFixtures.Get("exampleFileName.jpg").FileHash

		r := PerformRequestWithBody(app, "PUT", "/api/v1/labels/"+label.LabelUID, `{"Thumb": "`+hash+`", "ThumbSrc": "manual"}`)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, hash, gjson.Get(r.Body.String(), "Thumb").String())

		for _, thumb := range []string{"thumb.jpg", strings.Repeat("0", 40)} {
			r = PerformRequestWithBody(app, "PUT", "/api/v1/labels/"+label.LabelUID, `{"Thumb": "`+thumb+`", "ThumbSrc": "manual"}`)
			assert.Equal(t, http.StatusBadRequest, r.Code, thumb)
		}

		found, err := entity.FindLabel(label.LabelSlug, false)
		require.NoError(t, err)
		assert.Equal(t, hash, found.Thumb)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, _ := NewApiTest()
		UpdateLabel(router)
		r := PerformRequestWithBody(app, "PUT", "/api/v1/labels/xxx", `{"Name": "Updated01", "Priority": 4, "Uncertainty": 80}`)
		val := gjson.Get(r.Body.String(), "error")
		assert.Equal(t, "Label not found", val.String())
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}

func TestLikeLabel(t *testing.T) {
	testentity.CleanupTestResetPhotoCounts(t)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Save(entity.LabelFixtures.Pointer("likeLabel")).Error)
		require.NoError(t, entity.UnscopedDb().Save(entity.LabelFixtures.Pointer("apilikeLabel")).Error)
	})

	t.Run("LikeNotExistingLabel", func(t *testing.T) {
		app, router, _ := NewApiTest()
		LikeLabel(router)
		r := PerformRequest(app, "POST", "/api/v1/labels/8775789/like")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("LikeExistingLabel", func(t *testing.T) {
		app, router, _ := NewApiTest()

		// Register routes.
		SearchLabels(router)
		LikeLabel(router)

		r2 := PerformRequest(app, "GET", "/api/v1/labels?count=3&q=like-label")
		t.Log(r2.Body.String())
		val := gjson.Get(r2.Body.String(), `#(Slug=="like-label").Favorite`)
		assert.Equal(t, "false", val.String())

		r := PerformRequest(app, "POST", "/api/v1/labels/ls6sg6b1wowuy3c9/like")
		t.Log(r.Body.String())
		assert.Equal(t, http.StatusOK, r.Code)

		r3 := PerformRequest(app, "GET", "/api/v1/labels?count=3&q=like-label")
		t.Log(r3.Body.String())
		val2 := gjson.Get(r3.Body.String(), `#(Slug=="like-label").Favorite`)
		assert.Equal(t, "true", val2.String())
	})
	t.Run("LikeExistingLabelWithPrioLessThanZero", func(t *testing.T) {
		app, router, _ := NewApiTest()
		LikeLabel(router)
		r := PerformRequest(app, "POST", "/api/v1/labels/ls6sg6b1wowuy311/like")
		t.Log(r.Body.String())
		assert.Equal(t, http.StatusOK, r.Code)
	})

}

func TestDislikeLabel(t *testing.T) {
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Save(entity.LabelFixtures.Pointer("landscape")).Error)
		require.NoError(t, entity.UnscopedDb().Save(entity.LabelFixtures.Pointer("apidislikeLabel")).Error)
	})

	t.Run("DislikeNotExistingLabel", func(t *testing.T) {
		app, router, _ := NewApiTest()

		DislikeLabel(router)

		r := PerformRequest(app, "DELETE", "/api/v1/labels/5678/like")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("DislikeExistingLabel", func(t *testing.T) {
		testentity.CleanupTestResetPhotoCounts(t)
		app, router, _ := NewApiTest()

		// Register routes.
		SearchLabels(router)
		DislikeLabel(router)

		r2 := PerformRequest(app, "GET", "/api/v1/labels?count=3&q=landscape")
		t.Logf("HTTP BODY: %s", r2.Body.String())
		val := gjson.Get(r2.Body.String(), `#(Slug=="landscape").Favorite`)
		assert.Equal(t, "true", val.String())

		r := PerformRequest(app, "DELETE", "/api/v1/labels/ls6sg6b1wowuy3c2/like")
		assert.Equal(t, http.StatusOK, r.Code)

		r3 := PerformRequest(app, "GET", "/api/v1/labels?count=3&q=landscape")
		val2 := gjson.Get(r3.Body.String(), `#(Slug=="landscape").Favorite`)
		assert.Equal(t, "false", val2.String())
	})
	t.Run("DislikeExistingLabelWithPrioLessThanZero", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DislikeLabel(router)
		r := PerformRequest(app, "DELETE", "/api/v1/labels/ls6sg6b1wowuy312/like")
		assert.Equal(t, http.StatusOK, r.Code)
	})
}
