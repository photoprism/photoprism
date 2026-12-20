package api

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin/binding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/form"
)

// newMultipartSearchRequest returns a request for target whose body is a multipart form with search fields
// and a file larger than any parser keeps in memory, so that parsing the body writes a temporary file.
func newMultipartSearchRequest(t *testing.T, method, target string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	require.NoError(t, mw.WriteField("q", "from-body"))
	require.NoError(t, mw.WriteField("count", "1"))
	_, err := mw.CreateFormFile("files", "large.jpg")
	require.NoError(t, err)
	n := buf.Len()
	require.NoError(t, mw.Close())
	b := buf.Bytes()
	body := io.MultiReader(bytes.NewReader(b[:n]), io.LimitReader(fillReader{}, multipartFileSize), bytes.NewReader(b[n:]))
	req := httptest.NewRequest(method, target, body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

// multipartFileSize exceeds the memory any multipart parser in use keeps for files.
const multipartFileSize = 32<<20 + 1

// fillReader is an endless reader of the byte x.
type fillReader struct{}

// Read implements io.Reader.
func (fillReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

func TestQueryForm(t *testing.T) {
	t.Run("Name", func(t *testing.T) {
		assert.Equal(t, "query", QueryForm.Name())
	})
	t.Run("SameAsForm", func(t *testing.T) {
		queries := []string{
			"",
			"count=10",
			"q=cat&count=50&offset=100&order=newest&merged=true&public=true",
			"q=cat&q=dog&count=5&count=7",
			"q=" + url.QueryEscape("label:\"cat|dog\" year:2020") + "&photo=1&video=false",
			"lat=48.5&lng=8.2&dist=20&s=ariqwb43p5dh9h13&quality=3",
			"q=&count=&favorite=",
			"unknown=1&count=3",
		}
		for _, q := range queries {
			formReq := httptest.NewRequest(http.MethodGet, "/api/v1/photos?"+q, nil)
			queryReq := httptest.NewRequest(http.MethodGet, "/api/v1/photos?"+q, nil)
			var want, got form.SearchPhotos
			wantErr := binding.Form.Bind(formReq, &want)
			gotErr := QueryForm.Bind(queryReq, &got)
			assert.Equal(t, wantErr, gotErr, q)
			assert.Equal(t, want, got, q)
			var wantAlbums, gotAlbums form.SearchAlbums
			assert.Equal(t, binding.Form.Bind(formReq, &wantAlbums), QueryForm.Bind(queryReq, &gotAlbums), q)
			assert.Equal(t, wantAlbums, gotAlbums, q)
		}
	})
	t.Run("RepeatedKeys", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/photos?q=cat&q=dog&count=5&count=7", nil)
		var frm form.SearchPhotos
		require.NoError(t, QueryForm.Bind(req, &frm))
		assert.Equal(t, "cat", frm.Query)
		assert.Equal(t, 5, frm.Count)
	})
	t.Run("IgnoresBody", func(t *testing.T) {
		tempDir := t.TempDir()
		t.Setenv("TMPDIR", tempDir)
		req := newMultipartSearchRequest(t, http.MethodGet, "/api/v1/photos?q=from-query&count=10")
		var frm form.SearchPhotos
		require.NoError(t, QueryForm.Bind(req, &frm))
		assert.Equal(t, "from-query", frm.Query)
		assert.Equal(t, 10, frm.Count)
		assert.Nil(t, req.MultipartForm)
		assert.Equal(t, 0, countTempFiles(t, tempDir))
		n, err := io.Copy(io.Discard, req.Body)
		require.NoError(t, err)
		assert.Greater(t, n, int64(multipartFileSize))
	})
	t.Run("InvalidQuery", func(t *testing.T) {
		for _, q := range []string{"x=%zz", "a=1;b=2"} {
			var want, got form.SearchPhotos
			wantErr := binding.Form.Bind(httptest.NewRequest(http.MethodGet, "/?"+q, nil), &want)
			gotErr := QueryForm.Bind(httptest.NewRequest(http.MethodGet, "/?"+q, nil), &got)
			require.Error(t, gotErr, q)
			assert.Equal(t, wantErr, gotErr, q)
		}
	})
	t.Run("DatesInUTC", func(t *testing.T) {
		want := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)
		target := "/api/v1/photos?count=10&taken=2020-01-02&before=2020-01-02&after=2020-01-02"
		var frm form.SearchPhotos
		require.NoError(t, QueryForm.Bind(httptest.NewRequest(http.MethodGet, target, nil), &frm))
		var geo form.SearchPhotosGeo
		require.NoError(t, QueryForm.Bind(httptest.NewRequest(http.MethodGet, target, nil), &geo))
		for _, got := range []time.Time{frm.Taken, frm.Before, frm.After, geo.Taken, geo.Before, geo.After} {
			assert.Same(t, time.UTC, got.Location(), got.String())
			assert.True(t, want.Equal(got), got.String())
			assert.Equal(t, "2020-01-02", got.UTC().Format("2006-01-02"))
		}
	})
	t.Run("NoURL", func(t *testing.T) {
		var frm form.SearchPhotos
		assert.ErrorIs(t, QueryForm.Bind(&http.Request{}, &frm), errMissingRequestURL)
		assert.ErrorIs(t, QueryForm.Bind(nil, &frm), errMissingRequestURL)
	})
}
