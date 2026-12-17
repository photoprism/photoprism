package server

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newMultipartRequest returns a POST request whose multipart body holds a file that does not fit in
// one byte of memory, so that parsing it with that limit writes a temporary file.
func newMultipartRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("files", "example.jpg")
	require.NoError(t, err)
	_, err = fw.Write(bytes.Repeat([]byte{'x'}, 4096))
	require.NoError(t, err)
	require.NoError(t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, target, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

// multipartTempFiles counts the temporary multipart files in dir.
func multipartTempFiles(t *testing.T, dir string) int {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "multipart-*"))
	require.NoError(t, err)
	return len(matches)
}

// parseMultipartHandler returns a handler that parses the multipart form of the request and records how
// many temporary files exist afterward.
func parseMultipartHandler(t *testing.T, dir string, seen *int) gin.HandlerFunc {
	return func(c *gin.Context) {
		require.NoError(t, c.Request.ParseMultipartForm(1))
		*seen = multipartTempFiles(t, dir)
		c.Status(http.StatusNoContent)
	}
}

func TestRemoveMultipartForms(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Run("Success", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		seen := 0
		r := gin.New()
		r.Use(RemoveMultipartForms())
		r.POST("/upload", parseMultipartHandler(t, tempDir, &seen))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, newMultipartRequest(t, "/upload"))
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, 1, seen)
		assert.Equal(t, 0, multipartTempFiles(t, tempDir))
	})
	t.Run("Panic", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		seen := 0
		r := gin.New()
		r.Use(RemoveMultipartForms())
		r.POST("/upload", func(c *gin.Context) {
			parseMultipartHandler(t, tempDir, &seen)(c)
			panic("example")
		})
		assert.Panics(t, func() { r.ServeHTTP(httptest.NewRecorder(), newMultipartRequest(t, "/upload")) })
		assert.Equal(t, 1, seen)
		assert.Equal(t, 0, multipartTempFiles(t, tempDir))
	})
	t.Run("ReplacedRequest", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		seen := 0
		r := gin.New()
		r.Use(RemoveMultipartForms())
		r.POST("/upload", func(c *gin.Context) {
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxKey{}, true))
			parseMultipartHandler(t, tempDir, &seen)(c)
		})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, newMultipartRequest(t, "/upload"))
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, 1, seen)
		assert.Equal(t, 0, multipartTempFiles(t, tempDir))
	})
	t.Run("AlreadyRemoved", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		seen := 0
		r := gin.New()
		r.Use(RemoveMultipartForms())
		r.POST("/upload", func(c *gin.Context) {
			parseMultipartHandler(t, tempDir, &seen)(c)
			require.NoError(t, c.Request.MultipartForm.RemoveAll())
		})
		w := httptest.NewRecorder()
		assert.NotPanics(t, func() { r.ServeHTTP(w, newMultipartRequest(t, "/upload")) })
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, 1, seen)
		assert.Equal(t, 0, multipartTempFiles(t, tempDir))
	})
	t.Run("NoForm", func(t *testing.T) {
		r := gin.New()
		r.Use(RemoveMultipartForms())
		r.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.NotPanics(t, func() { removeMultipartForm(nil) })
	})
}

// ctxKey is a context key for tests that replace the request.
type ctxKey struct{}
