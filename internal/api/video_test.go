package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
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
	})
	t.Run("FileError", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd832/"+conf.PreviewToken()+"/mp4")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("InvalidToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd832/xxx/mp4")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("NoVideo", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetVideo(router)
		r := PerformRequest(app, "GET", "/api/v1/videos/ocad9168fa6acc5c5c2965ddf6ec465ca42fd818/"+conf.PreviewToken()+"/mp4")
		assert.Equal(t, http.StatusOK, r.Code)
	})
}

// TestGetVideo_Download checks that a failed download is answered with a status code, while playback gets the placeholder.
func TestGetVideo_Download(t *testing.T) {
	conf := videoSourceTestConfig(t)
	app, router, _ := NewApiTest()
	GetVideo(router)

	// addFile creates an index row with the given hash that is removed after the test.
	addFile := func(f *entity.File) string {
		f.PhotoID = 1000000
		f.FileRoot = entity.RootOriginals
		require.NoError(t, f.Create())
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(f) })
		return f.FileHash
	}

	copyVideoSample(t, conf, "../../pkg/media/video/testdata/isom-avc1.mp4", "video-download.mov")

	clip := addFile(&entity.File{FileName: "video-download.mov", FileType: "mov", FileVideo: true, FileCodec: "avc1", FileMime: header.ContentTypeMp4, FileHash: "5d0a9168fa6acc5c5c2965ddf6ec465ca42fd801"})
	missing := addFile(&entity.File{FileName: "video-download/missing.mp4", FileType: "mp4", FileVideo: true, FileCodec: "avc1", FileMime: header.ContentTypeMp4, FileHash: "5d0a9168fa6acc5c5c2965ddf6ec465ca42fd802"})
	live := addFile(&entity.File{FileName: "video-download/live.heic", FileType: "heic", MediaType: entity.MediaLive, FileVideo: true, FileHash: "5d0a9168fa6acc5c5c2965ddf6ec465ca42fd803"})

	// request returns the response for the AVC rendition of the file with the given hash.
	request := func(hash, query string) *httptest.ResponseRecorder {
		return PerformRequest(app, http.MethodGet, "/api/v1/videos/"+hash+"/"+conf.PreviewToken()+"/avc"+query)
	}

	t.Run("Success", func(t *testing.T) {
		for _, query := range []string{"", "?download=1&name=file"} {
			w := request(clip, query)
			assert.Equal(t, http.StatusOK, w.Code)
			assert.True(t, strings.HasPrefix(w.Header().Get("Content-Type"), header.ContentTypeMp4), w.Header().Get("Content-Type"))
			assert.NotEqual(t, brokenVideo, w.Body.Bytes())
			assert.Equal(t, query != "", strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment"))
		}
	})

	for _, tc := range []struct {
		name string
		hash string
		code int
	}{
		{"InvalidHash", "acad9168fa6", http.StatusBadRequest},
		{"UnknownFile", "0000000000000000000000000000000000000000", http.StatusNotFound},
		{"NoVideo", "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818", http.StatusNotFound},
		{"FileError", "acad9168fa6acc5c5c2965ddf6ec465ca42fd832", http.StatusNotFound},
		{"MissingFile", missing, http.StatusNotFound},
		{"NoEmbeddedVideo", live, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(tc.hash, "")
			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, brokenVideo, w.Body.Bytes())
			w = request(tc.hash, "?download=1")
			assert.Equal(t, tc.code, w.Code)
			assert.Equal(t, "image/svg+xml", w.Header().Get("Content-Type"))
			assert.Equal(t, videoIconSvg, w.Body.Bytes())
			assert.Empty(t, w.Header().Get("Content-Disposition"))
		})
	}
}

// TestAbortVideo checks that only a download request gets the status code.
func TestAbortVideo(t *testing.T) {
	for _, download := range []bool{false, true} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		abortVideo(c, download, http.StatusNotFound)
		if download {
			assert.Equal(t, http.StatusNotFound, w.Code)
			assert.Equal(t, videoIconSvg, w.Body.Bytes())
		} else {
			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, brokenVideo, w.Body.Bytes())
		}
	}
}

// TestLogVideoRefused checks that refused video requests are logged as a warning at most once per interval and at
// debug level otherwise.
func TestLogVideoRefused(t *testing.T) {
	hook := photoLabelErrorLog(t)

	logger, ok := log.(*logrus.Logger)
	require.True(t, ok)
	level := logger.GetLevel()
	logger.SetLevel(logrus.TraceLevel)

	orig := videoRefusedWarning
	videoRefusedWarning = &rate.Sometimes{Interval: time.Hour}

	t.Cleanup(func() {
		videoRefusedWarning = orig
		logger.SetLevel(level)
	})

	app, router, conf := NewApiTest()
	GetVideo(router)

	for _, route := range []string{
		"/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd831/" + conf.PreviewToken() + "/xxx",
		"/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd831/" + conf.PreviewToken() + "/yyy",
		"/api/v1/videos/0000000000000000000000000000000000000000/" + conf.PreviewToken() + "/mp4",
		"/api/v1/videos/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818/" + conf.PreviewToken() + "/mp4",
	} {
		PerformRequest(app, http.MethodGet, route)
	}

	var levels []logrus.Level

	for _, e := range hook.AllEntries() {
		assert.NotContains(t, e.Message, "xxx")
		assert.NotContains(t, e.Message, "yyy")

		if strings.HasPrefix(e.Message, "video: invalid format") || strings.HasPrefix(e.Message, "video: requested file not found") ||
			strings.HasPrefix(e.Message, "video: no playable file found") {
			levels = append(levels, e.Level)
		}
	}

	assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel, logrus.DebugLevel, logrus.DebugLevel}, levels)
	assert.Equal(t, event.RateLimitWarnInterval, orig.Interval)
}
