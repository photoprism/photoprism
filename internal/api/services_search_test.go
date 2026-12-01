package api

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/stretchr/testify/assert"
)

func TestSearchServices(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchServices(router)
		sess := AuthenticateAdmin(t, app, router)
		r := AuthenticatedRequest(app, "GET", "/api/v1/services?count=10", sess)
		val := gjson.Get(r.Body.String(), "#(AccName=\"Test Account\").AccURL")
		count := gjson.Get(r.Body.String(), "#")
		assert.LessOrEqual(t, int64(1), count.Int())
		assert.Equal(t, "http://dummy-webdav/", val.String())
		assert.Equal(t, http.StatusOK, r.Code)
		result := r.Result()
		xCount, err := strconv.Atoi(result.Header.Get("X-Count"))
		assert.NoError(t, err, "strconv for X-Count failed")
		assert.LessOrEqual(t, 1, xCount)

	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchServices(router)
		r := PerformRequest(app, "GET", "/api/v1/services?xxx=10")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
}
