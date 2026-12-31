package photoprism

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newNamedCameras creates cameras with different names.
func newNamedCameras(t *testing.T, count int) (cameras []entity.Camera) {
	t.Helper()

	for range count {
		camera := entity.NewCamera("Activity", "Names "+rnd.Base36(8))
		require.NoError(t, camera.Create())
		t.Cleanup(func() { entity.UnscopedDb().Where("id = ?", camera.ID).Delete(&entity.Camera{}) })
		cameras = append(cameras, *camera)
	}

	return cameras
}

// TestPhotoRefs fails if a field that refers to other items does not exist or is recorded under the name of another.
func TestPhotoRefs(t *testing.T) {
	state := photoState{
		Photo:  form.Photo{CameraID: 1, LensID: 2, PlaceID: "place", CellID: "cell", PhotoCountry: "de"},
		Labels: map[string]query.PhotoLabelState{"label": {}},
		Albums: []string{"album"}, HiddenAlbums: []string{"hidden"},
		People: []string{"person"}, Faces: map[string]query.PhotoFaceState{"named": {SubjUID: "face"}, "unnamed": {}},
	}
	ids := map[string]string{"CameraID": "1", "LensID": "2", "PlaceID": "place", "CellID": "cell", "Country": "de", "Labels": "label", "Albums": "album", "HiddenAlbums": "hidden", "People": "person", "Faces": "face"}
	assert.Len(t, photoRefs, len(ids))

	for _, ref := range photoRefs {
		assert.Contains(t, photoStateFields, ref.field)
		assert.Equal(t, []string{ids[ref.field]}, refIDs(ref.value(state)), ref.field)

		if ref.recorded != ref.field {
			assert.NotContains(t, photoStateFields, ref.recorded)
		}
	}
}

func TestRefIDs(t *testing.T) {
	assert.Empty(t, refIDs(nil))
	assert.Equal(t, []string{"3"}, refIDs(uint(3)))
	assert.Equal(t, []string{"a", "b"}, refIDs([]string{"a", "b"}))
	assert.Empty(t, refIDs(map[string]query.PhotoFaceState{"marker": {State: query.FaceValid}}))
}

func TestItemNames(t *testing.T) {
	camera := newNamedCameras(t, 1)[0]
	id := fmt.Sprint(camera.ID)
	ref := photoRefs[0]

	t.Run("Known", func(t *testing.T) {
		names := make(itemNames)
		names.read(ref, []string{id, "", "999999999", id})
		assert.Equal(t, map[string]string{id: camera.CameraName, "999999999": ""}, names[ref.name])

		// Each name is read once.
		names[ref.name][id] = "Before"
		names.read(ref, []string{id})
		assert.Equal(t, "Before", names[ref.name][id])
	})
	t.Run("Failed", func(t *testing.T) {
		names, failing := make(itemNames), ref
		failing.model = &entity.Lens{}
		names.read(failing, []string{id})
		assert.Equal(t, changes.Changes{"Camera": {Old: uint(1), New: camera.ID}}, names.add(changes.Changes{"CameraID": {Old: uint(1), New: camera.ID}}))

		// The name is read again after the action.
		names.read(ref, []string{id})
		assert.Equal(t, camera.CameraName, names[ref.name][id])
	})
	t.Run("Add", func(t *testing.T) {
		names := itemNames{ref.name: {"1": "", id: "Names"}}
		title := changes.Change{Old: "A", New: "B"}
		assert.Equal(t, changes.Changes{"Title": title, "Camera": {Old: uint(1), New: camera.ID, NewSrc: "manual", Names: map[string]string{id: "Names"}}},
			names.add(changes.Changes{"Title": title, "CameraID": {Old: uint(1), New: camera.ID, NewSrc: "manual"}}))
		assert.Nil(t, names.add(nil))
	})
}

func TestAddItemNames(t *testing.T) {
	camera := newNamedCameras(t, 1)[0]
	targets := []activity.Target{{UID: "a", Changes: changes.Changes{"CameraID": {Old: uint(0), New: camera.ID}, "Title": {New: "x"}}}, {UID: "b"}}
	AddItemNames(targets)
	assert.Equal(t, changes.Changes{"Camera": {Old: uint(0), New: camera.ID, Names: map[string]string{fmt.Sprint(camera.ID): camera.CameraName}}, "Title": {New: "x"}}, targets[0].Changes)
	assert.Empty(t, targets[1].Changes)
	AddItemNames(nil)
}

// TestPhotoTracker_Names checks that changes have the names of the items at that time.
func TestPhotoTracker_Names(t *testing.T) {
	log := activitytest.Start(t)

	t.Run("Deleted", func(t *testing.T) {
		uid := newPurgeTestPhoto(t).photo.PhotoUID
		photo := entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid)
		cameras := newNamedCameras(t, 2)
		lens := entity.NewLens("Activity", "Names "+rnd.Base36(8))
		require.NoError(t, lens.Create())
		t.Cleanup(func() { entity.UnscopedDb().Where("id = ?", lens.ID).Delete(&entity.Lens{}) })
		require.NoError(t, photo.UpdateColumn("camera_id", cameras[0].ID).Error)

		tracker := TrackPhotos(itemTestActor, PhotoDetails, uid)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid).
			UpdateColumns(entity.Values{"camera_id": cameras[1].ID, "lens_id": lens.ID, "camera_src": "manual"}).Error)

		// The action itself can delete the previous camera.
		require.NoError(t, entity.UnscopedDb().Where("id = ?", cameras[0].ID).Delete(&entity.Camera{}).Error)
		tracker.Record(activity.ActionPhoto, 200)

		e := log.One(activity.ChannelUpdate, activity.ActionPhoto)
		assert.Equal(t, map[string]any{
			"Camera": map[string]any{"old": float64(cameras[0].ID), "new": float64(cameras[1].ID), "src": "manual", "names": map[string]any{
				fmt.Sprint(cameras[0].ID): cameras[0].CameraName, fmt.Sprint(cameras[1].ID): cameras[1].CameraName,
			}},
			"Lens": map[string]any{"old": float64(entity.UnknownLens.ID), "new": float64(lens.ID), "src": "manual", "names": map[string]any{
				fmt.Sprint(entity.UnknownLens.ID): "Unknown", fmt.Sprint(lens.ID): lens.LensName,
			}},
		}, e.Targets[uid])
	})
	t.Run("Unreadable", func(t *testing.T) {
		uid := newPurgeTestPhoto(t).photo.PhotoUID
		before := photoRefs
		t.Cleanup(func() { photoRefs = before })
		photoRefs = slices.Clone(before)
		photoRefs[0].name = "no_such_column"

		tracker := TrackPhotos(itemTestActor, PhotoDetails, uid)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid).UpdateColumns(entity.Values{"camera_id": 7, "photo_title": "Changed"}).Error)
		tracker.Record(activity.ActionPhoto, 200)
		assert.Equal(t, map[string]any{
			"Camera": map[string]any{"old": float64(entity.UnknownCamera.ID), "new": 7.0}, "Title": map[string]any{"old": "Purge Photo Test", "new": "Changed"},
		}, log.One(activity.ChannelUpdate, activity.ActionPhoto).Targets[uid])
	})
	t.Run("Labels", func(t *testing.T) {
		photo := newPurgeTestPhoto(t).photo
		label := entity.FirstOrCreateLabel(entity.NewLabel("Names "+rnd.Base36(8), 0))
		require.NotNil(t, label)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(label) })
		require.NoError(t, entity.NewPhotoLabel(photo.ID, label.ID, 0, entity.SrcManual).Create())

		// nameColumns returns the columns from which names are read if the parts are compared.
		nameColumns := func(parts PhotoPart) (columns []string) {
			for _, s := range countedIndexStatements(t, Config(), func() { TrackPhotos(itemTestActor, parts, photo.PhotoUID).Record(activity.ActionPhoto, 200) }) {
				for _, ref := range photoRefs {
					if ref.name != "" && strings.Contains(s, ref.name+" AS name") {
						columns = append(columns, ref.name)
					}
				}
			}

			return columns
		}

		assert.Empty(t, nameColumns(PhotoAlbums), "the picture is in no album")
		assert.Equal(t, []string{"label_name"}, nameColumns(PhotoLabels))
		assert.Equal(t, []string{"camera_name", "lens_name", "place_label", "country_name"}, nameColumns(PhotoDetails))

		// The action itself can remove the label.
		tracker := TrackPhotos(itemTestActor, PhotoLabels, photo.PhotoUID)
		require.NoError(t, entity.UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.PhotoLabel{}).Error)
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(label).Error)
		tracker.Record(activity.ActionPhoto, 200)
		assert.Equal(t, map[string]any{"Labels": map[string]any{
			"old": map[string]any{label.LabelUID: map[string]any{"src": "manual", "uncertainty": 0.0}}, "new": map[string]any{},
			"names": map[string]any{label.LabelUID: label.LabelName},
		}}, log.One(activity.ChannelUpdate, activity.ActionPhoto).Targets[photo.PhotoUID])
	})
	t.Run("People", func(t *testing.T) {
		photo := newPurgeTestPhoto(t).photo
		var file entity.File
		require.NoError(t, entity.UnscopedDb().First(&file, "photo_id = ? AND file_primary = ?", photo.ID, true).Error)

		// newPerson adds a person, who is removed when the test ends.
		newPerson := func() *entity.Subject {
			person := entity.FirstOrCreateSubject(entity.NewSubject("Names "+rnd.Base36(8), entity.SubjPerson, entity.SrcManual))
			require.NotNil(t, person)
			t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(&entity.Subject{}, "subj_uid = ?", person.SubjUID) })

			return person
		}

		// newMarker adds a face, which has a person unless the UID is empty.
		newMarker := func(subjUID string) string {
			marker := entity.Marker{MarkerUID: rnd.GenerateUID('m'), FileUID: file.FileUID, MarkerType: entity.MarkerFace, SubjUID: subjUID, SubjSrc: entity.SrcManual}
			require.NoError(t, entity.UnscopedDb().Create(&marker).Error)
			t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Marker{}, "marker_uid = ?", marker.MarkerUID) })

			return marker.MarkerUID
		}

		// face returns the recorded state of a face.
		face := func(person string) map[string]any {
			if person == "" {
				return map[string]any{"state": "valid", "src": "manual"}
			}

			return map[string]any{"state": "valid", "src": "manual", "person": person}
		}

		before := newPerson()
		renamed, unnamed := newMarker(before.SubjUID), newMarker("")
		tracker := TrackPhotos(itemTestActor, PhotoPeople, photo.PhotoUID)

		// The action creates a person for the first face, and deletes the one it had before. The second gets no person.
		created := newPerson()
		require.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("marker_uid = ?", renamed).UpdateColumn("subj_uid", created.SubjUID).Error)
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.Subject{}, "subj_uid = ?", before.SubjUID).Error)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("marker_uid = ?", unnamed).UpdateColumn("marker_invalid", true).Error)
		tracker.Record(activity.ActionPhoto, 200)

		names := map[string]any{before.SubjUID: before.SubjName, created.SubjUID: created.SubjName}
		assert.Equal(t, map[string]any{
			"People": map[string]any{"old": []any{before.SubjUID}, "new": []any{created.SubjUID}, "names": names},
			"Faces": map[string]any{
				"old":   map[string]any{renamed: face(before.SubjUID), unnamed: face("")},
				"new":   map[string]any{renamed: face(created.SubjUID), unnamed: map[string]any{"state": "rejected", "src": "manual"}},
				"names": names,
			},
		}, log.One(activity.ChannelUpdate, activity.ActionPhoto).Targets[photo.PhotoUID])

		// Without a person, there are no names.
		tracker = TrackPhotos(itemTestActor, PhotoPeople, photo.PhotoUID)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("marker_uid = ?", unnamed).UpdateColumn("marker_invalid", false).Error)
		tracker.Record(activity.ActionPhoto, 200)
		assert.Equal(t, map[string]any{"Faces": map[string]any{"old": map[string]any{unnamed: map[string]any{"state": "rejected", "src": "manual"}}, "new": map[string]any{unnamed: face("")}}},
			log.One(activity.ChannelUpdate, activity.ActionPhoto).Targets[photo.PhotoUID])

		// reads returns the number of statements that read names of people.
		reads := func() (n int) {
			for _, s := range countedIndexStatements(t, Config(), func() { TrackPhotos(itemTestActor, PhotoPeople, photo.PhotoUID).Record(activity.ActionPhoto, 200) }) {
				if strings.Contains(s, "subj_name AS name") {
					n++
				}
			}

			return n
		}

		assert.Equal(t, 1, reads(), "before the action only, as nobody was added")
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Marker{}, "marker_uid = ?", renamed).Error)
		assert.Zero(t, reads(), "the other face has no person")
	})
	t.Run("AfterDiscard", func(t *testing.T) {
		uid := newPurgeTestPhoto(t).photo.PhotoUID
		tracker := TrackPhotos(itemTestActor, PhotoDetails, uid)
		tracker.Discard()
		tracker.Add(PhotoDetails, func() ([]string, error) { return []string{uid}, nil })
		tracker.Record(activity.ActionPhoto, 200)
		assert.Empty(t, log.Events())
	})
	t.Run("Batch", func(t *testing.T) {
		const count = 100

		cameras := newNamedCameras(t, count)
		uids := make([]string, count)

		for i := range uids {
			photo := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoTitle: "Names", PhotoPath: "names", PhotoName: rnd.Base36(12), PhotoQuality: 3}
			require.NoError(t, photo.Create())
			t.Cleanup(func() { _, _ = photo.DeletePermanently() })
			uids[i] = photo.PhotoUID
		}

		// change assigns another camera to each picture, and returns the number of statements that read names.
		change := func(uids []string, first int) (statements int) {
			for _, s := range countedIndexStatements(t, Config(), func() {
				tracker := TrackPhotos(itemTestActor, PhotoAll, uids...)

				for i, uid := range uids {
					require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid).UpdateColumn("camera_id", cameras[(first+i)%count].ID).Error)
				}

				tracker.Record(activity.ActionBatch, 200)
			}) {
				if strings.Contains(s, " AS name") {
					statements++
				}
			}

			return statements
		}

		assert.Equal(t, 5, change(uids[:2], 0), "four fields before, and the new cameras")
		log.Events()
		assert.Equal(t, 5, change(uids, 1), "the number of statements does not depend on that of the pictures")
		e := log.One(activity.ChannelUpdate, activity.ActionBatch)
		require.Len(t, e.Targets, count)

		for i, uid := range uids {
			camera := cameras[(1+i)%count]
			names := e.Targets[uid]["Camera"].(map[string]any)["names"].(map[string]any)
			assert.Equal(t, camera.CameraName, names[fmt.Sprint(camera.ID)])
			assert.Len(t, names, 2)
		}
	})
}
