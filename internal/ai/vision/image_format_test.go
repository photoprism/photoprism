package vision

import (
	"bytes"
	"image"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/vision/ollama"
	"github.com/photoprism/photoprism/internal/ai/vision/openai"
	"github.com/photoprism/photoprism/pkg/media"
)

// TestGenerateCaption_UnsupportedImage checks that a caller image in a format not accepted never reaches a service.
func TestGenerateCaption_UnsupportedImage(t *testing.T) {
	prevConfig := Config
	t.Cleanup(func() { Config = prevConfig })

	var gifData bytes.Buffer
	require.NoError(t, gif.Encode(&gifData, image.NewGray(image.Rect(0, 0, 8, 8)), nil))
	gifUrl := media.DataUrl(&gifData)

	for _, engine := range []string{openai.EngineName, ollama.EngineName} {
		t.Run(engine, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer server.Close()

			model := &Model{Type: ModelTypeCaption, Name: "caption-test", Engine: engine, Service: Service{Uri: server.URL, Key: "test-key"}}
			model.ApplyEngineDefaults()
			Config = &ConfigValues{Models: Models{model}, Thresholds: DefaultThresholds}

			_, _, err := GenerateCaption(Files{gifUrl}, media.SrcRemote)
			assert.ErrorIs(t, err, media.ErrUnsupportedImage)
			assert.Equal(t, int32(0), requests.Load())

			// A JPEG reaches the service, which answers with an error.
			_, _, err = GenerateCaption(Files{sampleImageDataUrl(t)}, media.SrcRemote)
			assert.Error(t, err)
			assert.Equal(t, int32(1), requests.Load())
		})
	}
}
