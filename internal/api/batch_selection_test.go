package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// cancelAndWaitForShareWorker cancels the ShareWorker and waits up to wait * 250ms for it to exit
func cancelAndWaitForShareWorker(t testing.TB, wait int) {
	t.Cleanup(func() {
		mutex.ShareWorker.Cancel()
		count := 0
		for count < wait {
			if !mutex.ShareWorker.Running() {
				break
			}
			time.Sleep(250)
		}
	})
}

// TestBatchSelection checks that the batch routes refuse a selection entry that is not a UID of its field's kind.
func TestBatchSelection(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)

	// Disable rate limiting for this test or it will fail on count > 2
	oldDownload := limiter.Download
	oldAuth := limiter.Auth
	t.Cleanup(func() { limiter.Auth = oldAuth; limiter.Download = oldDownload })
	limiter.Auth = limiter.NewLimit(rate.Inf, 0)
	limiter.Download = limiter.NewLimit(rate.Inf, 0)

	app, router, _ := NewApiTest()
	BatchPhotosArchive(router)
	BatchPhotosRestore(router)
	BatchPhotosApprove(router)
	BatchPhotosPrivate(router)
	BatchPhotosDelete(router)
	AddPhotosToAlbum(router)
	ZipCreate(router)

	routes := []string{
		"/api/v1/batch/photos/archive",
		"/api/v1/batch/photos/restore",
		"/api/v1/batch/photos/approve",
		"/api/v1/batch/photos/private",
		"/api/v1/batch/photos/delete",
		"/api/v1/albums/as6sg6bxpogaaba8/photos",
	}

	// Valid entries that match no picture, so that no fixture changes.
	valid := map[string]string{
		"photos":   rnd.GenerateUID(entity.PhotoUID),
		"files":    rnd.GenerateUID(entity.FileUID),
		"albums":   rnd.GenerateUID(entity.AlbumUID),
		"labels":   rnd.GenerateUID(entity.LabelUID),
		"places":   "zz:no-such-place",
		"subjects": rnd.GenerateUID(entity.SubjectUID),
	}

	for _, route := range routes {
		for field, uid := range valid {
			for _, value := range []string{"", "null", "0", "|", uid + "|" + uid} {
				if field == "places" && value != "" {
					continue
				}

				r := PerformRequestWithBody(app, http.MethodPost, route, fmt.Sprintf(`{%q: [%q]}`, field, value))
				assert.Equal(t, http.StatusBadRequest, r.Code, "%s %s %q", route, field, value)
				assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), "%s %s %q", route, field, value)
			}

			r := PerformRequestWithBody(app, http.MethodPost, route, fmt.Sprintf(`{%q: [%q]}`, field, uid))
			assert.NotEqual(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), "%s %s", route, field)
		}

		// A folder UID is a valid entry of the files field.
		r := PerformRequestWithBody(app, http.MethodPost, route, fmt.Sprintf(`{"files": [%q]}`, rnd.GenerateUID(entity.FolderUID)))
		assert.NotEqual(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), route)

		// An empty selection is reported as such.
		r = PerformRequestWithBody(app, http.MethodPost, route, `{"photos": []}`)
		assert.Equal(t, http.StatusBadRequest, r.Code, route)
		assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String(), route)
	}

	// Archive downloads refuse such an entry as well.
	for _, field := range []string{"photos", "files", "albums", "labels", "places", "subjects"} {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/zip", fmt.Sprintf(`{%q: [""]}`, field))
		assert.Equal(t, http.StatusBadRequest, r.Code, field)
		assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), field)
	}

	// A selection holds at most form.MaxSelectionItems different entries.
	photoUIDs := func(n int) string {
		uids := make([]string, n)
		for i := range uids {
			uids[i] = fmt.Sprintf("%q", rnd.GenerateUID(entity.PhotoUID))
		}
		return "[" + strings.Join(uids, ",") + "]"
	}

	for _, route := range append(routes, "/api/v1/zip") {
		r := PerformRequestWithBody(app, http.MethodPost, route, `{"photos": `+photoUIDs(form.MaxSelectionItems+1)+`}`)
		assert.Equal(t, http.StatusBadRequest, r.Code, route)
		assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), route)
		r = PerformRequestWithBody(app, http.MethodPost, route, `{"photos": `+photoUIDs(form.MaxSelectionItems)+`}`)
		assert.NotEqual(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), route)
	}
}

// TestSelectionMaxItems checks that the other routes that accept a selection refuse more than form.MaxSelectionItems
// different entries.
func TestSelectionMaxItems(t *testing.T) {
	testentity.CleanupTestSaveAlbums(t, "holiday-2030")
	testentity.CleanupTestSaveFileShares(t, "FileShare1")
	cancelAndWaitForShareWorker(t, 240)
	app, router, _ := NewApiTest()
	BatchPhotosEdit(router)
	UploadToService(router)

	// Removing pictures from an album stores a hidden entry for each UID, so remove those of the generated UIDs.
	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Where("album_uid = ? AND hidden = ? AND photo_uid NOT IN (SELECT photo_uid FROM photos)", "as6sg6bxpogaaba8", true).Delete(&entity.PhotoAlbum{}).Error)
	})
	BatchLabelsDelete(router)
	BatchAlbumsDelete(router)
	CloneAlbums(router)
	RemovePhotosFromAlbum(router)

	uids := func(prefix byte, n int) string {
		result := make([]string, n)
		for i := range result {
			result[i] = fmt.Sprintf("%q", rnd.GenerateUID(prefix))
		}
		return "[" + strings.Join(result, ",") + "]"
	}

	requests := map[string]func(n int) *httptest.ResponseRecorder{
		"BatchPhotosEdit": func(n int) *httptest.ResponseRecorder {
			return PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/edit", `{"photos": `+uids(entity.PhotoUID, n)+`}`)
		},
		"UploadToService": func(n int) *httptest.ResponseRecorder {
			return PerformRequestWithBody(app, http.MethodPost, "/api/v1/services/1000000/upload", `{"folder": "/Photos", "selection": {"photos": `+uids(entity.PhotoUID, n)+`}}`)
		},
		"BatchLabelsDelete": func(n int) *httptest.ResponseRecorder {
			return PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/labels/delete", `{"labels": `+uids(entity.LabelUID, n)+`}`)
		},
		"BatchAlbumsDelete": func(n int) *httptest.ResponseRecorder {
			return PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/albums/delete", `{"albums": `+uids(entity.AlbumUID, n)+`}`)
		},
		"CloneAlbums": func(n int) *httptest.ResponseRecorder {
			return PerformRequestWithBody(app, http.MethodPost, "/api/v1/albums/as6sg6bxpogaaba8/clone", `{"albums": `+uids(entity.AlbumUID, n)+`}`)
		},
		"RemovePhotosFromAlbum": func(n int) *httptest.ResponseRecorder {
			return PerformRequestWithBody(app, http.MethodDelete, "/api/v1/albums/as6sg6bxpogaaba8/photos", `{"photos": `+uids(entity.PhotoUID, n)+`}`)
		},
	}

	for name, req := range requests {
		t.Run(name, func(t *testing.T) {
			r := req(form.MaxSelectionItems + 1)
			assert.Equal(t, http.StatusBadRequest, r.Code)
			assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String())
			r = req(form.MaxSelectionItems)
			assert.NotEqual(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String())
		})
	}
}

// TestSelectionDuplicates checks that a selection entry listed many times acts once.
func TestSelectionDuplicates(t *testing.T) {
	app, router, _ := NewApiTest()
	CreateAlbum(router)
	CloneAlbums(router)

	r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/albums", `{"Title": "Clone Duplicates Target"}`)
	require.Equal(t, http.StatusCreated, r.Code)
	target := gjson.Get(r.Body.String(), "UID").String()
	t.Cleanup(func() {
		if a, err := entity.CachedAlbumByUID(target); err == nil {
			_ = a.DeletePermanently()
		}
	})

	// The folder album of the scope tests, cloned once and listed 1000 times.
	const source = "as6sg6bipogaaba1"
	once := PerformRequestWithBody(app, http.MethodPost, "/api/v1/albums/"+target+"/clone", `{"albums": ["`+source+`"]}`)
	require.Equal(t, http.StatusOK, once.Code)
	n := len(gjson.Get(once.Body.String(), "added").Array())
	require.Positive(t, n)

	albums := make([]string, 1000)
	for i := range albums {
		albums[i] = fmt.Sprintf("%q", source)
	}

	repeated := PerformRequestWithBody(app, http.MethodPost, "/api/v1/albums/"+target+"/clone", `{"albums": [`+strings.Join(albums, ",")+`]}`)
	require.Equal(t, http.StatusOK, repeated.Code)
	assert.Len(t, gjson.Get(repeated.Body.String(), "added").Array(), n)
}

// TestSelectionRepeatedEntry checks that a selection entry listed more often than SQLite accepts as bind variables
// is answered like the entry listed once; MariaDB and PostgreSQL accept that many, so there it passes either way.
func TestSelectionRepeatedEntry(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	testentity.CleanupTestSaveFileShares(t, "FileShare1")
	cancelAndWaitForShareWorker(t, 240)
	app, router, _ := NewApiTest()
	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Where("album_uid = ? AND hidden = ? AND photo_uid NOT IN (SELECT photo_uid FROM photos)", "as6sg6bxpogaaba8", true).Delete(&entity.PhotoAlbum{}).Error)
	})
	BatchPhotosArchive(router)
	BatchPhotosRestore(router)
	BatchPhotosApprove(router)
	BatchPhotosPrivate(router)
	BatchPhotosDelete(router)
	BatchLabelsDelete(router)
	BatchAlbumsDelete(router)
	ZipCreate(router)
	UploadToService(router)
	RemovePhotosFromAlbum(router)

	// repeat returns a JSON list with the UID n times.
	repeat := func(uid string, n int) string {
		return "[" + strings.TrimSuffix(strings.Repeat(fmt.Sprintf("%q,", uid), n), ",") + "]"
	}

	photo := rnd.GenerateUID(entity.PhotoUID)

	for route, body := range map[string]func(n int) string{
		"/api/v1/batch/photos/archive": func(n int) string { return `{"photos": ` + repeat(photo, n) + `}` },
		"/api/v1/batch/photos/restore": func(n int) string { return `{"photos": ` + repeat(photo, n) + `}` },
		"/api/v1/batch/photos/approve": func(n int) string { return `{"photos": ` + repeat(photo, n) + `}` },
		"/api/v1/batch/photos/private": func(n int) string { return `{"photos": ` + repeat(photo, n) + `}` },
		"/api/v1/batch/photos/delete":  func(n int) string { return `{"photos": ` + repeat(photo, n) + `}` },
		"/api/v1/batch/labels/delete":  func(n int) string { return `{"labels": ` + repeat("ls6sg6bzzzzzzzzz", n) + `}` },
		"/api/v1/batch/albums/delete":  func(n int) string { return `{"albums": ` + repeat("as6sg6bzzzzzzzzz", n) + `}` },
		"/api/v1/zip":                  func(n int) string { return `{"photos": ` + repeat(photo, n) + `}` },
		"/api/v1/services/1000000/upload": func(n int) string {
			return `{"folder": "/Photos", "selection": {"photos": ` + repeat(photo, n) + `}}`
		},
	} {
		t.Run(route, func(t *testing.T) {
			once := PerformRequestWithBody(app, http.MethodPost, route, body(1))
			repeated := PerformRequestWithBody(app, http.MethodPost, route, body(33000))
			assert.Equal(t, once.Code, repeated.Code)
			assert.Equal(t, gjson.Get(once.Body.String(), "error").String(), gjson.Get(repeated.Body.String(), "error").String())
		})
	}

	// Removing pictures from an album acts on each picture once.
	r := PerformRequestWithBody(app, http.MethodDelete, "/api/v1/albums/as6sg6bxpogaaba8/photos", `{"photos": `+repeat(photo, 1000)+`}`)
	assert.Equal(t, http.StatusOK, r.Code)
	assert.Len(t, gjson.Get(r.Body.String(), "photos").Array(), 1)
}
