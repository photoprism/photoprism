package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
)

func TestAbortInvalidCredentials(t *testing.T) {
	t.Run("Response", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		AbortInvalidCredentials(c)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.True(t, c.IsAborted())

		var body map[string]any
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		// error/code keep their shape for OAuth2 clients and the frontend's code-based handling.
		assert.Equal(t, authn.ErrInvalidCredentials.Error(), body["error"])
		assert.Equal(t, float64(i18n.ErrInvalidCredentials), body["code"])
		assert.Equal(t, i18n.Msg(i18n.ErrInvalidCredentials), body["message"])
		// messageId carries the untranslated source so the Web UI renders it in the user's language.
		assert.Equal(t, i18n.Source(i18n.ErrInvalidCredentials), body["messageId"])
	})
	t.Run("NilContext", func(t *testing.T) {
		assert.NotPanics(t, func() { AbortInvalidCredentials(nil) })
	})
}

// TestAbortVideo checks that a download gets an error status and playback the placeholder video.
func TestAbortVideo(t *testing.T) {
	// abort returns the response for a failed video request.
	abort := func(download bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		AbortVideo(c, download)
		return w
	}
	t.Run("Playback", func(t *testing.T) {
		w := abort(false)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, header.ContentTypeMp4AvcMain, w.Header().Get("Content-Type"))
		assert.Equal(t, brokenVideo, w.Body.Bytes())
	})
	t.Run("Download", func(t *testing.T) {
		w := abort(true)
		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Equal(t, "image/svg+xml", w.Header().Get("Content-Type"))
		assert.Equal(t, videoIconSvg, w.Body.Bytes())
	})
	t.Run("NoContext", func(t *testing.T) {
		assert.NotPanics(t, func() { AbortVideo(nil, true) })
	})
}
