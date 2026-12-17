package api

import (
	"net/http"
	"testing"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"

	"github.com/stretchr/testify/assert"
)

func TestOIDCLogin(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()

		OIDCLogin(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/oidc/login")
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
	})
	t.Run("OIDCNotEnabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		OIDCLogin(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/oidc/login")
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
	})
}
