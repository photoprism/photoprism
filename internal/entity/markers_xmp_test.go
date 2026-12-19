package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestMarkers_Overlapping(t *testing.T) {
	file := File{FileHash: "a6c46e43b83fc02309b1c49e1ed7273f1f414610"}
	// The existing marker (cropArea2) fully covers the smaller XMP probe (cropArea1).
	existing := *NewMarker(file, cropArea2, "ls6sg6b1wowuy1c1", SrcImage, MarkerFace, 100, 65)
	probe := *NewMarker(file, cropArea1, "", SrcXmp, MarkerFace, 50, 50)

	t.Run("Found", func(t *testing.T) {
		markers := Markers{existing}
		got := markers.Overlapping(probe)
		if assert.NotNil(t, got) {
			assert.Equal(t, "ls6sg6b1wowuy1c1", got.SubjUID)
		}
	})
	t.Run("NoOverlap", func(t *testing.T) {
		m3 := *NewMarker(file, cropArea3, "ls6sg6b1wowuy1c3", SrcImage, MarkerFace, 100, 65)
		markers := Markers{m3}
		assert.Nil(t, markers.Overlapping(probe))
	})
	t.Run("SkipsInvalid", func(t *testing.T) {
		invalid := existing
		invalid.MarkerInvalid = true
		markers := Markers{invalid}
		assert.Nil(t, markers.Overlapping(probe))
	})
}

func TestMarkers_OverlapsInvalid(t *testing.T) {
	file := File{FileHash: "a6c46e43b83fc02309b1c49e1ed7273f1f414610"}
	probe := *NewMarker(file, cropArea1, "", SrcXmp, MarkerFace, 50, 50)

	t.Run("TrueWhenRejectedOverlaps", func(t *testing.T) {
		invalid := *NewMarker(file, cropArea2, "ls6sg6b1wowuy1c1", SrcImage, MarkerFace, 100, 65)
		invalid.MarkerInvalid = true
		markers := Markers{invalid}
		assert.True(t, markers.OverlapsInvalid(probe))
	})
	t.Run("FalseWhenValidOverlaps", func(t *testing.T) {
		valid := *NewMarker(file, cropArea2, "ls6sg6b1wowuy1c1", SrcImage, MarkerFace, 100, 65)
		markers := Markers{valid}
		assert.False(t, markers.OverlapsInvalid(probe))
	})
	t.Run("FalseWhenNoOverlap", func(t *testing.T) {
		invalid := *NewMarker(file, cropArea3, "ls6sg6b1wowuy1c3", SrcImage, MarkerFace, 100, 65)
		invalid.MarkerInvalid = true
		markers := Markers{invalid}
		assert.False(t, markers.OverlapsInvalid(probe))
	})
}

func TestSubjSrcSharesFace(t *testing.T) {
	assert.False(t, subjSrcSharesFace(SrcAuto))
	assert.False(t, subjSrcSharesFace(SrcXmp))
	assert.True(t, subjSrcSharesFace(SrcManual))
	assert.True(t, subjSrcSharesFace(SrcImage))
	assert.True(t, subjSrcSharesFace(SrcMeta))
}

func TestMarker_SetSubjectLink(t *testing.T) {
	t.Run("Link", func(t *testing.T) {
		m := &Marker{}
		subj := &Subject{SubjUID: "js6sg6b1wowuy3c5", SubjName: "Alice"}
		m.SetSubjectLink(subj)
		assert.Equal(t, "js6sg6b1wowuy3c5", m.SubjUID)
		assert.Same(t, subj, m.subject)
	})
	t.Run("Detach", func(t *testing.T) {
		m := &Marker{SubjUID: "js6sg6b1wowuy3c5"}
		m.SetSubjectLink(nil)
		assert.Equal(t, "", m.SubjUID)
		assert.Nil(t, m.subject)
	})
}

// ensure the crop import stays referenced if the shared areas ever move.
var _ = crop.Area{}

func TestFile_AddFace_UpgradesEmbeddinglessMarker(t *testing.T) {
	photo := Photo{PhotoUID: rnd.GenerateUID('p'), PhotoName: "xmp-addface", PhotoType: MediaImage}
	require.NoError(t, photo.Save())
	file := &File{
		PhotoID:     photo.ID,
		PhotoUID:    photo.PhotoUID,
		FileUID:     rnd.GenerateUID('f'),
		FileHash:    "adface00000000000000000000000000000000a1",
		FileName:    "xmp-addface/a1.jpg",
		FileRoot:    RootOriginals,
		FilePrimary: true,
		FileType:    "jpg",
	}
	require.NoError(t, file.Create())

	// Persist an embedding-less XMP marker (as a prior pass would have).
	xmpMarker := NewMarker(*file, cropArea1, "", SrcXmp, MarkerFace, 100, 30)
	require.NotNil(t, xmpMarker)
	xmpMarker.MarkerName = "Alice"
	xmpMarker.SubjSrc = SrcXmp
	require.NoError(t, xmpMarker.Create())
	require.Empty(t, xmpMarker.EmbeddingsJSON)

	// A later detection pass finds a real face overlapping the XMP marker. The detector
	// records which model produced the vector, which is what the upgraded row must store.
	f := face.Face{
		Rows: 1000, Cols: 1000, Score: 100,
		Area:        face.Area{Name: "face", Row: 385, Col: 486, Scale: 356},
		DetectModel: face.EngineONNX,
		EmbedModel:  face.ModelFaceNet,
		Embeddings:  face.Embeddings{testEmbeddings[0]},
	}

	restoreModel := face.EmbedderConfig()

	t.Cleanup(func() {
		_ = face.ConfigureEmbedder(restoreModel)
	})

	require.NoError(t, face.ConfigureEmbedder(face.EmbedderSettings{
		Name:  face.ModelFaceNet,
		Model: face.FindEmbeddingModel(face.ModelFaceNet),
	}))

	file.markers = nil // force reload from DB
	file.AddFace(f, "")

	saved, err := FindMarkers(file.FileUID)
	require.NoError(t, err)
	require.Len(t, saved, 1, "must upgrade in place, not create a duplicate")
	assert.NotEmpty(t, saved[0].EmbeddingsJSON, "embedding-less XMP marker must gain the detected embedding")
	assert.Equal(t, face.ModelFaceNet, saved[0].EmbedModel, "the upgraded row must record the model that produced the vector")
	assert.Equal(t, face.EngineONNX, saved[0].DetectModel, "the upgraded row must record the detector that produced the crop")
	assert.Equal(t, "Alice", saved[0].MarkerName, "XMP name must be preserved")
}

func TestFile_AddFace_RecordsProducerModel(t *testing.T) {
	photo := Photo{PhotoUID: rnd.GenerateUID('p'), PhotoName: "xmp-addface3", PhotoType: MediaImage}
	require.NoError(t, photo.Save())
	file := &File{
		PhotoID:     photo.ID,
		PhotoUID:    photo.PhotoUID,
		FileUID:     rnd.GenerateUID('f'),
		FileHash:    "adface00000000000000000000000000000000a3",
		FileName:    "xmp-addface3/a3.jpg",
		FileRoot:    RootOriginals,
		FilePrimary: true,
		FileType:    "jpg",
	}
	require.NoError(t, file.Create())

	restoreModel := face.EmbedderConfig()

	t.Cleanup(func() {
		_ = face.ConfigureEmbedder(restoreModel)
	})

	// The configured model deliberately differs from the one that produced the vector.
	require.NoError(t, face.ConfigureEmbedder(face.EmbedderSettings{
		Name:  face.ModelFaceNet,
		Model: face.FindEmbeddingModel(face.ModelFaceNet),
	}))

	f := face.Face{
		Rows: 1000, Cols: 1000, Score: 100,
		Area:        face.Area{Name: "face", Row: 385, Col: 486, Scale: 356},
		DetectModel: face.EngineONNX,
		EmbedModel:  face.ModelArcFaceR50,
		Embeddings:  face.Embeddings{testEmbeddings[0]},
	}

	file.AddFace(f, "")

	added := file.Markers()
	require.Len(t, *added, 1)
	assert.Equal(t, face.ModelArcFaceR50, (*added)[0].EmbedModel, "provenance must come from the producer, not the configuration")
	assert.Equal(t, face.EngineONNX, (*added)[0].DetectModel, "the detector that produced the crop is recorded beside the embedding model")
}

func TestFile_AddFace_DoesNotResurrectRejected(t *testing.T) {
	photo := Photo{PhotoUID: rnd.GenerateUID('p'), PhotoName: "xmp-addface2", PhotoType: MediaImage}
	require.NoError(t, photo.Save())
	file := &File{
		PhotoID:     photo.ID,
		PhotoUID:    photo.PhotoUID,
		FileUID:     rnd.GenerateUID('f'),
		FileHash:    "adface00000000000000000000000000000000b2",
		FileName:    "xmp-addface/b2.jpg",
		FileRoot:    RootOriginals,
		FilePrimary: true,
		FileType:    "jpg",
	}
	require.NoError(t, file.Create())

	rejected := NewMarker(*file, cropArea1, "", SrcImage, MarkerFace, 100, 30)
	require.NotNil(t, rejected)
	rejected.MarkerInvalid = true
	require.NoError(t, rejected.Create())

	f := face.Face{
		Rows: 1000, Cols: 1000, Score: 100,
		Area:       face.Area{Name: "face", Row: 385, Col: 486, Scale: 356},
		Embeddings: face.Embeddings{testEmbeddings[0]},
	}

	file.markers = nil
	file.AddFace(f, "")

	saved, err := FindMarkers(file.FileUID)
	require.NoError(t, err)
	require.Len(t, saved, 1, "a detected face over a rejected marker must not add a new marker")
	assert.True(t, saved[0].MarkerInvalid, "rejected marker stays rejected")
	assert.Empty(t, saved[0].EmbeddingsJSON, "rejected marker must not be upgraded")
}

func TestMarker_SetFace_XmpNotShared(t *testing.T) {
	// SetFace propagates a marker's subject onto the shared Face for clustering name sources such
	// as SrcManual, but must not for SrcXmp: an imported XMP name labels only its own marker.
	// SetSubjectUID mutates the passed Face in memory, so an unchanged SubjUID proves it was gated.
	setup := func(t *testing.T, subjSrc, hash, person string) (*Marker, *Face, string) {
		photo := Photo{PhotoUID: rnd.GenerateUID('p'), PhotoName: "xmp-setface-" + subjSrc, PhotoType: MediaImage}
		require.NoError(t, photo.Save())
		file := File{
			PhotoID:     photo.ID,
			PhotoUID:    photo.PhotoUID,
			FileUID:     rnd.GenerateUID('f'),
			FileHash:    hash,
			FileName:    "xmp-setface/" + subjSrc + ".jpg",
			FileRoot:    RootOriginals,
			FilePrimary: true,
			FileType:    "jpg",
		}
		require.NoError(t, file.Create())

		subj := FirstOrCreateSubject(NewSubject(person, SubjPerson, SrcManual))
		require.NotNil(t, subj)

		// Model a detected AI marker (MarkerSrc = SrcImage) that has since gained a
		// name from the given source, so SetFace exercises the box-vs-name split.
		m := NewMarker(file, cropArea1, subj.SubjUID, SrcImage, MarkerFace, 100, 100)
		require.NotNil(t, m)
		m.SubjSrc = subjSrc
		m.SetEmbeddings(face.Embeddings{testEmbeddings[0]}, face.EmbeddingModelName(), face.EngineONNX)
		require.NoError(t, m.Create())

		// A stored, subjectless shared face to observe whether the marker's subject is
		// pushed onto it; a unique id keeps the manual-case DB write local.
		f := &Face{ID: "XMPSETFACE" + rnd.GenerateUID('f'), SubjUID: ""}
		require.NoError(t, UnscopedDb().Create(f).Error)
		t.Cleanup(func() { UnscopedDb().Delete(&Face{}, "id = ?", f.ID) })

		return m, f, subj.SubjUID
	}
	t.Run("XmpDoesNotPropagate", func(t *testing.T) {
		m, f, subjUID := setup(t, SrcXmp, "5eface00000000000000000000000000000000a1", "Xmp Setface Person")
		_, err := m.SetFace(f, 0.5)
		require.NoError(t, err)
		assert.Empty(t, f.SubjUID, "XMP name must not propagate onto the shared face")
		assert.Equal(t, subjUID, m.SubjUID, "marker keeps its own XMP subject")
		assert.Equal(t, SrcXmp, m.SubjSrc, "marker subject source stays SrcXmp")
	})
	t.Run("ManualDoesPropagate", func(t *testing.T) {
		m, f, subjUID := setup(t, SrcManual, "5eface00000000000000000000000000000000b2", "Manual Setface Person")
		_, err := m.SetFace(f, 0.5)
		require.NoError(t, err)
		assert.Equal(t, subjUID, f.SubjUID, "manual name must propagate onto the shared face")
	})
}

// xmpFrameMarker returns an unnamed XMP marker that covers the whole image.
func xmpFrameMarker(file File) Marker {
	return *NewMarker(file, crop.Area{Name: "face", X: 0, Y: 0, W: 1, H: 1}, "", SrcXmp, MarkerFace, 100, 75)
}

// TestMarker_XmpFrame verifies which markers count as imported from a whole-image XMP region.
func TestMarker_XmpFrame(t *testing.T) {
	file := File{FileHash: "a6c46e43b83fc02309b1c49e1ed7273f1f414610"}
	t.Run("UnnamedWholeImage", func(t *testing.T) {
		m := xmpFrameMarker(file)
		assert.True(t, m.XmpFrame())
	})
	t.Run("Named", func(t *testing.T) {
		m := xmpFrameMarker(file)
		m.MarkerName = "Group"
		assert.False(t, m.XmpFrame())
	})
	t.Run("Linked", func(t *testing.T) {
		m := xmpFrameMarker(file)
		m.SubjUID = "ls6sg6b1wowuy1c1"
		assert.False(t, m.XmpFrame())
	})
	t.Run("Detected", func(t *testing.T) {
		m := xmpFrameMarker(file)
		m.MarkerSrc = SrcImage
		assert.False(t, m.XmpFrame())
	})
	t.Run("Smaller", func(t *testing.T) {
		m := *NewMarker(file, cropArea2, "", SrcXmp, MarkerFace, 100, 75)
		assert.False(t, m.XmpFrame())
	})
	t.Run("Nil", func(t *testing.T) {
		var m *Marker
		assert.False(t, m.XmpFrame())
	})
}

// TestMarker_IgnoresOverlap verifies that a whole-image XMP marker matches only whole-image boxes.
func TestMarker_IgnoresOverlap(t *testing.T) {
	file := File{FileHash: "a6c46e43b83fc02309b1c49e1ed7273f1f414610"}
	frame := xmpFrameMarker(file)
	small := *NewMarker(file, cropArea1, "", SrcXmp, MarkerFace, 50, 50)
	t.Run("FrameAndFace", func(t *testing.T) {
		assert.True(t, frame.IgnoresOverlap(small))
	})
	t.Run("FrameAndFrame", func(t *testing.T) {
		assert.False(t, frame.IgnoresOverlap(xmpFrameMarker(file)))
	})
	t.Run("OtherMarker", func(t *testing.T) {
		assert.False(t, small.IgnoresOverlap(frame))
	})
}

// TestMarker_IgnoresArea verifies that a whole-image XMP marker matches only whole-image areas.
func TestMarker_IgnoresArea(t *testing.T) {
	file := File{FileHash: "a6c46e43b83fc02309b1c49e1ed7273f1f414610"}
	frame := xmpFrameMarker(file)
	t.Run("Face", func(t *testing.T) {
		assert.True(t, frame.IgnoresArea(cropArea1))
	})
	t.Run("WholeImage", func(t *testing.T) {
		assert.False(t, frame.IgnoresArea(crop.Area{W: 1, H: 1}))
	})
	t.Run("OtherMarker", func(t *testing.T) {
		m := *NewMarker(file, cropArea2, "", SrcImage, MarkerFace, 100, 65)
		assert.False(t, m.IgnoresArea(cropArea1))
	})
}

// TestMarkers_XmpFrame verifies that overlap checks skip a whole-image XMP marker for a face.
func TestMarkers_XmpFrame(t *testing.T) {
	file := File{FileHash: "a6c46e43b83fc02309b1c49e1ed7273f1f414610"}
	face := *NewMarker(file, cropArea1, "", SrcImage, MarkerFace, 100, 65)
	t.Run("Contains", func(t *testing.T) {
		markers := Markers{xmpFrameMarker(file)}
		assert.False(t, markers.Contains(face))
		assert.True(t, markers.Contains(xmpFrameMarker(file)))
	})
	t.Run("Overlapping", func(t *testing.T) {
		markers := Markers{xmpFrameMarker(file)}
		assert.Nil(t, markers.Overlapping(face))
		assert.NotNil(t, markers.Overlapping(xmpFrameMarker(file)))
	})
	t.Run("OverlapsInvalid", func(t *testing.T) {
		rejected := xmpFrameMarker(file)
		rejected.MarkerInvalid = true
		markers := Markers{rejected}
		assert.False(t, markers.OverlapsInvalid(face))
		assert.True(t, markers.OverlapsInvalid(xmpFrameMarker(file)))
	})
}
