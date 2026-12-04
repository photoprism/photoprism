package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/entity"
)

func TestSearchGeo(t *testing.T) {
	t.Run("GeoJSON", func(t *testing.T) {
		app, router, _ := NewApiTest()

		SearchGeo(router)

		result := PerformRequest(app, "GET", "/api/v1/geo")
		assert.Equal(t, http.StatusOK, result.Code)
	})
	t.Run("ViewerJSON", func(t *testing.T) {
		app, router, _ := NewApiTest()

		SearchGeo(router)

		uid := entity.FileFixtures.Get("bridge2.jpg").PhotoUID
		r := PerformRequest(app, http.MethodGet, "/api/v1/geo/view?uid="+uid+"&count=1")

		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, uid, gjson.Get(r.Body.String(), "0.UID").String())
		assert.Equal(t, "bridge2.jpg", gjson.Get(r.Body.String(), "0.OriginalName").String())
	})
}
