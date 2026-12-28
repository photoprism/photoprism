package query

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestPhotoLabelStates(t *testing.T) {
	photo := entity.NewPhoto(false)
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	// add assigns a new label to the picture.
	add := func(uncertainty int) *entity.Label {
		label := entity.FirstOrCreateLabel(entity.NewLabel("Photo Label States "+rnd.Base36(6), 1))
		require.NotNil(t, label)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(label) })
		require.NoError(t, entity.NewPhotoLabel(photo.ID, label.ID, uncertainty, "manual").Create())

		return label
	}

	valid, deleted := add(10), add(10)
	rejected := add(100)
	require.NoError(t, deleted.Delete())
	result, err := PhotoLabelStates([]string{photo.PhotoUID, "psunknown"})
	require.NoError(t, err)
	assert.Equal(t, map[string]map[string]PhotoLabelState{photo.PhotoUID: {
		valid.LabelUID: {Src: "manual", Uncertainty: 10}, rejected.LabelUID: {Src: "manual", Uncertainty: 100},
	}}, result)
}

func TestPhotoFaces(t *testing.T) {
	photo := entity.NewPhoto(false)
	require.NoError(t, photo.Create())
	file := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileRoot: entity.RootOriginals, FileName: "photo-faces.jpg", FileHash: "photo-faces"}
	require.NoError(t, file.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	const person, faceID = "js6sg6b1h1njaaaa", "PHOTOFACESTEST"

	// add adds a face marker.
	add := func(m entity.Marker) string {
		m.MarkerUID, m.FileUID, m.MarkerType = rnd.GenerateUID('m'), file.FileUID, entity.MarkerFace
		require.NoError(t, entity.UnscopedDb().Create(&m).Error)

		return m.MarkerUID
	}

	expected := map[string]PhotoFaceState{
		add(entity.Marker{SubjUID: person, SubjSrc: "manual"}):  {State: FaceValid, SubjUID: person, Src: "manual"},
		add(entity.Marker{SubjUID: person, FaceID: faceID}):     {State: FaceValid, SubjUID: person},
		add(entity.Marker{MarkerReview: true}):                  {State: FaceReview},
		add(entity.Marker{SubjUID: "jsx", MarkerInvalid: true}): {State: FaceRejected, SubjUID: "jsx"},
	}

	people, faces, err := PhotoFaces([]string{photo.PhotoUID})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{photo.PhotoUID: {person}}, people)
	assert.Equal(t, expected, faces[photo.PhotoUID])

	uids, err := FacePhotoUIDs(faceID, "")
	require.NoError(t, err)
	assert.Equal(t, []string{photo.PhotoUID}, uids)
	uids, err = FacePhotoUIDs(faceID, person)
	require.NoError(t, err)
	assert.Empty(t, uids, "the marker names the person already")
	uids, err = FacePhotoUIDs(faceID, "jsx")
	require.NoError(t, err)
	assert.Equal(t, []string{photo.PhotoUID}, uids)
	uids, err = FacePhotoUIDs("", "")
	require.NoError(t, err)
	assert.Empty(t, uids)
}

func TestActivePeopleUIDs(t *testing.T) {
	person := entity.FirstOrCreateSubject(entity.NewSubject("Active People "+rnd.Base36(6), entity.SubjPerson, entity.SrcManual))
	require.NotNil(t, person)
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(person) })
	uids, err := ActivePeopleUIDs()
	require.NoError(t, err)
	assert.Contains(t, uids, person.SubjUID)
	require.NoError(t, person.Delete())
	uids, err = ActivePeopleUIDs()
	require.NoError(t, err)
	assert.NotContains(t, uids, person.SubjUID)
}

func TestExistingLinkUIDs(t *testing.T) {
	link := entity.LinkFixtures["1jxf3jfn2k"]
	uids, err := ExistingLinkUIDs(entity.Links{link, {LinkUID: "ss6sg6bipotunknown"}})
	require.NoError(t, err)
	assert.Equal(t, []string{link.LinkUID}, uids)
	uids, err = ExistingLinkUIDs(nil)
	require.NoError(t, err)
	assert.Empty(t, uids)
}
