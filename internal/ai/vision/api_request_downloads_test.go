package vision

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/vision/ollama"
	"github.com/photoprism/photoprism/internal/api/download"
	"github.com/photoprism/photoprism/pkg/http/scheme"
	"github.com/photoprism/photoprism/pkg/media"
)

// downloadID returns the ID of a temporary download from its URL.
func downloadID(imageUrl string) string {
	return strings.TrimPrefix(imageUrl, DownloadUrl+"/")
}

// registered reports whether the temporary download can still be fetched.
func registered(id string) bool {
	_, err := download.Find(id)
	return err == nil
}

func TestApiRequest_releaseDownloads(t *testing.T) {
	t.Run("Images", func(t *testing.T) {
		req, err := NewApiRequestImages(Files{samplesPath + "/chameleon_lime.jpg", samplesPath + "/dog_orange.jpg"}, scheme.Https, media.SrcLocal)
		require.NoError(t, err)
		require.Len(t, req.Images, 2)
		for _, u := range req.Images {
			assert.True(t, registered(downloadID(u)))
		}
		req.releaseDownloads()
		for _, u := range req.Images {
			assert.False(t, registered(downloadID(u)))
		}
		assert.Empty(t, req.downloads)
	})
	t.Run("Url", func(t *testing.T) {
		req, err := NewApiRequestUrl(samplesPath+"/chameleon_lime.jpg", scheme.Https, media.SrcLocal)
		require.NoError(t, err)
		require.True(t, registered(downloadID(req.Url)))
		req.releaseDownloads()
		assert.False(t, registered(downloadID(req.Url)))
	})
	t.Run("Nil", func(t *testing.T) {
		var req *ApiRequest
		req.releaseDownloads()
	})
}

func TestNewApiRequestImages_Downloads(t *testing.T) {
	t.Run("ReleasedOnError", func(t *testing.T) {
		n := download.Count()
		req, err := NewApiRequestImages(Files{samplesPath + "/chameleon_lime.jpg", samplesPath + "/missing.jpg"}, scheme.Https, media.SrcLocal)
		assert.Error(t, err)
		assert.Nil(t, req)
		assert.Equal(t, n, download.Count())
	})
}

func TestPerformApiRequest_Downloads(t *testing.T) {
	t.Run("ReleasedAfterRequest", func(t *testing.T) {
		req, err := NewApiRequestImages(Files{samplesPath + "/chameleon_lime.jpg"}, scheme.Https, media.SrcLocal)
		require.NoError(t, err)
		id := downloadID(req.Images[0])
		req.Format = FormatJSON
		req.ResponseFormat = ApiFormatOllama

		// The download stays available while the service handles the request.
		var duringRequest bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			duringRequest = registered(id)
			assert.NoError(t, json.NewEncoder(w).Encode(ollama.Response{
				Model:    "qwen2.5vl:latest",
				Response: `{"labels":[{"name":"test","confidence":0.9,"topicality":0.8}]}`,
			}))
		}))
		defer server.Close()

		_, err = PerformApiRequest(req, server.URL, http.MethodPost, "")
		require.NoError(t, err)
		assert.True(t, duringRequest)
		assert.False(t, registered(id))
	})
	t.Run("ReleasedOnError", func(t *testing.T) {
		req, err := NewApiRequestImages(Files{samplesPath + "/chameleon_lime.jpg"}, scheme.Https, media.SrcLocal)
		require.NoError(t, err)
		id := downloadID(req.Images[0])
		_, err = PerformApiRequest(req, "invalid uri", http.MethodPost, "")
		assert.Error(t, err)
		assert.False(t, registered(id))
	})
}
