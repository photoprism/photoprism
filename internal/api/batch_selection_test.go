package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestBatchSelection checks that the batch routes refuse a selection entry that is not a UID of its field's kind.
func TestBatchSelection(t *testing.T) {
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
}
