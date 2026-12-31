package api

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/geo/s2"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// changesTest sends requests as admin and returns what was recorded.
type changesTest struct {
	send func(t *testing.T, method, path, body string) *httptest.ResponseRecorder
	log  *activitytest.Log
}

// ok sends a request that must succeed, and returns the entries.
func (c changesTest) ok(t *testing.T, method, path, body string) []activitytest.Event {
	t.Helper()

	w := c.send(t, method, path, body)
	require.Less(t, w.Code, 300, w.Body.String())
	events := c.log.Events()

	for _, e := range events {
		assert.Equal(t, []string{"admin", "succeeded"}, []string{e.UserName, e.Outcome})
	}

	return events
}

// change returns the previous and new value of a field.
func change(e activitytest.Event, uid, field string) []any {
	c, _ := e.Targets[uid][field].(map[string]any)

	if c == nil {
		return nil
	}

	return []any{c["old"], c["new"]}
}

// newChangesTest prepares requests by an admin.
func newChangesTest(t *testing.T) (changesTest, *config.Config) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	admin := AuthenticateAdmin(app, router)

	UpdatePhoto(router)
	ApprovePhoto(router)
	PhotoPrimary(router)
	PhotoUnstack(router)
	ChangeFileOrientation(router)
	LikePhoto(router)
	DislikePhoto(router)
	AddPhotoLabel(router)
	RemovePhotoLabel(router)
	UpdatePhotoLabel(router)
	CreateMarker(router)
	UpdateMarker(router)
	ClearMarkerSubject(router)
	UpdateFace(router)
	BatchPhotosEdit(router)
	BatchPhotosApprove(router)
	BatchPhotosPrivate(router)
	CreateAlbum(router)
	UpdateAlbum(router)
	DeleteAlbum(router)
	LikeAlbum(router)
	DislikeAlbum(router)
	CloneAlbums(router)
	AddPhotosToAlbum(router)
	RemovePhotosFromAlbum(router)
	BatchAlbumsDelete(router)
	CreateAlbumLink(router)
	UpdateLabel(router)
	LikeLabel(router)
	DislikeLabel(router)
	BatchLabelsDelete(router)
	UpdateSubject(router)
	LikeSubject(router)
	DislikeSubject(router)
	UpdateCamera(router)
	UpdateLens(router)

	return changesTest{log: activitytest.Start(t), send: func(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()

		if body == "" {
			return AuthenticatedRequest(app, method, path, admin)
		}

		return AuthenticatedRequestWithBody(app, method, path, body, admin)
	}}, conf
}

// TestPhotoChanges checks what the requests that change pictures record.
func TestPhotoChanges(t *testing.T) {
	c, conf := newChangesTest(t)
	isolateDeleteStorage(t, conf)
	folder := batchDeleteTestFolder(t, conf)
	photo, _ := batchDeleteTestPhoto(t, conf, folder, "first")
	other, _ := batchDeleteTestPhoto(t, conf, folder, "second")
	uid, path := photo.PhotoUID, "/api/v1/photos/"+photo.PhotoUID

	t.Run("Update", func(t *testing.T) {
		events := c.ok(t, http.MethodPut, path, `{"Title": "Harbor at Dusk", "TitleSrc": "manual", "Details": {"Notes": "A note", "NotesSrc": "manual"}}`)
		require.Equal(t, []string{"update/photo"}, activitytest.Names(events))
		assert.Equal(t, map[string]any{"old": photo.PhotoTitle, "new": "Harbor at Dusk", "src": "manual"}, events[0].Targets[uid]["Title"])
		assert.Equal(t, []any{"", "A note"}, change(events[0], uid, "Notes"))
		assert.NotContains(t, events[0].Targets[uid], "TitleSrc")
		assert.Equal(t, folder+"/first.jpg", events[0].Path)
		assert.Empty(t, c.ok(t, http.MethodPut, path, `{"Title": "Harbor at Dusk"}`), "nothing was changed")

		// Without its source, a value can be replaced automatically.
		assert.Equal(t, []any{"", "manual"}, change(c.ok(t, http.MethodPut, path, `{"TakenSrc": "manual"}`)[0], uid, "TakenSrc"))
		assert.Equal(t, []any{"manual", ""}, change(c.ok(t, http.MethodPut, path, `{"TakenSrc": ""}`)[0], uid, "TakenSrc"))
		assert.Equal(t, "s2:4777ee456dd4", change(c.ok(t, http.MethodPut, path, `{"CellID": "s2:4777ee456dd4"}`)[0], uid, "Cell")[1])
	})
	t.Run("CameraAndLens", func(t *testing.T) {
		camera, lens := entity.CameraFixtures["canon-eos-6d"], entity.LensFixtures["lens-f-380"]
		events := c.ok(t, http.MethodPut, path, fmt.Sprintf(`{"CameraID": %d, "LensID": %d, "CameraSrc": "manual"}`, camera.ID, lens.ID))
		require.Equal(t, []string{"update/photo"}, activitytest.Names(events))
		assert.NotContains(t, events[0].Targets[uid], "CameraID")

		for field, id := range map[string]uint{"Camera": camera.ID, "Lens": lens.ID} {
			assert.EqualValues(t, id, change(events[0], uid, field)[1])
		}

		assert.Equal(t, camera.CameraName, events[0].Targets[uid]["Camera"].(map[string]any)["names"].(map[string]any)[strconv.Itoa(int(camera.ID))])
		assert.Equal(t, lens.LensName, events[0].Targets[uid]["Lens"].(map[string]any)["names"].(map[string]any)[strconv.Itoa(int(lens.ID))])
	})
	t.Run("NewPosition", func(t *testing.T) {
		// The category of the location is a label.
		cell := entity.CellFixtures["caravan park"]
		lat, lng := s2.LatLng(cell.ID)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Where("label_name = ?", "Camping").UpdateColumn("deleted_at", entity.Now()).Error)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Label{}).Where("label_name = ?", "Camping").UpdateColumn("deleted_at", nil).Error)
		})
		events := c.ok(t, http.MethodPut, path, fmt.Sprintf(`{"Lat": %f, "Lng": %f, "PlaceSrc": "manual"}`, lat, lng))
		require.Equal(t, []string{"label/create", "update/photo"}, activitytest.Names(events))
		assert.Equal(t, "Camping", events[0].Values["name"])
		assert.Equal(t, cell.ID, change(events[1], uid, "Cell")[1])
		assert.Contains(t, slices.Collect(maps.Values(events[1].Targets[uid]["Labels"].(map[string]any)["names"].(map[string]any))), any("Camping"))
	})
	t.Run("NamedPosition", func(t *testing.T) {
		cell := entity.CellFixtures["zinkwazi"]
		lat, lng := s2.LatLng(cell.ID)
		events := c.ok(t, http.MethodPut, path, fmt.Sprintf(`{"Lat": %f, "Lng": %f, "PlaceSrc": "manual"}`, lat, lng))
		recorded := events[len(events)-1].Targets[uid]
		assert.InDelta(t, lat, change(events[len(events)-1], uid, "Lat")[1], 0.0001)

		for field, name := range map[string]string{"Place": cell.Place.PlaceLabel, "Country": "South Africa", "Labels": "Beach"} {
			if assert.Contains(t, recorded, field) {
				names, _ := recorded[field].(map[string]any)["names"].(map[string]any)
				assert.Contains(t, slices.Collect(maps.Values(names)), any(name), field)
			}
		}

		for _, field := range []string{"PlaceID", "CellID"} {
			assert.NotContains(t, recorded, field)
		}

		// The cell does not follow from the coordinates if these have another source.
		events = c.ok(t, http.MethodPut, path, fmt.Sprintf(`{"Lat": %f, "CellID": "s2:4777ee456dd4", "PlaceSrc": "meta"}`, lat+0.0001))
		assert.Equal(t, []any{cell.ID, "s2:4777ee456dd4"}, change(events[0], uid, "Cell"))
		assert.InDelta(t, lat+0.0001, change(events[0], uid, "Lat")[1], 0.00001)
	})
	t.Run("FailedAfterSave", func(t *testing.T) {
		failDbTable(t, "update", "details")
		w := c.send(t, http.MethodPut, path, `{"Title": "Saved Partly", "TitleSrc": "manual", "Details": {"Notes": "Other", "NotesSrc": "manual"}}`)
		events := c.log.Events()

		require.Equal(t, http.StatusInternalServerError, w.Code)
		require.Equal(t, []string{"update/photo"}, activitytest.Names(events))
		assert.Equal(t, http.StatusInternalServerError, events[0].Status)
		assert.Equal(t, "Saved Partly", change(events[0], uid, "Title")[1])
		assert.NotContains(t, events[0].Targets[uid], "Notes")
	})
	t.Run("Favorite", func(t *testing.T) {
		assert.Equal(t, []any{false, true}, change(c.ok(t, http.MethodPost, path+"/like", "")[0], uid, "Favorite"))
		assert.Equal(t, []any{true, false}, change(c.ok(t, http.MethodDelete, path+"/like", "")[0], uid, "Favorite"))
		assert.Empty(t, c.ok(t, http.MethodDelete, path+"/like", ""))
	})
	t.Run("Approve", func(t *testing.T) {
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid).UpdateColumns(entity.Values{"photo_quality": 1, "deleted_at": entity.Now()}).Error)
		events := c.ok(t, http.MethodPost, path+"/approve", "")
		require.Equal(t, []string{"update/photo", "delete/restore"}, activitytest.Names(events))
		assert.Equal(t, []any{false, true}, change(events[0], uid, "Approved"))
		assert.Contains(t, events[1].Targets, uid)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid).UpdateColumn("photo_quality", 1).Error)
		events = c.ok(t, http.MethodPost, "/api/v1/batch/photos/approve", fmt.Sprintf(`{"photos": [%q, %q]}`, uid, other.PhotoUID))
		require.Equal(t, []string{"update/batch"}, activitytest.Names(events))
		assert.Len(t, events[0].Targets, 1, "the other picture was approved before")
	})
	t.Run("Private", func(t *testing.T) {
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", other.PhotoUID).UpdateColumn("photo_private", true).Error)
		events := c.ok(t, http.MethodPost, "/api/v1/batch/photos/private", fmt.Sprintf(`{"photos": [%q, %q]}`, uid, other.PhotoUID))
		require.Equal(t, []string{"update/batch"}, activitytest.Names(events))
		assert.Equal(t, []any{false, true}, change(events[0], uid, "Private"))
		assert.Equal(t, []any{true, false}, change(events[0], other.PhotoUID, "Private"))
		assert.Equal(t, 2.0, events[0].Values["count"])
	})
	t.Run("Labels", func(t *testing.T) {
		name := "Activity " + rnd.Base36(6)
		events := c.ok(t, http.MethodPost, path+"/label", fmt.Sprintf(`{"Name": %q, "Priority": 10}`, name))
		require.Equal(t, []string{"label/create", "update/photo"}, activitytest.Names(events))
		label, err := entity.FindLabel(name, false)
		require.NoError(t, err)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(label) })
		assert.Contains(t, events[0].Targets, label.LabelUID)
		assert.Equal(t, map[string]any{"src": "manual", "uncertainty": 0.0}, change(events[1], uid, "Labels")[1].(map[string]any)[label.LabelUID])

		labelPath := path + "/label/" + strconv.Itoa(int(label.ID))
		events = c.ok(t, http.MethodPut, labelPath, `{"Uncertainty": 20}`)
		require.Equal(t, []string{"update/photo"}, activitytest.Names(events))
		assert.Equal(t, 20.0, change(events[0], uid, "Labels")[1].(map[string]any)[label.LabelUID].(map[string]any)["uncertainty"])
		events = c.ok(t, http.MethodPut, labelPath, `{"Label": {"Name": "`+name+` Renamed"}}`)
		require.Contains(t, activitytest.Names(events), "label/update")

		for _, e := range events {
			if e.Channel == "label" {
				assert.Equal(t, []any{label.LabelName, label.LabelName + " Renamed"}, change(e, label.LabelUID, "Name"))
			}
		}

		events = c.ok(t, http.MethodDelete, labelPath, "")
		assert.NotContains(t, change(events[len(events)-1], uid, "Labels")[1], label.LabelUID)

		// A label that was deleted before is restored.
		require.NoError(t, label.Delete())
		events = c.ok(t, http.MethodPost, path+"/label", fmt.Sprintf(`{"Name": %q, "Priority": 10}`, name+" Renamed"))
		require.Equal(t, "label/create", activitytest.Names(events)[0])
		assert.Equal(t, true, events[0].Values["restored"])

		// A label can also be created without showing up in the picture.
		rejected := name + " Rejected"
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(&entity.Label{}, "label_name = ?", rejected) })
		events = c.ok(t, http.MethodPost, path+"/label", fmt.Sprintf(`{"Name": %q, "Uncertainty": 100}`, rejected))
		assert.Equal(t, []string{"label/create", "update/photo"}, activitytest.Names(events))
	})
	t.Run("BatchEdit", func(t *testing.T) {
		title := "Activity Batch " + rnd.Base36(6)
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "album_uid IN (SELECT album_uid FROM albums WHERE album_title = ?)", title)
			entity.UnscopedDb().Unscoped().Delete(&entity.Album{}, "album_title = ?", title)
		})
		events := c.ok(t, http.MethodPost, "/api/v1/batch/photos/edit", fmt.Sprintf(
			`{"photos": [%q, %q], "values": {"Title": {"value": "Batch", "action": "update"}, "Albums": {"action": "update", "items": [{"title": %q, "action": "add"}]}}}`, uid, other.PhotoUID, title))
		require.Equal(t, []string{"album/create", "update/batch"}, activitytest.Names(events))
		assert.Equal(t, title, events[0].Values["name"])
		assert.Equal(t, 2.0, events[1].Values["count"])

		for _, id := range []string{uid, other.PhotoUID} {
			assert.Equal(t, "Batch", change(events[1], id, "Title")[1])
			assert.Len(t, change(events[1], id, "Albums")[1], 1)
			assert.Contains(t, slices.Collect(maps.Values(events[1].Targets[id]["Albums"].(map[string]any)["names"].(map[string]any))), any(title))
		}

		assert.ElementsMatch(t, []any{"/" + folder + "/first.jpg", "/" + folder + "/second.jpg"}, events[1].Values["files"])

		// An album with a filter only remembers which pictures were removed.
		album := entity.NewUserAlbum(title, entity.AlbumManual, "", "")
		album.AlbumFilter = "public:true"
		require.NoError(t, album.Create())

		for _, action := range []string{"remove", "add"} {
			events = c.ok(t, http.MethodPost, "/api/v1/batch/photos/edit", fmt.Sprintf(
				`{"photos": [%q], "values": {"Albums": {"action": "update", "items": [{"value": %q, "action": %q}]}}}`, uid, album.AlbumUID, action))
			require.Equal(t, []string{"update/batch"}, activitytest.Names(events), action)
			assert.Equal(t, action == "remove", len(change(events[0], uid, "HiddenAlbums")[1].([]any)) == 1)
		}

		// People who are deleted or merged by others meanwhile do not belong to the request.
		person := entity.FirstOrCreateSubject(entity.NewSubject("Activity Meanwhile "+rnd.Base36(5), entity.SubjPerson, entity.SrcManual))
		require.NotNil(t, person)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(person) })
		callback := "test:delete-person"
		require.NoError(t, entity.Db().Callback().Update().Before("gorm:update").Register(callback, func(db *gorm.DB) {
			if db.Statement.Table == "photos" {
				entity.UnscopedDb().Session(&gorm.Session{NewDB: true}).Model(&entity.Subject{}).Where("subj_uid = ? AND deleted_at IS NULL", person.SubjUID).UpdateColumn("deleted_at", entity.Now())
			}
		}))
		events = c.ok(t, http.MethodPost, "/api/v1/batch/photos/edit", fmt.Sprintf(`{"photos": [%q], "values": {"Title": {"value": "Meanwhile", "action": "update"}}}`, uid))
		require.NoError(t, entity.Db().Callback().Update().Remove(callback))
		require.True(t, entity.FindSubject(person.SubjUID) == nil || entity.FindSubject(person.SubjUID).Deleted())
		assert.Equal(t, []string{"update/batch"}, activitytest.Names(events))

		// What another edit changes at the same time does not belong to a request that is refused.
		require.NoError(t, mutex.BatchEdit.Start())
		w := c.send(t, http.MethodPost, "/api/v1/batch/photos/edit", fmt.Sprintf(`{"photos": [%q], "values": {"Title": {"value": "Busy", "action": "update"}}}`, uid))
		mutex.BatchEdit.Stop()
		assert.GreaterOrEqual(t, w.Code, 400)
		assert.Empty(t, c.log.Events())

		// Without values, the request only reads the pictures.
		assert.Empty(t, c.ok(t, http.MethodPost, "/api/v1/batch/photos/edit", fmt.Sprintf(`{"photos": [%q]}`, uid)))
	})
}

// TestFileChanges checks what the requests that change the files of a picture record.
func TestFileChanges(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	c, conf := newChangesTest(t)
	folder, dir := fileTestFolder(t, conf, "activity")

	t.Run("Primary", func(t *testing.T) {
		photo, files := newTestPhoto(t, folder, dir, "primary", "./testdata/london_160x160.jpg", "p1.jpg", "p2.jpg")
		first, second := files[0], files[1]

		if second.FilePrimary {
			first, second = second, first
		}

		events := c.ok(t, http.MethodPost, "/api/v1/photos/"+photo.PhotoUID+"/files/"+second.FileUID+"/primary", "")
		require.Equal(t, []string{"update/file"}, activitytest.Names(events))
		assert.Equal(t, []any{true, false}, change(events[0], first.FileUID, "Primary"))
		assert.Equal(t, []any{false, true}, change(events[0], second.FileUID, "Primary"))
		assert.Contains(t, events[0].Targets, photo.PhotoUID)
	})
	t.Run("Orientation", func(t *testing.T) {
		if conf.DisableExifTool() {
			t.Skip("exiftool is disabled")
		}

		photo, files := newTestPhoto(t, folder, dir, "rotated", "./testdata/london_160x160.jpg", "rotated.jpg")
		events := c.ok(t, http.MethodPut, "/api/v1/photos/"+photo.PhotoUID+"/files/"+files[0].FileUID+"/orientation", `{"Orientation": 6}`)
		require.NotEmpty(t, events)
		e := events[len(events)-1]
		assert.Equal(t, "update/file", e.Channel+"/"+e.Action)
		assert.Equal(t, 6.0, change(e, files[0].FileUID, "Orientation")[1])
		assert.Contains(t, e.Targets, photo.PhotoUID)
	})
	t.Run("Unstack", func(t *testing.T) {
		photo, files := newTestPhoto(t, folder, dir, "stack", "./testdata/london_160x160.jpg", "stack.jpg", "other.jpg")
		file := files[1]

		if file.FilePrimary {
			file = files[0]
		}

		w := c.send(t, http.MethodPost, "/api/v1/photos/"+photo.PhotoUID+"/files/"+file.FileUID+"/unstack", "")
		events := c.log.Events()
		require.NotEmpty(t, events, w.Body.String())
		e := events[len(events)-1]
		assert.Equal(t, "update/file", e.Channel+"/"+e.Action)
		moved := change(e, file.FileUID, "PhotoUID")
		require.NotNil(t, moved, e.JSON())
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, photo.PhotoUID, moved[0])
		assert.Contains(t, e.Targets, moved[1], "the new picture is a target as well")
		assert.Equal(t, []any{0.0, -1.0}, change(e, photo.PhotoUID, "Stack"))

		if created := entity.FindPhoto(entity.Photo{PhotoUID: moved[1].(string)}); created != nil {
			_, _ = created.DeletePermanently()
		}
	})
}

// TestFaceChanges checks what the requests that change people and faces record.
func TestFaceChanges(t *testing.T) {
	c, conf := newChangesTest(t)
	isolateDeleteStorage(t, conf)
	folder := batchDeleteTestFolder(t, conf)
	photo, _ := batchDeleteTestPhoto(t, conf, folder, "faces")
	uid := photo.PhotoUID
	file := photo.AllFiles()[0]
	first, second := "Activity Person "+rnd.Base36(5), "Activity Other "+rnd.Base36(5)

	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.Marker{}, "file_uid = ?", file.FileUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Subject{}, "subj_name IN (?)", []string{first, second, first + " Renamed"})
	})

	w := c.send(t, http.MethodPost, "/api/v1/markers", fmt.Sprintf(`{"FileUID": %q, "Type": "face", "Src": "manual", "X": 0.3, "Y": 0.3, "W": 0.4, "H": 0.4, "SubjSrc": "manual", "Name": %q}`, file.FileUID, first))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	marker := gjson.Get(w.Body.String(), "UID").String()
	events := c.log.Events()
	require.Equal(t, []string{"subject/create", "update/photo"}, activitytest.Names(events))
	subject := entity.FindSubjectByName(first, false)
	require.NotNil(t, subject)
	assert.Equal(t, []any{first}, []any{events[0].Values["name"]})
	assert.Equal(t, []any{subject.SubjUID}, change(events[1], uid, "People")[1])
	assert.Equal(t, map[string]any{marker: map[string]any{"state": "valid", "person": subject.SubjUID, "src": "manual"}}, change(events[1], uid, "Faces")[1])

	// The person was created by the same request.
	for _, field := range []string{"People", "Faces"} {
		assert.Equal(t, map[string]any{subject.SubjUID: first}, events[1].Targets[uid][field].(map[string]any)["names"], field)
	}

	t.Run("Rename", func(t *testing.T) {
		// A name that nobody has renames the person in all pictures.
		events = c.ok(t, http.MethodPut, "/api/v1/markers/"+marker, fmt.Sprintf(`{"SubjSrc": "manual", "Name": %q}`, first+" Renamed"))
		require.Equal(t, []string{"subject/update", "update/photo"}, activitytest.Names(events))
		assert.Equal(t, []any{first, first + " Renamed"}, change(events[0], subject.SubjUID, "Name"))
	})
	t.Run("Reject", func(t *testing.T) {
		events = c.ok(t, http.MethodPut, "/api/v1/markers/"+marker, `{"Invalid": true}`)
		e := events[len(events)-1]
		require.Equal(t, "update/photo", e.Channel+"/"+e.Action)
		assert.Equal(t, "rejected", change(e, uid, "Faces")[1].(map[string]any)[marker].(map[string]any)["state"])
		require.NotEmpty(t, c.ok(t, http.MethodPut, "/api/v1/markers/"+marker, `{"Invalid": false}`))
	})
	t.Run("Clear", func(t *testing.T) {
		c.ok(t, http.MethodPut, "/api/v1/markers/"+marker, fmt.Sprintf(`{"SubjSrc": "manual", "Name": %q}`, second))
		orphan := entity.FirstOrCreateSubject(entity.NewSubject("Activity Orphan "+rnd.Base36(5), entity.SubjPerson, entity.SrcManual))
		require.NotNil(t, orphan)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(orphan) })
		events = c.ok(t, http.MethodDelete, "/api/v1/markers/"+marker+"/subject", "")
		require.NotEmpty(t, events)
		deleted := make(map[string]bool)

		for _, e := range events[:len(events)-1] {
			for target := range e.Targets {
				deleted[target] = e.Channel+"/"+e.Action == "subject/delete"
			}
		}

		// Anyone who is in no picture is deleted, too.
		assert.True(t, deleted[orphan.SubjUID])
		assert.True(t, deleted[change(events[len(events)-1], uid, "People")[0].([]any)[0].(string)])
		e := events[len(events)-1]
		assert.Equal(t, "update/photo", e.Channel+"/"+e.Action)
		assert.Empty(t, change(e, uid, "People")[1])
		assert.Len(t, change(e, uid, "People")[0], 1)
	})
	t.Run("Cluster", func(t *testing.T) {
		faceID := "ACTIVITY" + strings.ToUpper(rnd.Base36(8))
		other, _ := batchDeleteTestPhoto(t, conf, folder, "cluster")
		otherUID, otherFile := other.PhotoUID, other.AllFiles()[0]
		name, person := "Activity Cluster "+rnd.Base36(5), "Activity Named "+rnd.Base36(5)
		require.NoError(t, entity.UnscopedDb().Create(&entity.Face{ID: faceID, FaceSrc: entity.SrcAuto}).Error)
		markers := []string{rnd.GenerateUID('m'), rnd.GenerateUID('m')}

		for i, fileUID := range []string{file.FileUID, otherFile.FileUID} {
			require.NoError(t, entity.UnscopedDb().Create(&entity.Marker{MarkerUID: markers[i], FileUID: fileUID, FaceID: faceID, MarkerType: entity.MarkerFace, MarkerSrc: entity.SrcImage, X: 0.3, Y: 0.3, W: 0.4, H: 0.4}).Error)
		}

		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.Marker{}, "marker_uid IN (?)", markers)
			entity.UnscopedDb().Unscoped().Delete(&entity.Face{}, "id = ?", faceID)
			entity.UnscopedDb().Unscoped().Delete(&entity.Subject{}, "subj_name IN (?)", []string{name, person})
		})

		// Naming one face also names the others in the cluster.
		events = c.ok(t, http.MethodPut, "/api/v1/markers/"+markers[0], fmt.Sprintf(`{"SubjSrc": "manual", "Name": %q}`, name))
		require.Equal(t, []string{"subject/update", "subject/create", "update/batch"}, activitytest.Names(events))
		assert.Contains(t, events[1].Targets, change(events[0], "face/"+faceID, "SubjUID")[1])
		assert.Len(t, change(events[2], uid, "People")[1], 1)
		assert.Len(t, change(events[2], otherUID, "People")[1], 1)

		// A person who is assigned to the cluster is assigned to the faces that were matched automatically.
		subj := entity.FirstOrCreateSubject(entity.NewSubject(person, entity.SubjPerson, entity.SrcManual))
		require.NotNil(t, subj)
		body := fmt.Sprintf(`{"SubjUID": %q}`, subj.SubjUID)
		events = c.ok(t, http.MethodPut, "/api/v1/faces/"+faceID, body)
		require.Equal(t, []string{"update/batch", "subject/update"}, activitytest.Names(events))
		assert.Equal(t, []any{subj.SubjUID}, change(events[0], otherUID, "People")[1])
		assert.NotContains(t, events[0].Targets, uid, "this face was named by a user")
		assert.Equal(t, subj.SubjUID, change(events[1], "face/"+faceID, "SubjUID")[1])
		assert.Empty(t, c.ok(t, http.MethodPut, "/api/v1/faces/"+faceID, body))

		// Confirming an automatic match keeps the person, but protects it from being replaced.
		events = c.ok(t, http.MethodPut, "/api/v1/markers/"+markers[1], fmt.Sprintf(`{"SubjSrc": "manual", "Name": %q}`, person))
		require.Equal(t, []string{"update/photo"}, activitytest.Names(events))
		assert.Equal(t, "manual", change(events[0], otherUID, "Faces")[1].(map[string]any)[markers[1]].(map[string]any)["src"])
		assert.Nil(t, change(events[0], otherUID, "People"))

		// Its visibility is recorded once, not for each picture.
		events = c.ok(t, http.MethodPut, "/api/v1/faces/"+faceID, `{"Hidden": true}`)
		require.Equal(t, []string{"subject/update"}, activitytest.Names(events))
		assert.Equal(t, []any{false, true}, change(events[0], "face/"+faceID, "Hidden"))
	})
}

// TestItemChanges checks what the requests that change albums, labels, people, cameras, and lenses record.
func TestItemChanges(t *testing.T) {
	c, conf := newChangesTest(t)
	isolateDeleteStorage(t, conf)
	folder := batchDeleteTestFolder(t, conf)
	photo, _ := batchDeleteTestPhoto(t, conf, folder, "first")
	other, _ := batchDeleteTestPhoto(t, conf, folder, "second")
	title := "Activity Album " + rnd.Base36(6)

	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "album_uid IN (SELECT album_uid FROM albums WHERE album_title LIKE ?)", title+"%")
		entity.UnscopedDb().Unscoped().Delete(&entity.Album{}, "album_title LIKE ?", title+"%")
	})

	// create adds an album and returns its UID.
	create := func(t *testing.T, name string) string {
		w := c.send(t, http.MethodPost, "/api/v1/albums", fmt.Sprintf(`{"Title": %q}`, name))
		require.Less(t, w.Code, 300, w.Body.String())

		return gjson.Get(w.Body.String(), "UID").String()
	}

	uid := create(t, title)
	e := c.log.One(activity.ChannelAlbum, activity.ActionCreate)
	assert.Equal(t, []any{"admin", title, http.StatusCreated}, []any{e.UserName, e.Values["name"], e.Status})
	assert.Contains(t, e.Targets, uid)
	create(t, title)
	assert.Empty(t, c.log.Events(), "the album exists")
	path := "/api/v1/albums/" + uid

	t.Run("Album", func(t *testing.T) {
		events := c.ok(t, http.MethodPut, path, `{"Notes": "A note", "Order": "oldest"}`)
		require.Equal(t, []string{"album/update"}, activitytest.Names(events))
		assert.Equal(t, []any{"", "A note"}, change(events[0], uid, "Notes"))
		assert.Equal(t, []any{false, true}, change(c.ok(t, http.MethodPost, path+"/like", "")[0], uid, "Favorite"))
		assert.Equal(t, []any{true, false}, change(c.ok(t, http.MethodDelete, path+"/like", "")[0], uid, "Favorite"))
		assert.Empty(t, c.ok(t, http.MethodDelete, path+"/like", ""))
	})
	t.Run("AlbumCover", func(t *testing.T) {
		// The covers of moments are not selected again when they are changed.
		album := entity.NewUserAlbum(title+" Moment", entity.AlbumMoment, "", "")
		require.NoError(t, album.Create())
		hash := entity.FileFixtures.Get("exampleFileName.jpg").FileHash
		events := c.ok(t, http.MethodPut, "/api/v1/albums/"+album.AlbumUID, fmt.Sprintf(`{"Thumb": %q}`, hash))
		require.Equal(t, []string{"album/update"}, activitytest.Names(events))
		assert.Equal(t, hash, change(events[0], album.AlbumUID, "Thumb")[1])
	})
	t.Run("FilterAlbum", func(t *testing.T) {
		album := entity.NewUserAlbum(title+" Filter", entity.AlbumManual, "", "")
		album.AlbumFilter = "public:true"
		require.NoError(t, album.Create())
		photos := "/api/v1/albums/" + album.AlbumUID + "/photos"
		body := fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID)
		assert.Empty(t, c.ok(t, http.MethodPost, photos, body), "it is not hidden")
		assert.Equal(t, []any{[]any{album.AlbumUID}, []any{}}, change(c.ok(t, http.MethodDelete, photos, body)[0], photo.PhotoUID, "Albums"))
		assert.Empty(t, c.ok(t, http.MethodDelete, photos, body), "it is hidden already")
		assert.Equal(t, []any{[]any{}, []any{album.AlbumUID}}, change(c.ok(t, http.MethodPost, photos, body)[0], photo.PhotoUID, "Albums"))
	})
	t.Run("AlbumPhotos", func(t *testing.T) {
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", other.PhotoUID).UpdateColumns(entity.Values{"photo_quality": 1, "deleted_at": entity.Now()}).Error)
		events := c.ok(t, http.MethodPost, path+"/photos", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID))
		require.Equal(t, []string{"album/update"}, activitytest.Names(events))
		assert.Equal(t, []any{[]any{}, []any{uid}}, change(events[0], photo.PhotoUID, "Albums"))
		assert.Equal(t, map[string]any{uid: title}, events[0].Targets[photo.PhotoUID]["Albums"].(map[string]any)["names"])
		assert.Contains(t, events[0].Targets, uid)
		assert.Equal(t, []any{title, ""}, []any{events[0].Values["name"], events[0].Path})
		assert.Len(t, events[0].Values["files"], 1)

		// A picture that is in the album already is not named, and one that is approved and thereby restored is.
		events = c.ok(t, http.MethodPost, path+"/photos", fmt.Sprintf(`{"photos": [%q, %q]}`, photo.PhotoUID, other.PhotoUID))
		names := activitytest.Names(events)
		require.True(t, conf.Settings().Features.Review)
		require.Equal(t, []string{"album/update", "update/batch", "delete/restore"}, names)
		assert.NotContains(t, events[0].Targets, photo.PhotoUID)
		assert.Contains(t, events[2].Targets, other.PhotoUID)

		clone := create(t, title+" Clone")
		c.log.Events()
		events = c.ok(t, http.MethodPost, "/api/v1/albums/"+clone+"/clone", fmt.Sprintf(`{"albums": [%q]}`, uid))
		require.Equal(t, []string{"album/update"}, activitytest.Names(events))
		assert.Contains(t, change(events[0], photo.PhotoUID, "Albums")[1], clone)

		// A picture that several of the albums contain is named once.
		clones := []string{create(t, title+" A"), create(t, title+" B")}
		c.ok(t, http.MethodPost, "/api/v1/albums/"+clones[0]+"/photos", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID))
		events = c.ok(t, http.MethodPost, "/api/v1/albums/"+clones[1]+"/clone", fmt.Sprintf(`{"albums": [%q, %q]}`, uid, clones[0]))
		require.Equal(t, []string{"album/update"}, activitytest.Names(events))
		assert.Equal(t, 2.0, events[0].Values["count"])

		events = c.ok(t, http.MethodDelete, path+"/photos", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID))
		require.Equal(t, []string{"album/update"}, activitytest.Names(events))
		assert.NotContains(t, change(events[0], photo.PhotoUID, "Albums")[1], uid)
		assert.Empty(t, c.ok(t, http.MethodDelete, path+"/photos", fmt.Sprintf(`{"photos": [%q]}`, photo.PhotoUID)))
	})
	t.Run("DeleteAlbum", func(t *testing.T) {
		require.Less(t, c.send(t, http.MethodPost, path+"/links", `{"Slug": "activity"}`).Code, 300)
		require.Equal(t, []string{"link/create"}, activitytest.Names(c.log.Events()))
		events := c.ok(t, http.MethodDelete, path, "")
		require.Equal(t, []string{"link/delete", "album/delete"}, activitytest.Names(events))
		assert.Equal(t, title, events[1].Values["name"])
		assert.NotContains(t, events[1].Values, "permanent")
		create(t, title)
		restored := c.log.One(activity.ChannelAlbum, activity.ActionCreate)
		assert.Equal(t, true, restored.Values["restored"])
		events = c.ok(t, http.MethodPost, "/api/v1/batch/albums/delete", fmt.Sprintf(`{"albums": [%q]}`, uid))
		assert.Equal(t, []string{"album/delete"}, activitytest.Names(events))
	})
	t.Run("Label", func(t *testing.T) {
		label := entity.FirstOrCreateLabel(entity.NewLabel("Activity Label "+rnd.Base36(6), 5))
		require.NotNil(t, label)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(label) })
		labelPath := "/api/v1/labels/" + label.LabelUID
		assert.Equal(t, []any{5.0, 7.0}, change(c.ok(t, http.MethodPut, labelPath, `{"Priority": 7}`)[0], label.LabelUID, "Priority"))
		assert.Equal(t, []any{false, true}, change(c.ok(t, http.MethodPost, labelPath+"/like", "")[0], label.LabelUID, "Favorite"))
		c.ok(t, http.MethodDelete, labelPath+"/like", "")
		hash := entity.FileFixtures.Get("exampleFileName.jpg").FileHash
		assert.Equal(t, hash, change(c.ok(t, http.MethodPut, labelPath, fmt.Sprintf(`{"Thumb": %q}`, hash))[0], label.LabelUID, "Thumb")[1])
		events := c.ok(t, http.MethodPost, "/api/v1/batch/labels/delete", fmt.Sprintf(`{"labels": [%q]}`, label.LabelUID))
		require.Equal(t, []string{"label/delete"}, activitytest.Names(events))
		assert.Equal(t, label.LabelName, events[0].Values["name"])
	})
	t.Run("Subject", func(t *testing.T) {
		first := entity.FirstOrCreateSubject(entity.NewSubject("Activity First "+rnd.Base36(5), entity.SubjPerson, entity.SrcManual))
		second := entity.FirstOrCreateSubject(entity.NewSubject("Activity Second "+rnd.Base36(5), entity.SubjPerson, entity.SrcManual))
		require.NotNil(t, first)
		require.NotNil(t, second)
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.Subject{}, "subj_uid IN (?)", []string{first.SubjUID, second.SubjUID})
		})
		subjPath := "/api/v1/subjects/" + first.SubjUID
		assert.Equal(t, []any{false, true}, change(c.ok(t, http.MethodPut, subjPath, `{"Private": true}`)[0], first.SubjUID, "Private"))
		assert.Equal(t, []any{false, true}, change(c.ok(t, http.MethodPost, subjPath+"/like", "")[0], first.SubjUID, "Favorite"))
		c.ok(t, http.MethodDelete, subjPath+"/like", "")

		// The name of another person merges both.
		events := c.ok(t, http.MethodPut, subjPath, fmt.Sprintf(`{"Name": %q}`, second.SubjName))
		require.Equal(t, []string{"subject/merge"}, activitytest.Names(events))
		assert.Equal(t, []any{first.SubjName, second.SubjName}, []any{events[0].Values["name"], events[0].Values["into"]})
		assert.Contains(t, events[0].Targets, first.SubjUID)
		assert.Contains(t, events[0].Targets, second.SubjUID)
	})
	t.Run("CameraAndLens", func(t *testing.T) {
		camera, _, err := entity.AddCamera("Activity", "Camera "+rnd.Base36(5))
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = camera.Delete(false) })
		events := c.ok(t, http.MethodPut, "/api/v1/cameras/"+strconv.Itoa(int(camera.ID)), `{"Make": "Activity", "Model": "Renamed"}`)
		require.Equal(t, []string{"camera/update"}, activitytest.Names(events))
		assert.Equal(t, "Renamed", change(events[0], "camera/"+strconv.Itoa(int(camera.ID)), "Model")[1])
		lens, _, err := entity.AddLens("Activity", "Lens "+rnd.Base36(5))
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = lens.Delete(false) })
		events = c.ok(t, http.MethodPut, "/api/v1/lenses/"+strconv.Itoa(int(lens.ID)), `{"Make": "Activity", "Model": "Renamed"}`)
		require.Equal(t, []string{"lens/update"}, activitytest.Names(events))
	})
}

// TestConfigChanges checks that changes to the configuration are recorded without values.
func TestConfigChanges(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	admin := AuthenticateAdmin(app, router)
	prepareConfigOptionsSuccessTest(t, conf)

	SaveConfigOptions(router)
	SaveSettings(router)
	AddService(router)
	UpdateService(router)
	DeleteService(router)
	Connect(router)
	DeleteErrors(router)

	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options; conf.Propagate() })
	conf.Options().ConfigPath = t.TempDir()
	conf.Options().OptionsYaml = filepath.Join(conf.Options().ConfigPath, "options.yml")

	log := activitytest.Start(t)

	t.Run("Options", func(t *testing.T) {
		body := `{"SiteTitle": "Secret Title", "SiteCaption": "Other"}`
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/config/options", body, admin)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		e := log.One(activity.ChannelConfig, activity.ActionOptions)
		assert.Equal(t, []any{"admin", "succeeded", []any{"SiteCaption", "SiteTitle"}}, []any{e.UserName, e.Outcome, e.Values["keys"]})
		assert.NotContains(t, e.JSON(), "Secret Title")
		require.Equal(t, http.StatusOK, AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/config/options", body, admin).Code)
		assert.Empty(t, log.Events(), "nothing was changed")
	})
	t.Run("Refused", func(t *testing.T) {
		for path, action := range map[string]activity.Action{"config/options": activity.ActionOptions, "settings": activity.ActionSettings} {
			require.Equal(t, http.StatusBadRequest, AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/"+path, `{`, admin).Code)
			e := log.One(activity.ChannelConfig, action)
			assert.Equal(t, []any{"failed", http.StatusBadRequest}, []any{e.Outcome, e.Status})
			assert.NotContains(t, e.Values, "keys")
		}
	})
	t.Run("Denied", func(t *testing.T) {
		sess := entity.NewSession(conf.SessionMaxAge(), 0).SetUser(entity.FindUserByName("bob"))
		require.NoError(t, sess.Create())
		t.Cleanup(func() { _ = sess.Delete() })
		installGrant(t, "config", "admin", nil)
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/config/options", `{}`, sess.AuthToken())
		require.Equal(t, http.StatusForbidden, w.Code)
		e := log.One(activity.ChannelConfig, activity.ActionOptions)
		assert.Equal(t, []any{"bob", "denied", http.StatusForbidden}, []any{e.UserName, e.Outcome, e.Status})
		require.Equal(t, http.StatusForbidden, AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/config/options", `{}`, "").Code)
		assert.Empty(t, log.Events())
	})
	t.Run("Settings", func(t *testing.T) {
		scroll := conf.Settings().UI.Scrollbar
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", fmt.Sprintf(`{"ui": {"scrollbar": %t}}`, !scroll), admin)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		e := log.One(activity.ChannelConfig, activity.ActionSettings)
		assert.Equal(t, []any{"ui.scrollbar"}, e.Values["keys"])
		AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", fmt.Sprintf(`{"ui": {"scrollbar": %t}}`, scroll), admin)
		log.Events()
	})
	t.Run("SettingsNotSaved", func(t *testing.T) {
		scroll, configPath := conf.Settings().UI.Scrollbar, conf.Options().ConfigPath
		t.Cleanup(func() { conf.Settings().UI.Scrollbar, conf.Options().ConfigPath = scroll, configPath })
		conf.Options().ConfigPath = t.TempDir()
		require.NoError(t, os.Mkdir(conf.SettingsYaml(), fs.ModeDir))
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", fmt.Sprintf(`{"ui": {"scrollbar": %t}}`, !scroll), admin)
		require.Equal(t, http.StatusInternalServerError, w.Code)
		e := log.One(activity.ChannelConfig, activity.ActionSettings)
		assert.Equal(t, []any{"failed", []any{"ui.scrollbar"}}, []any{e.Outcome, e.Values["keys"]}, "it is active until the restart")
	})
	t.Run("Service", func(t *testing.T) {
		service := entity.Service{AccName: "Activity", AccURL: "http://user:secret@127.0.0.1:9/", AccType: "webdav", AccPass: "secret"} //nolint:gosec // G101: test-only credentials
		require.NoError(t, entity.UnscopedDb().Create(&service).Error)
		path := "/api/v1/services/" + strconv.Itoa(int(service.ID))
		w := AuthenticatedRequestWithBody(app, http.MethodPut, path, `{"AccName": "Renamed", "AccPass": "secret-2"}`, admin)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		e := log.One(activity.ChannelConfig, activity.ActionService)
		assert.Equal(t, []any{"update", "Renamed", float64(service.ID)}, []any{e.Values["op"], e.Values["service"], e.Values["serviceId"]})
		assert.Contains(t, e.Values["keys"], "AccPass")
		assert.Contains(t, e.Values["keys"], "AccName")
		assert.NotContains(t, e.JSON(), "secret")
		require.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodDelete, path, admin).Code)
		e = log.One(activity.ChannelConfig, activity.ActionService)
		assert.Equal(t, "delete", e.Values["op"])
		assert.NotContains(t, e.JSON(), "secret")
	})
	t.Run("ClearLog", func(t *testing.T) {
		require.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodDelete, "/api/v1/errors", admin).Code)
		log.One(activity.ChannelConfig, activity.ActionClearLog)
	})
	t.Run("Connect", func(t *testing.T) {
		w := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/connect/other", `{"Token": "abcdefghijklmnop"}`, admin)
		require.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, log.Events())
	})
	t.Run("AddService", func(t *testing.T) {
		// The type of the service is found with a request to its URL.
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("DAV", "1")
			w.WriteHeader(http.StatusMultiStatus)
		}))
		t.Cleanup(server.Close)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(&entity.Service{}, "acc_name = ?", "Activity New") })
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/services", fmt.Sprintf(`{"AccName": "Activity New", "AccURL": %q, "AccUser": "user", "AccPass": "secret"}`, server.URL), admin)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		e := log.One(activity.ChannelConfig, activity.ActionService)
		assert.Equal(t, []any{"create", http.StatusCreated}, []any{e.Values["op"], e.Status})
		assert.Contains(t, e.Values["keys"], "AccPass")
		assert.NotContains(t, e.JSON(), "secret")
	})
}

// TestRecordItems checks that an entry has the status of the response, also if the request fails after a change.
func TestRecordItems(t *testing.T) {
	log := activitytest.Start(t)
	label := entity.FirstOrCreateLabel(entity.NewLabel("Activity Status "+rnd.Base36(6), 5))
	require.NotNil(t, label)
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(label) })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	changed := photoprism.TrackItems(activity.Actor{UserName: "admin"}, activity.ChannelLabel, label.LabelUID)
	require.NoError(t, label.Update("LabelPriority", 6))
	c.Status(http.StatusConflict)
	recordItems(c, changed)
	assert.Equal(t, http.StatusConflict, log.One(activity.ChannelLabel, activity.ActionUpdate).Status)
}

func TestUnapproved(t *testing.T) {
	assert.Equal(t, []string{"ps2"}, unapproved(entity.Photos{{PhotoUID: "ps1", PhotoQuality: 3}, {PhotoUID: "ps2", PhotoQuality: 2}}))
	assert.Empty(t, unapproved(nil))
}
