package api

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChangeFileOrientation_Errors checks the status and log level of orientation changes that cannot be made.
func TestChangeFileOrientation_Errors(t *testing.T) {
	app, router, conf := NewApiTest()
	ChangeFileOrientation(router)

	if conf.DisableExifTool() {
		t.Skip("exiftool is disabled")
	}

	folder, dir := fileTestFolder(t, conf, "orientation")

	t.Run("MissingOriginal", func(t *testing.T) {
		photo, files := newTestPhoto(t, folder, dir, "missing", "./testdata/london_160x160.jpg", "missing.jpg")
		require.NoError(t, os.Remove(filepath.Join(dir, "missing.jpg")))
		hook := captureLog(t)

		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/photos/"+photo.PhotoUID+"/files/"+files[0].FileUID+"/orientation", `{"Orientation": 6}`)
		assert.Equal(t, http.StatusNotFound, r.Code)
		assert.True(t, slices.ContainsFunc(hook.AllEntries(), func(e *logrus.Entry) bool {
			return e.Level == logrus.ErrorLevel && strings.Contains(e.Message, "missing.jpg")
		}))
	})
	t.Run("ExifToolFails", func(t *testing.T) {
		orig := conf.Options().ExifToolBin
		t.Cleanup(func() { conf.Options().ExifToolBin = orig })
		conf.Options().ExifToolBin = "/bin/false"

		photo, files := newTestPhoto(t, folder, dir, "fails", "./testdata/london_160x160.jpg", "fails.jpg")
		hook := captureLog(t)

		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/photos/"+photo.PhotoUID+"/files/"+files[0].FileUID+"/orientation", `{"Orientation": 6}`)
		assert.Equal(t, http.StatusInternalServerError, r.Code)
		assert.True(t, slices.ContainsFunc(hook.AllEntries(), func(e *logrus.Entry) bool {
			return e.Level == logrus.ErrorLevel && strings.Contains(e.Message, "fails.jpg")
		}))
	})
	t.Run("UnsupportedFormat", func(t *testing.T) {
		photo, files := newTestPhoto(t, folder, dir, "animated", "./testdata/animated.png", "animated.webp")
		hook := captureLog(t)

		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/photos/"+photo.PhotoUID+"/files/"+files[0].FileUID+"/orientation", `{"Orientation": 6}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
		require.NotEmpty(t, hook.AllEntries())

		for _, e := range hook.AllEntries() {
			assert.LessOrEqual(t, logrus.InfoLevel, e.Level, e.Message)
		}

		assert.True(t, slices.ContainsFunc(hook.AllEntries(), func(e *logrus.Entry) bool {
			return strings.Contains(e.Message, "animated.webp")
		}))
	})
}
