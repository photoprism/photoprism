package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/media/video"
)

func TestGetVideo(t *testing.T) {
	t.Run("ContentTypeAVC", func(t *testing.T) {
		assert.Equal(t, header.ContentTypeMp4AvcMain, clean.ContentType("video/mp4; codecs=\"avc1\""))
		mimeType := fmt.Sprintf("video/mp4; codecs=\"%s\"", clean.Codec("avc1"))
		assert.Equal(t, header.ContentTypeMp4AvcMain, video.ContentType(mimeType, "mp4", "avc1", false))
	})
	t.Run("NoHash", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos//"+conf.PreviewToken()+"/mp4")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("InvalidHash", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6/"+conf.PreviewToken()+"/mp4")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, header.ContentTypeMp4AvcMain, r.Header().Get("Content-Type"))
		assert.Equal(t, "1", r.Header().Get("X-Photoprism-Placeholder"))
		assert.Equal(t, brokenVideo, r.Body.Bytes())
	})
	t.Run("NoType", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd831/"+conf.PreviewToken()+"/")
		assert.Equal(t, http.StatusMovedPermanently, r.Code)
	})
	t.Run("InvalidType", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd831/"+conf.PreviewToken()+"/xxx")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd831/"+conf.PreviewToken()+"/mp4")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "1", r.Header().Get("X-Photoprism-Placeholder"))
	})
	t.Run("FileError", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd832/"+conf.PreviewToken()+"/mp4")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "1", r.Header().Get("X-Photoprism-Placeholder"))
	})
	t.Run("InvalidToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd832/xxx/mp4")
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Empty(t, r.Header().Values("X-Photoprism-Placeholder"))
	})
	t.Run("NoVideo", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/ocad9168fa6acc5c5c2965ddf6ec465ca42fd818/"+conf.PreviewToken()+"/mp4")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("RealAVC", func(t *testing.T) {
		const sample = "../../pkg/media/video/testdata/isom-avc1.mp4"
		conf := videoSourceTestConfig(t)
		conf.Options().DisableFFmpeg = true
		f := entity.FileFixtures.Get("Video.mp4")
		require.NoError(t, fs.MkdirAll(filepath.Join(conf.OriginalsPath(), filepath.Dir(f.FileName))))
		copyVideoSample(t, conf, sample, f.FileName)
		want, err := os.ReadFile(sample)
		require.NoError(t, err)

		app, router, _ := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, http.MethodGet, "/api/v1/videos/"+f.FileHash+"/"+conf.PreviewToken()+"/avc")
		require.Equal(t, http.StatusOK, r.Code)
		assert.Contains(t, r.Header().Get("Content-Type"), "video/mp4")
		assert.Empty(t, r.Header().Values("X-Photoprism-Placeholder"))
		assert.Equal(t, want, r.Body.Bytes())
	})
}

// TestAbortVideoWithStatus checks that a placeholder retains the requested error status.
func TestAbortVideoWithStatus(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	AbortVideoWithStatus(c, http.StatusNotFound)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, header.ContentTypeMp4AvcMain, w.Header().Get("Content-Type"))
	assert.Equal(t, "1", w.Header().Get("X-Photoprism-Placeholder"))
	assert.Equal(t, brokenVideo, w.Body.Bytes())
}
