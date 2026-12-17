package api

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// errReader fails every read, as a connection that drops mid-body would.
type errReader struct{}

// Read returns an error.
func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestReadRequestBody(t *testing.T) {
	newContext := func(body string) (*gin.Context, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))

		return c, w
	}

	t.Run("Success", func(t *testing.T) {
		c, _ := newContext(`{"Name":"Jane"}`)

		body, ok := readRequestBody(c, 64)
		require.True(t, ok)
		assert.Equal(t, `{"Name":"Jane"}`, string(body))
		assert.False(t, c.IsAborted())
	})
	t.Run("ExactLimit", func(t *testing.T) {
		c, _ := newContext(strings.Repeat("x", 64))

		body, ok := readRequestBody(c, 64)
		require.True(t, ok)
		assert.Len(t, body, 64)
	})
	t.Run("InvalidLimit", func(t *testing.T) {
		// Without a positive bound the body is not read at all, rather than read unbounded.
		c, w := newContext(`{"Name":"Jane"}`)

		body, ok := readRequestBody(c, 0)
		assert.False(t, ok)
		assert.Nil(t, body)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
	t.Run("TooLarge", func(t *testing.T) {
		c, w := newContext(strings.Repeat("x", 65))

		body, ok := readRequestBody(c, 64)
		assert.False(t, ok)
		assert.Nil(t, body)
		assert.True(t, c.IsAborted())
		assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	})
	t.Run("ReadError", func(t *testing.T) {
		c, w := newContext("")
		c.Request.Body = errReaderCloser{}

		_, ok := readRequestBody(c, 64)
		assert.False(t, ok)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
	t.Run("NoBody", func(t *testing.T) {
		c, _ := newContext("")
		c.Request.Body = nil

		body, ok := readRequestBody(c, 64)
		assert.True(t, ok)
		assert.Empty(t, body)
	})
}

// errReaderCloser is an errReader that can be closed.
type errReaderCloser struct{ errReader }

// Close does nothing.
func (errReaderCloser) Close() error { return nil }

// TestDiscardRequestBody checks that the rest of the body is read and that read errors are ignored.
func TestDiscardRequestBody(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		body := strings.NewReader(`{"albums":[]}` + strings.Repeat(" ", 64*1024))
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPut, "/", body)
		var frm struct{ Albums []string }
		require.NoError(t, c.BindJSON(&frm))
		require.NotZero(t, body.Len(), "binding must leave the rest of the body unread")
		discardRequestBody(c)
		assert.Zero(t, body.Len(), "the body must be read to the end")
	})
	t.Run("ReadError", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPut, "/", errReader{})
		assert.NotPanics(t, func() { discardRequestBody(c) })
	})
	t.Run("NoBody", func(t *testing.T) {
		assert.NotPanics(t, func() { discardRequestBody(nil) })
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		assert.NotPanics(t, func() { discardRequestBody(c) })
	})
}

func TestMultipartForm(t *testing.T) {
	newContext := func(t *testing.T, build func(mw *multipart.Writer)) *gin.Context {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		build(mw)
		require.NoError(t, mw.Close())
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", &body)
		c.Request.Header.Set("Content-Type", mw.FormDataContentType())
		return c
	}
	addFile := func(t *testing.T, mw *multipart.Writer, name string, data []byte) {
		t.Helper()
		fw, err := mw.CreateFormFile("files", name)
		require.NoError(t, err)
		_, err = fw.Write(data)
		require.NoError(t, err)
	}

	t.Run("Success", func(t *testing.T) {
		small := bytes.Repeat([]byte{'s'}, 1024)
		large := bytes.Repeat([]byte{'l'}, int(MaxMultipartMemoryBytes)+1)
		c := newContext(t, func(mw *multipart.Writer) {
			addFile(t, mw, "small.jpg", small)
			addFile(t, mw, "large.jpg", large)
		})
		f, err := multipartForm(c)
		require.NoError(t, err)
		t.Cleanup(func() { _ = f.RemoveAll() })
		require.Len(t, f.File["files"], 2)
		for i, want := range [][]byte{small, large} {
			r, err := f.File["files"][i].Open()
			require.NoError(t, err)
			got, err := io.ReadAll(r)
			require.NoError(t, err)
			assert.NoError(t, r.Close())
			assert.Equal(t, want, got)
		}
	})
	t.Run("LargeFileNotBuffered", func(t *testing.T) {
		data := bytes.Repeat([]byte{'x'}, 24<<20)
		c := newContext(t, func(mw *multipart.Writer) { addFile(t, mw, "large.jpg", data) })

		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		f, err := multipartForm(c)
		runtime.ReadMemStats(&after)

		require.NoError(t, err)
		t.Cleanup(func() { _ = f.RemoveAll() })
		r, err := f.File["files"][0].Open()
		require.NoError(t, err)
		_, onDisk := r.(*os.File)
		assert.NoError(t, r.Close())
		assert.True(t, onDisk)
		assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(8*MaxMultipartMemoryBytes))
	})
	t.Run("Boundary", func(t *testing.T) {
		// A file up to the memory bound stays in memory, a larger one is written to a temporary file.
		for _, delta := range []int{-1, 0, 1} {
			data := bytes.Repeat([]byte{'b'}, int(MaxMultipartMemoryBytes)+delta)
			c := newContext(t, func(mw *multipart.Writer) { addFile(t, mw, "edge.jpg", data) })

			f, err := multipartForm(c)
			require.NoError(t, err)
			r, err := f.File["files"][0].Open()
			require.NoError(t, err)
			_, onDisk := r.(*os.File)
			saved, readErr := io.ReadAll(r)
			assert.NoError(t, r.Close())
			assert.NoError(t, f.RemoveAll())
			require.NoError(t, readErr)

			assert.Equal(t, delta > 0, onDisk, "delta %d", delta)
			assert.Equal(t, data, saved, "delta %d", delta)
		}
	})
	t.Run("ValuesAboveBound", func(t *testing.T) {
		c := newContext(t, func(mw *multipart.Writer) {
			require.NoError(t, mw.WriteField("note", strings.Repeat("v", int(MaxMultipartMemoryBytes)+11<<20)))
		})
		_, err := multipartForm(c)
		assert.True(t, IsRequestBodyTooLarge(err), "%v", err)
	})
	t.Run("InvalidQuery", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		c := newContext(t, func(mw *multipart.Writer) {
			addFile(t, mw, "large.jpg", bytes.Repeat([]byte{'x'}, int(MaxMultipartMemoryBytes)+1))
		})
		c.Request.URL.RawQuery = "x=%zz"
		f, err := multipartForm(c)
		assert.ErrorAs(t, err, new(url.EscapeError))
		assert.Nil(t, f)
		assert.Nil(t, c.Request.MultipartForm)
		matches, _ := filepath.Glob(filepath.Join(tempDir, "multipart-*"))
		assert.Empty(t, matches)
	})
	t.Run("NotMultipart", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}"))
		_, err := multipartForm(c)
		assert.ErrorIs(t, err, http.ErrNotMultipart)
	})
	t.Run("NoRequest", func(t *testing.T) {
		_, err := multipartForm(nil)
		assert.ErrorIs(t, err, http.ErrNotMultipart)
	})
}

func TestRemoveMultipartForm(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, err := mw.CreateFormFile("files", "large.jpg")
		require.NoError(t, err)
		_, err = fw.Write(bytes.Repeat([]byte{'x'}, int(MaxMultipartMemoryBytes)+1))
		require.NoError(t, err)
		require.NoError(t, mw.Close())
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", &body)
		c.Request.Header.Set("Content-Type", mw.FormDataContentType())
		f, err := multipartForm(c)
		require.NoError(t, err)
		matches, _ := filepath.Glob(filepath.Join(tempDir, "multipart-*"))
		require.Len(t, matches, 1)
		RemoveMultipartForm(f)
		matches, _ = filepath.Glob(filepath.Join(tempDir, "multipart-*"))
		assert.Empty(t, matches)
		RemoveMultipartForm(f)
	})
	t.Run("Nil", func(t *testing.T) {
		assert.NotPanics(t, func() { RemoveMultipartForm(nil) })
	})
}
