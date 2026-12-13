package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/service/cluster"
)

// countRoutesWithPrefix returns the number of registered routes whose path starts with prefix.
func countRoutesWithPrefix(router *gin.Engine, prefix string) (n int) {
	for _, r := range router.Routes() {
		if strings.HasPrefix(r.Path, prefix) {
			n++
		}
	}

	return n
}

func TestRegisterSharingRoutes(t *testing.T) {
	t.Run("Enabled", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		router := gin.New()
		registerSharingRoutes(router, conf)

		routes := routeSet(router)
		assert.True(t, routes["GET "+conf.BaseUri("/s/:token")])
		assert.True(t, routes["GET "+conf.BaseUri("/s/:token/:shared")])
		assert.True(t, routes["GET "+conf.BaseUri("/s/:token/:shared/preview")])
	})
	t.Run("Portal", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		conf.Options().Edition = config.Portal
		require.True(t, conf.Portal())
		router := gin.New()
		registerSharingRoutes(router, conf)

		assert.Equal(t, 0, countRoutesWithPrefix(router, conf.BaseUri("/s/")))

		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, conf.BaseUri("/s/abcdef1234"), nil))
		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("Instance", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		conf.Options().NodeRole = cluster.RoleInstance
		require.False(t, conf.Portal())
		router := gin.New()
		registerSharingRoutes(router, conf)

		assert.Equal(t, 3, countRoutesWithPrefix(router, conf.BaseUri("/s/")))

		// An unknown token still reaches the handler, which redirects.
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, conf.BaseUri("/s/abcdef1234"), nil))
		assert.Equal(t, http.StatusTemporaryRedirect, w.Code)
	})
	t.Run("FrontendDisabled", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		conf.Options().DisableFrontend = true
		router := gin.New()
		registerSharingRoutes(router, conf)

		assert.Equal(t, 0, countRoutesWithPrefix(router, conf.BaseUri("/s/")))
	})
}
