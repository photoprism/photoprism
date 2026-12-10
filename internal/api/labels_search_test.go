package api

import (
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/testextras/testentity"

	"github.com/stretchr/testify/assert"
)

func TestSearchLabels(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchLabels(router)
		testentity.CleanupTestResetPhotoCounts(t)
		r := PerformRequest(app, "GET", "/api/v1/labels?count=15")
		count := gjson.Get(r.Body.String(), "#")
		assert.LessOrEqual(t, int64(4), count.Int())
		assert.Equal(t, http.StatusOK, r.Code)
		result := r.Result()
		xCount, err := strconv.Atoi(result.Header.Get("X-Count"))
		assert.NoError(t, err, "strconv for X-Count failed")
		assert.LessOrEqual(t, 4, xCount)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchLabels(router)
		r := PerformRequest(app, "GET", "/api/v1/labels?xxx=15")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("Reverse", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchLabels(router)

		slugs := func(params string) (result []string) {
			r := PerformRequest(app, "GET", "/api/v1/labels?count=1000&order=slug"+params)
			assert.Equal(t, http.StatusOK, r.Code)

			for _, slug := range gjson.Get(r.Body.String(), "#.Slug").Array() {
				result = append(result, slug.String())
			}

			return result
		}

		forward := slugs("")
		assert.Greater(t, len(forward), 2)

		// The web UI sends an empty value when the list is not reversed.
		assert.Equal(t, forward, slugs("&reverse="))
		assert.Equal(t, forward, slugs("&reverse=false"))

		reverse := slugs("&reverse=true")
		slices.Reverse(reverse)
		assert.Equal(t, forward, reverse)
	})
}
