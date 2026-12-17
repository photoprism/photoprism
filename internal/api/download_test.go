package api

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
)

func TestDownloadName(t *testing.T) {
	t.Run("File", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "api/v1/dl?name=file", nil)
		assert.NoError(t, err)

		c := &gin.Context{
			Request: req,
		}

		assert.Equal(t, customize.DownloadNameFile, DownloadName(c))
	})
	t.Run("Share", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "api/v1/dl?name=share", nil)
		assert.NoError(t, err)

		c := &gin.Context{
			Request: req,
		}

		assert.Equal(t, customize.DownloadNameShare, DownloadName(c))
	})
	t.Run("Original", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "api/v1/dl?name=original", nil)
		assert.NoError(t, err)

		c := &gin.Context{
			Request: req,
		}

		assert.Equal(t, customize.DownloadNameOriginal, DownloadName(c))
	})
}

func TestGetDownload(t *testing.T) {
	t.Run("NotFound", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetDownload(router)
		r := PerformRequest(app, "GET", "/api/v1/dl/123xxx?t="+conf.DownloadToken())
		// An unknown hash returns the same SVG 404 as a hidden/missing one (no existence disclosure).
		assert.Equal(t, http.StatusNotFound, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
	})
	t.Run("MissingOriginal", func(t *testing.T) {
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_id = ?", entity.PhotoFixtures.Get("Photo01").ID).UpdateColumn("file_missing", false).Error)
		})
		app, router, conf := NewApiTest()
		GetDownload(router)
		r := PerformRequest(app, "GET", "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818?t="+conf.DownloadToken())
		// Same status and body type as the unknown-hash case above — the two are indistinguishable.
		assert.Equal(t, http.StatusNotFound, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
	})
	t.Run("InvalidDownloadToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		GetDownload(router)
		r := PerformRequest(app, "GET", "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818?t=xxx")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
}
