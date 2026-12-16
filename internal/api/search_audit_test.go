package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"
)

// TestSearchAuditWarnings checks that failed searches and invalid search forms are audited as a warning at most
// once per interval and resource, at debug level otherwise, and without the request's filter keys.
func TestSearchAuditWarnings(t *testing.T) {
	hook := captureAuditLog(t)

	origAlbums, origPhotos, origPlaces := albumsSearchWarning, photosSearchWarning, placesSearchWarning

	t.Cleanup(func() {
		albumsSearchWarning, photosSearchWarning, placesSearchWarning = origAlbums, origPhotos, origPlaces
	})

	// levels returns the levels of the audit entries that contain the text, and fails if one names a filter key.
	levels := func(t *testing.T, text string) (result []logrus.Level) {
		for _, e := range hook.AllEntries() {
			assert.NotContains(t, e.Message, "secretkey")
			if strings.Contains(e.Message, text) {
				result = append(result, e.Level)
			}
		}
		return result
	}

	cases := []struct {
		name     string
		register []func(*gin.RouterGroup)
		routes   []string
		text     string
		reset    func()
	}{
		{"Albums", []func(*gin.RouterGroup){SearchAlbums}, []string{"/api/v1/albums?count=10&q=secretkey1%3Ax", "/api/v1/albums?count=10&q=secretkey2%3Ax", "/api/v1/albums?count=secretkey3"}, "albums › search",
			func() { albumsSearchWarning = &rate.Sometimes{Interval: time.Hour} }},
		{"Photos", []func(*gin.RouterGroup){SearchPhotos, SearchPhotosView}, []string{"/api/v1/photos?count=10&q=secretkey1%3Ax", "/api/v1/photos/view?count=10&q=secretkey2%3Ax", "/api/v1/photos?count=secretkey3"}, "photos › ",
			func() { photosSearchWarning = &rate.Sometimes{Interval: time.Hour} }},
		{"Places", []func(*gin.RouterGroup){SearchGeo}, []string{"/api/v1/geo?q=secretkey1%3Ax", "/api/v1/geo?q=secretkey2%3Ax", "/api/v1/geo?dist=secretkey3"}, "places › ",
			func() { placesSearchWarning = &rate.Sometimes{Interval: time.Hour} }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hook.Reset()
			tc.reset()
			app, router, _ := NewApiTest()
			for _, register := range tc.register {
				register(router)
			}

			for _, route := range tc.routes {
				assert.Equal(t, http.StatusBadRequest, PerformRequest(app, http.MethodGet, route).Code, route)
			}

			assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel, logrus.DebugLevel}, levels(t, tc.text))
		})
	}
}
