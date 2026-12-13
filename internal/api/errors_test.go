package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestGetErrors(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetErrors(router)
		r := PerformRequest(app, "GET", "/api/v1/errors")
		// Ok if no error is thrown.
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("Search", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetErrors(router)

		base := "zzs" + rnd.Base36(6)
		m := &entity.Error{ErrorTime: time.Now().UTC(), ErrorLevel: "error", ErrorMessage: "message " + base}
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(m).Error })

		r := PerformRequest(app, "GET", "/api/v1/errors?count=10&q="+base)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		var found entity.Errors
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &found))
		require.Len(t, found, 1)
		assert.Equal(t, m.ID, found[0].ID)

		r = PerformRequest(app, "GET", "/api/v1/errors?count=10")
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &found))
		assert.NotEmpty(t, found)
	})
	t.Run("NothingUsableLeft", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetErrors(router)

		m := &entity.Error{ErrorTime: time.Now().UTC(), ErrorLevel: "error", ErrorMessage: "nothing usable left test"}
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(m).Error })

		for _, q := range []string{"%00", "%FF%FE", "%20%00%20"} {
			r := PerformRequest(app, "GET", "/api/v1/errors?count=10&q="+q)
			require.Equal(t, http.StatusOK, r.Code, r.Body.String())

			var found entity.Errors
			require.NoError(t, json.Unmarshal(r.Body.Bytes(), &found))
			assert.Empty(t, found, "q=%s", q)
		}
	})
}

func TestGetErrors_QueryFailed(t *testing.T) {
	app, router, conf := NewApiTest()
	GetErrors(router)

	// A database without tables makes the query fail with a driver error.
	tempConn := &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: filepath.Join(t.TempDir(), "get-errors-failed.db")}
	entity.SetDbProvider(tempConn)
	t.Cleanup(func() {
		entity.SetDbProvider(conf)
		tempConn.Close()
	})

	r := PerformRequest(app, "GET", "/api/v1/errors?count=10")
	assert.Equal(t, http.StatusBadRequest, r.Code)
	assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String())
	assert.NotContains(t, strings.ToLower(r.Body.String()), "table")
}

func TestDeleteErrors(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		DeleteErrors(router)
		r := PerformRequest(app, "DELETE", "/api/v1/errors")
		// Disabled in public mode, so error 403 is expected.
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
}
