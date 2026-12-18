package photoprism

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// xmpArea is the shared face rectangle used by the reconcile matrix tests.
var xmpArea = crop.Area{Name: "face", X: 0.308333, Y: 0.206944, W: 0.355556, H: 0.355556}

// xmpFarArea is a non-overlapping rectangle in the opposite corner.
var xmpFarArea = crop.Area{Name: "face", X: 0.90, Y: 0.90, W: 0.05, H: 0.05}

var xmpHashSeq int

// newXmpFile persists a fresh photo and its primary file with a unique hash.
func newXmpFile(t *testing.T) *entity.File {
	t.Helper()

	photo := entity.Photo{PhotoUID: rnd.GenerateUID('p'), PhotoName: "xmp-reconcile", PhotoType: entity.MediaImage}
	require.NoError(t, photo.Save())

	xmpHashSeq++
	hash := fmt.Sprintf("%040x", xmpHashSeq)

	file := &entity.File{
		PhotoID:     photo.ID,
		PhotoUID:    photo.PhotoUID,
		FileUID:     rnd.GenerateUID('f'),
		FileHash:    hash,
		FileName:    "xmp-reconcile/" + hash + ".jpg",
		FileRoot:    entity.RootOriginals,
		FilePrimary: true,
		FileType:    "jpg",
	}
	require.NoError(t, file.Save())

	return file
}

// addXmpMarker persists a marker on the file with the given source/name state.
func addXmpMarker(t *testing.T, file *entity.File, area crop.Area, markerSrc, subjSrc, subjUID, name string, invalid bool) *entity.Marker {
	t.Helper()
	m := entity.NewMarker(*file, area, subjUID, markerSrc, entity.MarkerFace, 100, 65)
	require.NotNil(t, m)
	m.SubjSrc = subjSrc
	m.MarkerName = name
	m.MarkerInvalid = invalid
	require.NoError(t, m.Create())
	return m
}

// newXmpSubject creates or returns a person for reconcile assertions.
func newXmpSubject(t *testing.T, name, src string) *entity.Subject {
	t.Helper()
	s := entity.FirstOrCreateSubject(entity.NewSubject(name, entity.SubjPerson, src))
	require.NotNil(t, s)
	return s
}

// runReconcile loads the file markers, reconciles the regions, and persists
// newly created markers the way the index flow does before re-querying.
func runReconcile(t *testing.T, file *entity.File, faces []meta.Face) entity.Markers {
	t.Helper()
	_, err := reconcileXmpFaces(meta.FaceRegions{Faces: faces, Declared: true}, file, file.Markers())
	require.NoError(t, err)
	_, err = file.SaveMarkers()
	require.NoError(t, err)
	saved, err := entity.FindMarkers(file.FileUID)
	require.NoError(t, err)
	return saved
}

// mustCollectXmpFaces collects an authoritative XMP face set for tests.
func mustCollectXmpFaces(t *testing.T, m *MediaFile) []meta.Face {
	t.Helper()

	regions, err := collectXmpFaces(m)
	require.NoError(t, err)

	return regions.Faces
}

func region(name string, a crop.Area) meta.Face {
	return meta.Face{Name: name, X: a.X, Y: a.Y, W: a.W, H: a.H}
}

// hasXmpMarkerName reports whether markers contain an imported XMP face name.
func hasXmpMarkerName(markers entity.Markers, name string) bool {
	for i := range markers {
		if markers[i].MarkerSrc == entity.SrcXmp && markers[i].MarkerName == name {
			return true
		}
	}

	return false
}

// newXmpIndexConfig returns an isolated config and installs it for XMP discovery.
func newXmpIndexConfig(t *testing.T, name string) *config.Config {
	t.Helper()
	useTestDb(t, name)

	c := config.NewMinimalTestConfigWithDb(name, filepath.Join(t.TempDir(), "storage"))
	oldConfig := Config()
	SetConfig(c)
	t.Cleanup(func() {
		SetConfig(oldConfig)
		_ = c.CloseDb()
		oldConfig.RegisterDb()
	})

	return c
}

// writeHeicXmpFace copies a HEIC sample and embeds one MWG-RS face region.
func writeHeicXmpFace(t *testing.T, c *config.Config, destName string) {
	t.Helper()

	source, err := NewMediaFile(filepath.Join(c.SamplesPath(), "iphone_7.heic"))
	require.NoError(t, err)
	require.NoError(t, source.Copy(destName, false))

	// #nosec G204 -- the test binary and destination come from an isolated config.
	cmd := exec.Command(c.ExifToolBin(),
		"-overwrite_original",
		"-RegionName=HeicAlice",
		"-RegionType=Face",
		"-RegionAreaX=0.5",
		"-RegionAreaY=0.4",
		"-RegionAreaW=0.1",
		"-RegionAreaH=0.15",
		"-RegionAreaUnit=normalized",
		destName,
	)
	output, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "embedding HEIC XMP failed: %s", output)
}

// writeNamedXmp copies the sidecar fixture and replaces its person name.
func writeNamedXmp(t *testing.T, destName, name string) {
	t.Helper()

	xmpData, err := os.ReadFile("testdata/xmp-faces/sidecar.jpg.xmp") //nolint:gosec // test fixture
	require.NoError(t, err)
	xmpData = []byte(strings.ReplaceAll(string(xmpData), "Cara", name))
	require.NoError(t, os.WriteFile(destName, xmpData, fs.ModeFile)) //nolint:gosec // isolated test path
}

// emptyRegionListXmp is the sidecar fixture with its region container kept but
// emptied, which is what an editor writes once the user deletes the last face.
const emptyRegionListXmp = `<?xpacket begin='' id='W5M0MpCehiHzreSzNTczkc9d'?>
<x:xmpmeta xmlns:x='adobe:ns:meta/'>
<rdf:RDF xmlns:rdf='http://www.w3.org/1999/02/22-rdf-syntax-ns#'>
 <rdf:Description rdf:about=''
  xmlns:MP='http://ns.microsoft.com/photo/1.2/'
  xmlns:MPRI='http://ns.microsoft.com/photo/1.2/t/RegionInfo#'>
  <MP:RegionInfo rdf:parseType='Resource'>
   <MPRI:Regions><rdf:Bag/></MPRI:Regions>
  </MP:RegionInfo>
 </rdf:Description>
</rdf:RDF>
</x:xmpmeta>
<?xpacket end='w'?>`

// ratingOnlyXmp is a well-formed sidecar that declares no region container, as
// written by editors that only store develop settings or a rating.
const ratingOnlyXmp = `<?xpacket begin='' id='W5M0MpCehiHzreSzNTczkc9d'?>
<x:xmpmeta xmlns:x='adobe:ns:meta/'>
<rdf:RDF xmlns:rdf='http://www.w3.org/1999/02/22-rdf-syntax-ns#'>
 <rdf:Description rdf:about='' xmlns:xmp='http://ns.adobe.com/xap/1.0/' xmp:Rating='4'/>
</rdf:RDF>
</x:xmpmeta>
<?xpacket end='w'?>`

func TestReconcileXmpFaces(t *testing.T) {
	config.TestConfig()

	t.Run("Case1_NoMarker_CreatesXmp", func(t *testing.T) {
		file := newXmpFile(t)
		markers := runReconcile(t, file, []meta.Face{region("Alice", xmpArea)})
		require.Len(t, markers, 1)
		m := markers[0]
		assert.Equal(t, entity.SrcXmp, m.MarkerSrc)
		assert.Equal(t, entity.SrcXmp, m.SubjSrc)
		assert.Equal(t, "Alice", m.MarkerName)
		assert.NotEmpty(t, m.SubjUID)
		assert.InDelta(t, xmpArea.X, m.X, 0.001)
	})

	t.Run("Case2_AiAutoName_XmpWins", func(t *testing.T) {
		file := newXmpFile(t)
		auto := newXmpSubject(t, "AutoAlice", entity.SrcAuto)
		ai := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcAuto, auto.SubjUID, "AutoAlice", false)

		markers := runReconcile(t, file, []meta.Face{region("Alice2", xmpArea)})
		require.Len(t, markers, 1)
		m := markers[0]
		assert.Equal(t, ai.MarkerUID, m.MarkerUID, "must reuse the AI marker")
		assert.Equal(t, entity.SrcImage, m.MarkerSrc, "box origin must stay SrcImage")
		assert.Equal(t, entity.SrcXmp, m.SubjSrc)
		assert.Equal(t, "Alice2", m.MarkerName)
		assert.InDelta(t, xmpArea.X, m.X, 0.001, "AI box unchanged")
	})

	t.Run("Case3_ManualName_XmpIgnored", func(t *testing.T) {
		file := newXmpFile(t)
		manual := newXmpSubject(t, "ManualAlice", entity.SrcManual)
		addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcManual, manual.SubjUID, "ManualAlice", false)

		markers := runReconcile(t, file, []meta.Face{region("Alicia", xmpArea)})
		require.Len(t, markers, 1)
		m := markers[0]
		assert.Equal(t, entity.SrcManual, m.SubjSrc, "manual name must win")
		assert.Equal(t, "ManualAlice", m.MarkerName)
	})

	t.Run("Case4_AiNoName_LinkExisting", func(t *testing.T) {
		file := newXmpFile(t)
		bob := newXmpSubject(t, "Bob4", entity.SrcMarker)
		ai := addXmpMarker(t, file, xmpArea, entity.SrcImage, "", "", "", false)

		// XMP casing differs from the Person; the Person must not be renamed.
		markers := runReconcile(t, file, []meta.Face{region("bob4", xmpArea)})
		require.Len(t, markers, 1)
		m := markers[0]
		assert.Equal(t, ai.MarkerUID, m.MarkerUID)
		assert.Equal(t, bob.SubjUID, m.SubjUID, "must link to existing Person")
		assert.Equal(t, entity.SrcImage, m.MarkerSrc)
		assert.Equal(t, entity.SrcXmp, m.SubjSrc)
		refreshed := entity.FindSubjectByName("Bob4", false)
		require.NotNil(t, refreshed)
		assert.Equal(t, "Bob4", refreshed.SubjName, "Person name must not be globally renamed to lowercase")
	})

	t.Run("Case5_AiNoName_NewPerson", func(t *testing.T) {
		file := newXmpFile(t)
		ai := addXmpMarker(t, file, xmpArea, entity.SrcImage, "", "", "", false)
		assert.Nil(t, entity.FindSubjectByName("Cara5", false))

		markers := runReconcile(t, file, []meta.Face{region("Cara5", xmpArea)})
		require.Len(t, markers, 1)
		m := markers[0]
		assert.Equal(t, ai.MarkerUID, m.MarkerUID)
		assert.Equal(t, entity.SrcImage, m.MarkerSrc)
		assert.Equal(t, entity.SrcXmp, m.SubjSrc)
		assert.NotEmpty(t, m.SubjUID)
		assert.NotNil(t, entity.FindSubjectByName("Cara5", false), "new Person must be created")
	})

	t.Run("Case6_RejectedMarker_StaysRejected", func(t *testing.T) {
		file := newXmpFile(t)
		rejected := addXmpMarker(t, file, xmpArea, entity.SrcImage, "", "", "", true)

		markers := runReconcile(t, file, []meta.Face{region("Ghost", xmpArea)})
		require.Len(t, markers, 1, "no new marker may be created over a rejected one")
		m := markers[0]
		assert.Equal(t, rejected.MarkerUID, m.MarkerUID)
		assert.True(t, m.MarkerInvalid, "must stay rejected")
		assert.Empty(t, m.MarkerName)
		assert.Empty(t, m.SubjUID)
	})

	t.Run("Case7_Idempotent", func(t *testing.T) {
		file := newXmpFile(t)
		first := runReconcile(t, file, []meta.Face{region("Dave", xmpArea)})
		require.Len(t, first, 1)
		changes, err := reconcileXmpFaces(meta.FaceRegions{Faces: []meta.Face{region("Dave", xmpArea)}, Declared: true}, file, file.Markers())
		require.NoError(t, err)
		assert.Zero(t, changes, "unchanged XMP must not report marker changes")
		_, err = file.SaveMarkers()
		require.NoError(t, err)
		second, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		require.Len(t, second, 1, "re-import must not duplicate")
		assert.Equal(t, first[0].MarkerUID, second[0].MarkerUID)
		assert.Equal(t, "Dave", second[0].MarkerName)
	})

	t.Run("Case8_DuplicateRegions_SingleMarker", func(t *testing.T) {
		file := newXmpFile(t)
		markers := runReconcile(t, file, []meta.Face{region("Eve", xmpArea), region("Eve", xmpArea)})
		require.Len(t, markers, 1, "duplicate regions must collapse to one marker")
	})

	t.Run("Unnamed_CreatesReviewMarker", func(t *testing.T) {
		file := newXmpFile(t)
		markers := runReconcile(t, file, []meta.Face{region("", xmpArea)})
		require.Len(t, markers, 1)
		m := markers[0]
		assert.Equal(t, entity.SrcXmp, m.MarkerSrc)
		assert.True(t, m.MarkerReview, "unnamed region must be flagged for review")
		assert.Empty(t, m.SubjUID, "no Person for an unnamed region")
	})

	t.Run("NamedNoOverlap_CreatesSecondMarker", func(t *testing.T) {
		file := newXmpFile(t)
		addXmpMarker(t, file, xmpArea, entity.SrcImage, "", "", "", false)
		markers := runReconcile(t, file, []meta.Face{region("Faraway", xmpFarArea)})
		require.Len(t, markers, 2, "a non-overlapping named region must add a marker")
	})

	t.Run("ValidAndRejectedOverlap_NamesValid", func(t *testing.T) {
		file := newXmpFile(t)
		addXmpMarker(t, file, xmpArea, entity.SrcImage, "", "", "", true) // rejected
		ai := addXmpMarker(t, file, xmpArea, entity.SrcImage, "", "", "", false)

		markers := runReconcile(t, file, []meta.Face{region("Hank", xmpArea)})
		var named *entity.Marker
		for i := range markers {
			if markers[i].MarkerUID == ai.MarkerUID {
				named = &markers[i]
			}
		}
		require.NotNil(t, named)
		assert.Equal(t, "Hank", named.MarkerName, "valid marker must be named even when a rejected marker also overlaps")
		assert.Equal(t, entity.SrcXmp, named.SubjSrc)
	})

	t.Run("NoClustering_XmpMarkerHasNoEmbedding", func(t *testing.T) {
		file := newXmpFile(t)
		markers := runReconcile(t, file, []meta.Face{region("Grace", xmpArea)})
		require.Len(t, markers, 1)
		assert.Empty(t, markers[0].EmbeddingsJSON, "XMP marker must carry no embedding")
		assert.Empty(t, markers[0].FaceID, "XMP marker must not seed a shared face")
	})

	t.Run("StaleLink_RepairedAndPersisted", func(t *testing.T) {
		file := newXmpFile(t)

		// A Person named "AliceRepair" exists independently of the marker.
		alice := newXmpSubject(t, "AliceRepair", entity.SrcMarker)

		// A prior import left the marker named but unlinked (empty SubjUID), so
		// the marker->Person link is broken in the database.
		stale := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, "", "AliceRepair", false)
		require.Empty(t, stale.SubjUID, "precondition: marker starts unlinked")

		runReconcile(t, file, []meta.Face{region("AliceRepair", xmpArea)})

		// Re-query from the DB: the in-memory repair must be durably persisted.
		saved := entity.FindMarker(stale.MarkerUID)
		require.NotNil(t, saved)
		assert.Equal(t, "AliceRepair", saved.MarkerName)
		assert.Equal(t, alice.SubjUID, saved.SubjUID, "stale marker must be relinked to the existing Person and persisted")
		assert.Equal(t, entity.SrcXmp, saved.SubjSrc)
	})

	t.Run("StaleLink_MissingPerson_CreatesRatherThanDetaches", func(t *testing.T) {
		file := newXmpFile(t)

		// The marker is named but unlinked and no matching Person exists yet.
		stale := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, "", "BobRepair", false)
		require.Empty(t, stale.SubjUID, "precondition: marker starts unlinked")
		require.Nil(t, entity.FindSubjectByName("BobRepair", false), "precondition: no Person yet")

		runReconcile(t, file, []meta.Face{region("BobRepair", xmpArea)})

		// The repair must create the Person and persist the link, not blank it.
		saved := entity.FindMarker(stale.MarkerUID)
		require.NotNil(t, saved)
		assert.NotEmpty(t, saved.SubjUID, "marker must be linked to a freshly created Person")
		assert.Equal(t, entity.SrcXmp, saved.SubjSrc)
		require.NotNil(t, entity.FindSubjectByName("BobRepair", false), "the XMP import must create the Person")
	})

	t.Run("RemovedRegionDeletesPureXmpMarker", func(t *testing.T) {
		file := newXmpFile(t)
		stale := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Removed", false)

		markers := runReconcile(t, file, nil)
		assert.Empty(t, markers)
		assert.Nil(t, entity.FindMarker(stale.MarkerUID))
	})

	t.Run("MovedRegionReplacesPureXmpMarker", func(t *testing.T) {
		file := newXmpFile(t)
		first := runReconcile(t, file, []meta.Face{region("Moved", xmpArea)})
		require.Len(t, first, 1)

		second := runReconcile(t, file, []meta.Face{region("Moved", xmpFarArea)})
		require.Len(t, second, 1)
		assert.NotEqual(t, first[0].MarkerUID, second[0].MarkerUID)
		assert.InDelta(t, xmpFarArea.X, second[0].X, 0.001)
	})
	t.Run("OverlappingMovedRegionUpdatesPureXmpMarker", func(t *testing.T) {
		file := newXmpFile(t)
		first := runReconcile(t, file, []meta.Face{region("Moved Nearby", xmpArea)})
		require.Len(t, first, 1)

		movedArea := xmpArea
		movedArea.X += 0.12
		second := runReconcile(t, file, []meta.Face{region("Moved Nearby", movedArea)})
		require.Len(t, second, 1)
		assert.Equal(t, first[0].MarkerUID, second[0].MarkerUID)
		assert.InDelta(t, movedArea.X, second[0].X, 0.001)

		saved := entity.FindMarker(second[0].MarkerUID)
		require.NotNil(t, saved)
		assert.InDelta(t, movedArea.X, saved.X, 0.001, "updated XMP geometry must be persisted")
	})

	t.Run("RenamedRegionUpdatesPureXmpMarker", func(t *testing.T) {
		file := newXmpFile(t)
		first := runReconcile(t, file, []meta.Face{region("Before", xmpArea)})
		require.Len(t, first, 1)

		second := runReconcile(t, file, []meta.Face{region("After", xmpArea)})
		require.Len(t, second, 1)
		assert.Equal(t, first[0].MarkerUID, second[0].MarkerUID)
		assert.Equal(t, "After", second[0].MarkerName)
	})

	t.Run("UnnamedRegionClearsPriorXmpName", func(t *testing.T) {
		file := newXmpFile(t)
		first := runReconcile(t, file, []meta.Face{region("Named", xmpArea)})
		require.Len(t, first, 1)

		second := runReconcile(t, file, []meta.Face{region("", xmpArea)})
		require.Len(t, second, 1)
		assert.Equal(t, first[0].MarkerUID, second[0].MarkerUID)
		assert.Empty(t, second[0].MarkerName)
		assert.Empty(t, second[0].SubjUID)
		assert.True(t, second[0].MarkerReview)
	})

	t.Run("RejectedXmpMarkerIsPreserved", func(t *testing.T) {
		file := newXmpFile(t)
		rejected := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Rejected", true)

		markers := runReconcile(t, file, nil)
		require.Len(t, markers, 1)
		assert.Equal(t, rejected.MarkerUID, markers[0].MarkerUID)
		assert.True(t, markers[0].MarkerInvalid)
	})

	t.Run("ManualXmpMarkerIsPreserved", func(t *testing.T) {
		file := newXmpFile(t)
		manual := newXmpSubject(t, "Manual Preserve", entity.SrcManual)
		kept := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcManual, manual.SubjUID, manual.SubjName, false)

		markers := runReconcile(t, file, nil)
		require.Len(t, markers, 1)
		assert.Equal(t, kept.MarkerUID, markers[0].MarkerUID)
		assert.Equal(t, entity.SrcManual, markers[0].SubjSrc)
	})

	t.Run("CorrectedRegionsMoveXmpNames", func(t *testing.T) {
		file := newXmpFile(t)
		first := newXmpSubject(t, "Corrected First", entity.SrcXmp)
		second := newXmpSubject(t, "Corrected Second", entity.SrcXmp)
		manual := newXmpSubject(t, "Corrected Manual", entity.SrcManual)

		// Names and boxes from an earlier mapping that placed the regions elsewhere.
		misplacedArea := crop.Area{Name: "face", X: 0.05, Y: 0.70, W: 0.1, H: 0.1}
		manualArea := crop.Area{Name: "face", X: 0.05, Y: 0.05, W: 0.1, H: 0.1}
		near := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, second.SubjUID, second.SubjName, false)
		far := addXmpMarker(t, file, xmpFarArea, entity.SrcImage, entity.SrcXmp, first.SubjUID, first.SubjName, false)
		misplaced := addXmpMarker(t, file, misplacedArea, entity.SrcXmp, entity.SrcXmp, "", "Corrected Third", false)
		kept := addXmpMarker(t, file, manualArea, entity.SrcXmp, entity.SrcManual, manual.SubjUID, manual.SubjName, false)

		markers := runReconcile(t, file, []meta.Face{region("Corrected First", xmpArea), region("Corrected Second", xmpFarArea)})
		require.Len(t, markers, 3)

		byUID := make(map[string]entity.Marker, len(markers))
		for _, m := range markers {
			byUID[m.MarkerUID] = m
		}

		assert.Equal(t, "Corrected First", byUID[near.MarkerUID].MarkerName)
		assert.Equal(t, first.SubjUID, byUID[near.MarkerUID].SubjUID)
		assert.Equal(t, "Corrected Second", byUID[far.MarkerUID].MarkerName)
		assert.Equal(t, second.SubjUID, byUID[far.MarkerUID].SubjUID)
		assert.Nil(t, entity.FindMarker(misplaced.MarkerUID), "a stale XMP marker must be deleted")
		require.Contains(t, byUID, kept.MarkerUID, "a manually assigned face must be kept")
		assert.Equal(t, manual.SubjUID, byUID[kept.MarkerUID].SubjUID)
		assert.Equal(t, entity.SrcManual, byUID[kept.MarkerUID].SubjSrc)
	})

	t.Run("WholeImageXmpMarkerBindsNoRegion", func(t *testing.T) {
		file := newXmpFile(t)
		wholeImage := crop.Area{Name: "face", X: 0, Y: 0, W: 1, H: 1}
		frame := addXmpMarker(t, file, wholeImage, entity.SrcXmp, "", "", "", false)
		ai := addXmpMarker(t, file, xmpArea, entity.SrcImage, "", "", "", false)

		markers := runReconcile(t, file, []meta.Face{region("Whole Image Region", xmpArea)})
		require.Len(t, markers, 1)
		assert.Equal(t, ai.MarkerUID, markers[0].MarkerUID, "the region must name the detected marker")
		assert.Equal(t, "Whole Image Region", markers[0].MarkerName)
		assert.Nil(t, entity.FindMarker(frame.MarkerUID), "the whole-image marker must be deleted")
	})
	t.Run("RejectedWholeImageXmpMarkerHidesNoRegion", func(t *testing.T) {
		file := newXmpFile(t)
		wholeImage := crop.Area{Name: "face", X: 0, Y: 0, W: 1, H: 1}
		rejected := addXmpMarker(t, file, wholeImage, entity.SrcXmp, "", "", "", true)

		markers := runReconcile(t, file, []meta.Face{region("Behind Rejected", xmpArea)})
		require.Len(t, markers, 2)

		var created *entity.Marker
		for i := range markers {
			if markers[i].MarkerUID == rejected.MarkerUID {
				assert.True(t, markers[i].MarkerInvalid, "a rejected marker must be kept")
			} else {
				created = &markers[i]
			}
		}

		require.NotNil(t, created)
		assert.Equal(t, "Behind Rejected", created.MarkerName)
		assert.InDelta(t, xmpArea.X, created.X, 0.001)
	})
	t.Run("NamedWholeImageXmpMarkerStillBinds", func(t *testing.T) {
		file := newXmpFile(t)
		wholeImage := crop.Area{Name: "face", X: 0, Y: 0, W: 1, H: 1}
		named := addXmpMarker(t, file, wholeImage, entity.SrcXmp, entity.SrcXmp, "", "Whole Group", false)

		markers := runReconcile(t, file, []meta.Face{region("Whole Group", wholeImage)})
		require.Len(t, markers, 1)
		assert.Equal(t, named.MarkerUID, markers[0].MarkerUID)
	})

	t.Run("UnnamedWholeImageRegionKeepsMarker", func(t *testing.T) {
		file := newXmpFile(t)
		wholeImage := crop.Area{Name: "face", X: 0, Y: 0, W: 1, H: 1}
		first := runReconcile(t, file, []meta.Face{region("", wholeImage)})
		require.Len(t, first, 1)

		second := runReconcile(t, file, []meta.Face{region("", wholeImage)})
		require.Len(t, second, 1)
		assert.Equal(t, first[0].MarkerUID, second[0].MarkerUID)
	})
	t.Run("RejectedWholeImageMarkerNotRecreated", func(t *testing.T) {
		file := newXmpFile(t)
		wholeImage := crop.Area{Name: "face", X: 0, Y: 0, W: 1, H: 1}
		rejected := addXmpMarker(t, file, wholeImage, entity.SrcXmp, "", "", "", true)

		markers := runReconcile(t, file, []meta.Face{region("", wholeImage)})
		require.Len(t, markers, 1)
		assert.Equal(t, rejected.MarkerUID, markers[0].MarkerUID)
		assert.True(t, markers[0].MarkerInvalid)
	})
	t.Run("ClearedWholeImageNameStaysCleared", func(t *testing.T) {
		file := newXmpFile(t)
		wholeImage := crop.Area{Name: "face", X: 0, Y: 0, W: 1, H: 1}
		cleared := addXmpMarker(t, file, wholeImage, entity.SrcXmp, entity.SrcManual, "", "", false)

		for range 2 {
			markers := runReconcile(t, file, []meta.Face{region("Cleared Whole Group", wholeImage)})
			require.Len(t, markers, 1)
			assert.Equal(t, cleared.MarkerUID, markers[0].MarkerUID)
			assert.Empty(t, markers[0].MarkerName)
			assert.Equal(t, entity.SrcManual, markers[0].SubjSrc)
		}

		assert.Nil(t, entity.FindSubjectByName("Cleared Whole Group", false), "a cleared name must not create a person")
	})

	t.Run("RemovedXmpNameClearsUnclusteredAiMarker", func(t *testing.T) {
		file := newXmpFile(t)
		xmpSubject := newXmpSubject(t, "Temporary XMP", entity.SrcXmp)
		stale := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, xmpSubject.SubjUID, xmpSubject.SubjName, false)

		markers := runReconcile(t, file, nil)
		require.Len(t, markers, 1)
		assert.Equal(t, stale.MarkerUID, markers[0].MarkerUID)
		assert.Empty(t, markers[0].MarkerName)
		assert.Empty(t, markers[0].SubjUID)
		assert.Empty(t, markers[0].SubjSrc)
		assert.True(t, markers[0].MarkerReview)
	})

	t.Run("RemovedXmpNameRestoresClusteredAiName", func(t *testing.T) {
		file := newXmpFile(t)
		autoSubject := newXmpSubject(t, "Restored Auto", entity.SrcAuto)
		xmpSubject := newXmpSubject(t, "Temporary Cluster XMP", entity.SrcXmp)
		xmpHashSeq++
		cluster := &entity.Face{
			ID:      fmt.Sprintf("XMPRESTORE%032X", xmpHashSeq),
			FaceSrc: entity.SrcAuto,
			SubjUID: autoSubject.SubjUID,
			Samples: 1,
		}
		require.NoError(t, entity.Db().Create(cluster).Error)

		stale := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, xmpSubject.SubjUID, xmpSubject.SubjName, false)
		stale.FaceID = cluster.ID
		require.NoError(t, stale.Update("FaceID", cluster.ID))

		markers := runReconcile(t, file, nil)
		require.Len(t, markers, 1)
		assert.Equal(t, "Restored Auto", markers[0].MarkerName)
		assert.Equal(t, autoSubject.SubjUID, markers[0].SubjUID)
		assert.Equal(t, entity.SrcAuto, markers[0].SubjSrc)
		assert.False(t, markers[0].MarkerReview)
	})

	t.Run("OverlappingRegionsKeepDistinctMarkers", func(t *testing.T) {
		file := newXmpFile(t)
		// Two overlapping face rectangles: each region must bind its own marker
		// instead of both collapsing onto the first, which would delete the
		// second as stale.
		areaA := crop.Area{Name: "face", X: 0.40, Y: 0.40, W: 0.10, H: 0.10}
		areaB := crop.Area{Name: "face", X: 0.45, Y: 0.40, W: 0.10, H: 0.10}
		markerA := addXmpMarker(t, file, areaA, entity.SrcXmp, entity.SrcXmp, "", "Ann", false)
		markerB := addXmpMarker(t, file, areaB, entity.SrcXmp, entity.SrcXmp, "", "Bea", false)

		markers := runReconcile(t, file, []meta.Face{region("Ann", areaA), region("Bea", areaB)})
		require.Len(t, markers, 2, "overlapping regions must not delete a distinct marker")
		survived := map[string]bool{}
		for _, m := range markers {
			survived[m.MarkerUID] = true
		}
		assert.True(t, survived[markerA.MarkerUID] && survived[markerB.MarkerUID], "both original markers must survive")
	})

	t.Run("PartialSetDoesNotDeleteUnmatched", func(t *testing.T) {
		file := newXmpFile(t)
		stale := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Keep", false)

		changed, err := reconcileXmpFaces(meta.FaceRegions{Declared: true, Partial: true}, file, file.Markers())
		require.NoError(t, err)
		assert.Zero(t, changed, "a partial parse must not report deletions")
		_, err = file.SaveMarkers()
		require.NoError(t, err)
		assert.NotNil(t, entity.FindMarker(stale.MarkerUID), "a partial parse must not delete unmatched markers")
	})
}

// TestReconcileXmpFaces_OverwritesClusteredAiFace models an auto-clustered person spanning two
// photos whose name is later overwritten by a different XMP tag on one of them. Only the tagged
// marker is relabeled: the sibling, the shared cluster and the person's global name stay intact.
func TestReconcileXmpFaces_OverwritesClusteredAiFace(t *testing.T) {
	config.TestConfig()

	// The AI recognized "AutoAlice" and clustered her across two photos.
	autoPerson := newXmpSubject(t, "AutoAlice", entity.SrcAuto)

	emb := make(face.Embedding, len(face.NullEmbedding))
	emb[0], emb[1] = 2, 1

	cluster := &entity.Face{
		ID:            "XMPCLUSTER0000000000000000000000000000000A",
		FaceSrc:       entity.SrcAuto,
		SubjUID:       autoPerson.SubjUID,
		EmbeddingJSON: (face.Embeddings{emb}).JSON(),
		Samples:       2,
	}
	require.NoError(t, entity.Db().Create(cluster).Error)

	// clustered persists a detected AI marker tied to the shared face cluster.
	clustered := func(file *entity.File) *entity.Marker {
		m := entity.NewMarker(*file, xmpArea, autoPerson.SubjUID, entity.SrcImage, entity.MarkerFace, 100, 100)
		require.NotNil(t, m)
		m.SubjSrc = entity.SrcAuto
		m.MarkerName = "AutoAlice"
		m.FaceID = cluster.ID
		m.FaceDist = 0.1
		m.SetEmbeddings(face.Embeddings{emb}, face.EmbeddingModelName(), face.EngineONNX)
		require.NoError(t, m.Create())
		return m
	}

	file1 := newXmpFile(t)
	file2 := newXmpFile(t)
	markerA := clustered(file1)
	markerB := clustered(file2)

	// A different XMP tag lands on the first photo's face.
	runReconcile(t, file1, []meta.Face{region("XmpBob", xmpArea)})

	// Tagged marker: relabeled to the XMP person, box + detection origin kept.
	gotA := entity.FindMarker(markerA.MarkerUID)
	require.NotNil(t, gotA)
	assert.Equal(t, "XmpBob", gotA.MarkerName, "tagged marker must adopt the XMP name")
	assert.Equal(t, entity.SrcXmp, gotA.SubjSrc)
	assert.Equal(t, entity.SrcImage, gotA.MarkerSrc, "detection box origin must stay SrcImage")
	assert.InDelta(t, xmpArea.X, gotA.X, 0.001, "AI box must be unchanged")
	xmpBob := entity.FindSubjectByName("XmpBob", false)
	require.NotNil(t, xmpBob, "a fresh person must be created for the XMP name")
	assert.Equal(t, xmpBob.SubjUID, gotA.SubjUID)
	assert.NotEqual(t, autoPerson.SubjUID, gotA.SubjUID, "tagged marker must point to the new person")
	// The marker keeps its cluster link (FaceID) while pointing at a different
	// subject — a known v1 limitation: XMP renames do not re-cluster the face.
	assert.Equal(t, cluster.ID, gotA.FaceID, "cluster link is intentionally left intact in v1")

	// Sibling marker on the other photo must be completely untouched.
	gotB := entity.FindMarker(markerB.MarkerUID)
	require.NotNil(t, gotB)
	assert.Equal(t, "AutoAlice", gotB.MarkerName, "sibling marker name must not change")
	assert.Equal(t, autoPerson.SubjUID, gotB.SubjUID, "sibling marker must keep the auto person")
	assert.Equal(t, entity.SrcAuto, gotB.SubjSrc, "sibling marker source must stay SrcAuto")

	// The shared cluster and the original person's global name must be intact.
	gotFace := entity.FindFace(cluster.ID)
	require.NotNil(t, gotFace)
	assert.Equal(t, autoPerson.SubjUID, gotFace.SubjUID, "shared face cluster must not be reassigned")
	gotPerson := entity.FindSubject(autoPerson.SubjUID)
	require.NotNil(t, gotPerson)
	assert.Equal(t, "AutoAlice", gotPerson.SubjName, "auto person must not be globally renamed")
}

func TestCollectXmpFaces(t *testing.T) {
	c := config.TestConfig()
	if c.ExifToolBin() == "" {
		t.Skip("exiftool not configured")
	}

	t.Run("Embedded", func(t *testing.T) {
		m, err := NewMediaFile("testdata/xmp-faces/embedded-mwg.jpg")
		require.NoError(t, err)
		// Generate the ExifTool JSON cache the index flow relies on before reading.
		require.NoError(t, m.CreateExifToolJson(NewConvert(c)))
		faces := mustCollectXmpFaces(t, m)
		require.Len(t, faces, 1)
		assert.Equal(t, "Alice", faces[0].Name)
		assert.InDelta(t, 0.45, faces[0].X, 0.01)
	})

	t.Run("Sidecar", func(t *testing.T) {
		m, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
		require.NoError(t, err)
		faces := mustCollectXmpFaces(t, m)
		require.GreaterOrEqual(t, len(faces), 1)
		found := false
		for _, f := range faces {
			if f.Name == "Cara" {
				found = true
			}
		}
		assert.True(t, found, "sidecar region 'Cara' must be collected, got %+v", faces)
	})

	t.Run("RotatedOrientation6", func(t *testing.T) {
		m, err := NewMediaFile("testdata/xmp-faces/rotated-o6.jpg")
		require.NoError(t, err)
		require.NoError(t, m.CreateExifToolJson(NewConvert(c)))
		faces := mustCollectXmpFaces(t, m)
		require.Len(t, faces, 1)
		f := faces[0]
		// center (0.5,0.4) size (0.1,0.15) -> TL (0.45,0.325); rotateRect(...,6)
		// = (1-0.325-0.15, 0.45, 0.15, 0.1) = (0.525,0.45,0.15,0.1).
		assert.Equal(t, "Rita", f.Name)
		assert.InDelta(t, 0.525, f.X, 0.01)
		assert.InDelta(t, 0.45, f.Y, 0.01)
		assert.InDelta(t, 0.15, f.W, 0.01)
		assert.InDelta(t, 0.10, f.H, 0.01)
	})
	t.Run("RotatedOrientation6Microsoft", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "microsoft-rotated")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		require.NoError(t, fs.Copy("testdata/xmp-faces/rotated-o6.jpg", imageName, false))

		// #nosec G204 -- the test binary and destination come from an isolated config.
		cmd := exec.Command(c.ExifToolBin(), "-overwrite_original", "-XMP-mwg-rs:all=",
			"-XMP-MP:RegionInfoMP={Regions=[{PersonDisplayName=Rita,Rectangle=0.1|, 0.2|, 0.3|, 0.15}]}", imageName)
		output, err := cmd.CombinedOutput()
		require.NoErrorf(t, err, "writing Microsoft regions failed: %s", output)

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		require.NoError(t, m.CreateExifToolJson(NewConvert(c)))
		faces := mustCollectXmpFaces(t, m)
		require.Len(t, faces, 1)
		f := faces[0]
		// Without MWG faces, orientation 6 maps the Microsoft rectangle like orientation 8:
		// rotateRect(0.1, 0.2, 0.3, 0.15, 8) = (0.2, 0.6, 0.15, 0.3).
		assert.Equal(t, "Rita", f.Name)
		assert.InDelta(t, 0.20, f.X, 0.01)
		assert.InDelta(t, 0.60, f.Y, 0.01)
		assert.InDelta(t, 0.15, f.W, 0.01)
		assert.InDelta(t, 0.30, f.H, 0.01)
	})
}

// TestCollectXmpFaces_AuthoritativeSidecar verifies sidecar selection and fallback metadata.
func TestCollectXmpFaces_AuthoritativeSidecar(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-authoritative-xmp")

	t.Run("NewestSidecarWins", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "newest")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		genericName := filepath.Join(dir, "photo.xmp")
		fullName := filepath.Join(dir, "photo.jpg.xmp")
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
		writeNamedXmp(t, genericName, "New Generic")
		writeNamedXmp(t, fullName, "Old Full")

		oldStamp := time.Unix(1700000000, 0)
		newStamp := oldStamp.Add(time.Second)
		require.NoError(t, os.Chtimes(fullName, oldStamp, oldStamp))
		require.NoError(t, os.Chtimes(genericName, newStamp, newStamp))

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		faces := mustCollectXmpFaces(t, m)
		require.Len(t, faces, 1)
		assert.Equal(t, "New Generic", faces[0].Name)
	})

	t.Run("NewestUnreadableSidecarBlocksOlder", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "newest-unreadable")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		genericName := filepath.Join(dir, "photo.xmp")
		fullName := filepath.Join(dir, "photo.jpg.xmp")
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
		writeNamedXmp(t, genericName, "Old Generic")
		require.NoError(t, os.WriteFile(fullName, []byte("<broken"), fs.ModeFile)) //nolint:gosec // isolated test path

		oldStamp := time.Unix(1700000000, 0)
		newStamp := oldStamp.Add(time.Second)
		require.NoError(t, os.Chtimes(genericName, oldStamp, oldStamp))
		require.NoError(t, os.Chtimes(fullName, newStamp, newStamp))

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		regions, err := collectXmpFaces(m)
		require.NoError(t, err)
		assert.Empty(t, regions.Faces, "an older sidecar must not be read when the newest cannot be")
		assert.False(t, regions.Declared)
		assert.True(t, regions.Partial)
	})

	t.Run("EqualTimeFullNameWins", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "tie")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		genericName := filepath.Join(dir, "photo.xmp")
		fullName := filepath.Join(dir, "photo.jpg.xmp")
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
		writeNamedXmp(t, genericName, "Generic")
		writeNamedXmp(t, fullName, "Full Name")

		stamp := time.Unix(1700000000, 0)
		require.NoError(t, os.Chtimes(genericName, stamp, stamp))
		require.NoError(t, os.Chtimes(fullName, stamp, stamp))

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		faces := mustCollectXmpFaces(t, m)
		require.Len(t, faces, 1)
		assert.Equal(t, "Full Name", faces[0].Name)
	})

	t.Run("SidecarOverridesEmbedded", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "override")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		xmpName := imageName + fs.ExtXMP
		require.NoError(t, fs.Copy("testdata/xmp-faces/embedded-mwg.jpg", imageName, false))
		writeNamedXmp(t, xmpName, "Sidecar Person")

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		faces := mustCollectXmpFaces(t, m)
		require.Len(t, faces, 1)
		assert.Equal(t, "Sidecar Person", faces[0].Name)
		assert.False(t, hasFaceName(faces, "Alice"), "embedded faces must not be merged when a sidecar exists")
	})

	t.Run("MalformedSidecarSkipped", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "malformed")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
		require.NoError(t, os.WriteFile(imageName+fs.ExtXMP, []byte("<broken"), fs.ModeFile)) //nolint:gosec // isolated test path

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		hook := captureLog(t)
		regions, err := collectXmpFaces(m)
		require.NoError(t, err)
		assert.Empty(t, regions.Faces)
		assert.False(t, regions.Declared)
		assert.True(t, regions.Partial, "a sidecar that cannot be read must not drive the sweep")
		assert.Empty(t, loggedMessages(hook, logrus.WarnLevel))
		assert.Contains(t, loggedMessages(hook, logrus.DebugLevel), "faces: metadata: invalid xml on line 1 in photo.jpg.xmp (xmp)")
	})

	t.Run("MissingSidecarOrientationUsesSource", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "orientation")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		require.NoError(t, fs.Copy("testdata/xmp-faces/rotated-o6.jpg", imageName, false))
		writeNamedXmp(t, imageName+fs.ExtXMP, "Fallback Orientation")

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		faces := mustCollectXmpFaces(t, m)
		require.Len(t, faces, 1)
		assert.Equal(t, "Fallback Orientation", faces[0].Name)
		// The sidecar holds only a Microsoft region, which uses the opposite rotation on orientation 6.
		assert.InDelta(t, 0.20, faces[0].X, 0.01)
		assert.InDelta(t, 0.60, faces[0].Y, 0.01)
		assert.InDelta(t, 0.15, faces[0].W, 0.01)
		assert.InDelta(t, 0.10, faces[0].H, 0.01)
	})
}

// TestApplyXmpFaces_MalformedSidecarPreservesMarkers verifies that a sidecar that cannot be read keeps existing markers.
func TestApplyXmpFaces_MalformedSidecarPreservesMarkers(t *testing.T) {
	c := newXmpIndexConfig(t, "apply-malformed-xmp")
	dir := filepath.Join(c.OriginalsPath(), "malformed-preserve")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
	imageName := filepath.Join(dir, "photo.jpg")
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
	require.NoError(t, os.WriteFile(imageName+fs.ExtXMP, []byte("<broken"), fs.ModeFile)) //nolint:gosec // isolated test path

	m, err := NewMediaFile(imageName)
	require.NoError(t, err)
	file := newXmpFile(t)
	existing := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Keep Me", false)

	saved, _, err := ApplyXmpFaces(m, file)
	require.NoError(t, err)
	assert.False(t, saved)
	assert.NotNil(t, entity.FindMarker(existing.MarkerUID), "parse errors must not delete existing XMP markers")
}

// TestCollectXmpFaces_RelatedRawSidecars verifies RAW sidecar naming and locations.
func TestCollectXmpFaces_RelatedRawSidecars(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-related-raw-xmp")

	tests := []struct {
		name    string
		xmpName func(string) string
	}{
		{
			name: "BaseNameInOriginals",
			xmpName: func(dir string) string {
				return filepath.Join(c.OriginalsPath(), dir, "face.xmp")
			},
		},
		{
			name: "FullNameInOriginals",
			xmpName: func(dir string) string {
				return filepath.Join(c.OriginalsPath(), dir, "face.dng.xmp")
			},
		},
		{
			name: "FullNameInSidecar",
			xmpName: func(dir string) string {
				return filepath.Join(c.SidecarPath(), dir, "face.dng.xmp")
			},
		},
		{
			name: "BaseNameInHidden",
			xmpName: func(dir string) string {
				return filepath.Join(c.OriginalsPath(), dir, fs.PPHiddenPathname, "face.xmp")
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := strings.ToLower(tc.name)
			rawName := filepath.Join(c.OriginalsPath(), dir, "face.dng")
			previewName := filepath.Join(c.SidecarPath(), dir, "face.dng.jpg")

			raw, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng"))
			require.NoError(t, err)
			require.NoError(t, raw.Copy(rawName, false))
			require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", previewName, false))
			require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg.xmp", tc.xmpName(dir), false))

			preview, err := NewMediaFile(previewName)
			require.NoError(t, err)

			faces := mustCollectXmpFaces(t, preview)
			require.True(t, hasFaceName(faces, "Cara"), "related RAW sidecar face not collected: %+v", faces)
		})
	}
}

// hasFaceName reports whether parsed XMP faces contain the specified name.
func hasFaceName(faces []meta.Face, name string) bool {
	for i := range faces {
		if faces[i].Name == name {
			return true
		}
	}

	return false
}

// TestIndexRelated_XmpFacesFromLogicalSource verifies source-to-primary reconciliation.
func TestIndexRelated_XmpFacesFromLogicalSource(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	t.Run("HeicEmbedded", func(t *testing.T) {
		c := newXmpIndexConfig(t, "index-related-heic-xmp")
		if c.ExifToolBin() == "" {
			t.Skip("exiftool not configured")
		}

		dir := filepath.Join(c.OriginalsPath(), "heic")
		heicName := filepath.Join(dir, "face.heic")
		previewName := filepath.Join(dir, "face.jpg")
		writeHeicXmpFace(t, c, heicName)
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", previewName, false))

		main, err := NewMediaFile(heicName)
		require.NoError(t, err)
		related, err := main.RelatedFiles(false)
		require.NoError(t, err)
		require.True(t, related.Main.IsHeic())

		opt := IndexOptionsSingle(c)
		opt.Convert = false
		opt.DetectFaces = false
		opt.DetectNsfw = false
		opt.GenerateLabels = false
		opt.ImportFaceTags = true

		result := IndexRelated(related, NewIndex(c, NewConvert(c), NewFiles(), NewPhotos()), opt)
		require.True(t, result.Success(), "HEIC indexing failed: %v", result.Err)

		primary, err := entity.PrimaryFile(result.PhotoUID)
		require.NoError(t, err)
		require.True(t, primary.FilePrimary)
		require.Equal(t, "heic/face.jpg", primary.FileName)

		markers, err := entity.FindMarkers(primary.FileUID)
		require.NoError(t, err)
		require.True(t, hasXmpMarkerName(markers, "HeicAlice"), "embedded HEIC face not imported: %+v", markers)
	})

	rawSidecars := []struct {
		name     string
		fileName string
	}{
		{name: "BaseName", fileName: "face.xmp"},
		{name: "FullName", fileName: "face.dng.xmp"},
	}

	for _, tc := range rawSidecars {
		t.Run("RawSidecar"+tc.name, func(t *testing.T) {
			c := newXmpIndexConfig(t, "index-related-raw-"+strings.ToLower(tc.name))
			dir := filepath.Join(c.OriginalsPath(), strings.ToLower(tc.name))
			rawName := filepath.Join(dir, "face.dng")
			previewName := filepath.Join(dir, "face.jpg")
			xmpName := filepath.Join(dir, tc.fileName)

			raw, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng"))
			require.NoError(t, err)
			require.NoError(t, raw.Copy(rawName, false))
			require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", previewName, false))
			require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg.xmp", xmpName, false))

			main, err := NewMediaFile(rawName)
			require.NoError(t, err)
			related, err := main.RelatedFiles(false)
			require.NoError(t, err)
			require.True(t, related.Main.IsRaw())

			opt := IndexOptionsSingle(c)
			opt.Convert = false
			opt.DetectFaces = false
			opt.DetectNsfw = false
			opt.GenerateLabels = false
			opt.ImportFaceTags = true
			if tc.name == "BaseName" {
				opt.ImportFaceTags = false
			}

			ind := NewIndex(c, NewConvert(c), NewFiles(), NewPhotos())
			result := IndexRelated(related, ind, opt)
			require.True(t, result.Success(), "RAW indexing failed: %v", result.Err)

			primary, err := entity.PrimaryFile(result.PhotoUID)
			require.NoError(t, err)
			markers, err := entity.FindMarkers(primary.FileUID)
			require.NoError(t, err)

			if tc.name == "BaseName" {
				require.False(t, hasXmpMarkerName(markers, "Cara"), "disabled XMP import must not create markers")

				related, err = main.RelatedFiles(false)
				require.NoError(t, err)
				opt.ImportFaceTags = true
				opt.Rescan = true
				result = IndexRelated(related, ind, opt)
				require.True(t, result.Success(), "RAW XMP rescan failed: %v", result.Err)

				markers, err = entity.FindMarkers(primary.FileUID)
				require.NoError(t, err)
			}

			require.True(t, hasXmpMarkerName(markers, "Cara"), "RAW sidecar face not imported: %+v", markers)

			if tc.fileName != "face.dng.xmp" {
				return
			}

			xmpData, err := os.ReadFile(xmpName) //nolint:gosec // test reads its temporary XMP fixture
			require.NoError(t, err)
			xmpData = []byte(strings.ReplaceAll(string(xmpData), "Cara", "Dana"))
			require.NoError(t, os.WriteFile(xmpName, xmpData, fs.ModeFile)) //nolint:gosec // test rewrites its temporary XMP fixture
			xmpStamp := time.Now().Add(2 * time.Second)
			require.NoError(t, os.Chtimes(xmpName, xmpStamp, xmpStamp))

			xmp, err := NewMediaFile(xmpName)
			require.NoError(t, err)
			incremental := RelatedFiles{Main: main, Files: MediaFiles{xmp}}
			opt.Rescan = false

			result = IndexRelated(incremental, ind, opt)
			require.True(t, result.Success(), "incremental RAW sidecar indexing failed: %v", result.Err)

			markers, err = entity.FindMarkers(primary.FileUID)
			require.NoError(t, err)
			require.Len(t, markers, 1)
			assert.Equal(t, "Dana", markers[0].MarkerName)
		})
	}
}

// TestIndexRelated_XmpFacesArchived checks that an index run that skips archived photos does not import
// the XMP face regions of a sidecar-only update into an archived photo, while a run that includes them does.
func TestIndexRelated_XmpFacesArchived(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	c := newXmpIndexConfig(t, "index-related-xmp-archived")
	dir := filepath.Join(c.OriginalsPath(), "archived")
	rawName := filepath.Join(dir, "face.dng")
	xmpName := filepath.Join(dir, "face.dng.xmp")

	raw, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng"))
	require.NoError(t, err)
	require.NoError(t, raw.Copy(rawName, false))
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", filepath.Join(dir, "face.jpg"), false))
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg.xmp", xmpName, false))

	main, err := NewMediaFile(rawName)
	require.NoError(t, err)
	related, err := main.RelatedFiles(false)
	require.NoError(t, err)

	opt := IndexOptionsSingle(c)
	opt.Convert = false
	opt.DetectFaces = false
	opt.DetectNsfw = false
	opt.GenerateLabels = false
	opt.ImportFaceTags = true

	ind := NewIndex(c, NewConvert(c), NewFiles(), NewPhotos())
	result := IndexRelated(related, ind, opt)
	require.True(t, result.Success(), "RAW indexing failed: %v", result.Err)

	primary, err := entity.PrimaryFile(result.PhotoUID)
	require.NoError(t, err)
	markers, err := entity.FindMarkers(primary.FileUID)
	require.NoError(t, err)
	require.True(t, hasXmpMarkerName(markers, "Cara"), "RAW sidecar face not imported: %+v", markers)

	photo := entity.FindPhoto(entity.Photo{PhotoUID: result.PhotoUID})
	require.NotNil(t, photo)
	require.NoError(t, photo.Archive())

	// indexSidecar renames the person in the sidecar and indexes it as a sidecar-only update.
	// Each call moves the modification time further ahead, so the sidecar is always seen as changed.
	updates := 0
	indexSidecar := func(t *testing.T, name string, skipArchived, rescan bool) IndexResult {
		writeNamedXmp(t, xmpName, name)
		updates++
		stamp := time.Now().Add(time.Duration(updates) * time.Minute)
		require.NoError(t, os.Chtimes(xmpName, stamp, stamp))

		xmp, err := NewMediaFile(xmpName)
		require.NoError(t, err)

		o := opt
		o.SkipArchived = skipArchived
		o.Rescan = rescan

		return IndexRelated(RelatedFiles{Main: main, Files: MediaFiles{xmp}}, ind, o)
	}

	t.Run("SkipArchived", func(t *testing.T) {
		result := indexSidecar(t, "Dana", true, true)
		require.True(t, result.Success(), "%v", result.Err)
		assert.True(t, result.Archived())

		markers, err := entity.FindMarkers(primary.FileUID)
		require.NoError(t, err)
		assert.True(t, hasXmpMarkerName(markers, "Cara"), "archived photo keeps its markers: %+v", markers)
		assert.False(t, hasXmpMarkerName(markers, "Dana"), "archived photo must not import regions: %+v", markers)
	})
	t.Run("SkipArchivedNormalRun", func(t *testing.T) {
		// The unchanged main file is skipped before its archive state is checked, and the sidecar reports it.
		result := indexSidecar(t, "Fiona", true, false)
		require.True(t, result.Success(), "%v", result.Err)
		assert.False(t, result.Archived())

		markers, err := entity.FindMarkers(primary.FileUID)
		require.NoError(t, err)
		assert.False(t, hasXmpMarkerName(markers, "Fiona"), "archived photo must not import regions: %+v", markers)
	})
	t.Run("SkipArchivedMainOnly", func(t *testing.T) {
		// No related file reports the archived photo, so its archive state is looked up.
		uid, archived := indexedPhoto(main)
		assert.Equal(t, photo.PhotoUID, uid)
		assert.True(t, archived)

		writeNamedXmp(t, xmpName, "Ivy")
		o := opt
		o.SkipArchived = true
		o.Rescan = false
		result := IndexRelated(RelatedFiles{Main: main}, ind, o)
		require.True(t, result.Success(), "%v", result.Err)
		require.True(t, result.Skipped())

		markers, err := entity.FindMarkers(primary.FileUID)
		require.NoError(t, err)
		assert.False(t, hasXmpMarkerName(markers, "Ivy"), "archived photo must not import regions: %+v", markers)
	})
	t.Run("RemovedPhoto", func(t *testing.T) {
		// Removed photos are restored when their files change, so they do not count as archived.
		require.NoError(t, entity.UnscopedDb().Model(photo).UpdateColumn("photo_quality", -1).Error)
		t.Cleanup(func() { _ = entity.UnscopedDb().Model(photo).UpdateColumn("photo_quality", photo.PhotoQuality).Error })
		uid, archived := indexedPhoto(main)
		assert.Equal(t, photo.PhotoUID, uid)
		assert.False(t, archived)
	})
	t.Run("IncludeArchived", func(t *testing.T) {
		result := indexSidecar(t, "Erin", false, true)
		require.True(t, result.Success(), "%v", result.Err)
		assert.False(t, result.Archived())

		markers, err := entity.FindMarkers(primary.FileUID)
		require.NoError(t, err)
		assert.True(t, hasXmpMarkerName(markers, "Erin"), "regions imported when archived photos are included: %+v", markers)
	})
	t.Run("IncludeArchivedNormalRun", func(t *testing.T) {
		result := indexSidecar(t, "Jade", false, false)
		require.True(t, result.Success(), "%v", result.Err)
		require.True(t, result.Skipped())

		markers, err := entity.FindMarkers(primary.FileUID)
		require.NoError(t, err)
		assert.True(t, hasXmpMarkerName(markers, "Jade"), "regions imported when archived photos are included: %+v", markers)
	})
}

func TestIndexRelated_XmpFacesOtherArchived(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	c := newXmpIndexConfig(t, "index-related-xmp-other-archived")
	dir := filepath.Join(c.OriginalsPath(), "other")
	rawName := filepath.Join(dir, "face.dng")
	xmpName := filepath.Join(dir, "face.dng.xmp")
	otherName := filepath.Join(dir, "other.heic")

	raw, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng"))
	require.NoError(t, err)
	require.NoError(t, raw.Copy(rawName, false))
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", filepath.Join(dir, "face.jpg"), false))
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg.xmp", xmpName, false))
	require.NoError(t, fs.Copy(filepath.Join(c.SamplesPath(), "iphone_7.heic"), otherName, false))
	require.NoError(t, fs.Copy(filepath.Join(c.SamplesPath(), "beach_wood.jpg"), filepath.Join(dir, "other.jpg"), false))

	opt := IndexOptionsSingle(c)
	opt.Convert = false
	opt.DetectFaces = false
	opt.DetectNsfw = false
	opt.GenerateLabels = false
	opt.ImportFaceTags = true

	ind := NewIndex(c, NewConvert(c), NewFiles(), NewPhotos())

	main, err := NewMediaFile(rawName)
	require.NoError(t, err)
	related, err := main.RelatedFiles(false)
	require.NoError(t, err)
	result := IndexRelated(related, ind, opt)
	require.True(t, result.Success(), "RAW indexing failed: %v", result.Err)
	uid, archived := indexedPhoto(main)
	assert.Equal(t, result.PhotoUID, uid)
	assert.False(t, archived)

	// A file of another, archived photo is indexed in the same group as the sidecar; it is no preview image,
	// so the group is a sidecar-only update of the face photo.
	other, err := NewMediaFile(otherName)
	require.NoError(t, err)
	otherRelated, err := other.RelatedFiles(false)
	require.NoError(t, err)
	otherResult := IndexRelated(otherRelated, ind, opt)
	require.True(t, otherResult.Success(), "%v", otherResult.Err)
	require.NotEqual(t, result.PhotoUID, otherResult.PhotoUID)
	otherPhoto := entity.FindPhoto(entity.Photo{PhotoUID: otherResult.PhotoUID})
	require.NotNil(t, otherPhoto)
	require.NoError(t, otherPhoto.Archive())

	writeNamedXmp(t, xmpName, "Gina")
	stamp := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(xmpName, stamp, stamp))
	require.NoError(t, os.Chtimes(otherName, stamp, stamp))

	xmp, err := NewMediaFile(xmpName)
	require.NoError(t, err)
	other, err = NewMediaFile(otherName)
	require.NoError(t, err)

	o := opt
	o.SkipArchived = true
	o.Rescan = false
	res := IndexRelated(RelatedFiles{Main: main, Files: MediaFiles{xmp, other}}, ind, o)
	require.True(t, res.Success(), "%v", res.Err)
	require.True(t, res.Skipped(), "main file must be skipped")

	primary, err := entity.PrimaryFile(result.PhotoUID)
	require.NoError(t, err)
	markers, err := entity.FindMarkers(primary.FileUID)
	require.NoError(t, err)
	assert.True(t, hasXmpMarkerName(markers, "Gina"), "regions of a visible photo are imported: %+v", markers)

	// Regions are imported for the photo of the main file, even if a file of another photo is indexed first.
	require.NoError(t, otherPhoto.Restore())
	writeNamedXmp(t, xmpName, "Hana")
	stamp = stamp.Add(time.Minute)
	require.NoError(t, os.Chtimes(xmpName, stamp, stamp))
	require.NoError(t, os.Chtimes(otherName, stamp, stamp))

	xmp, err = NewMediaFile(xmpName)
	require.NoError(t, err)
	other, err = NewMediaFile(otherName)
	require.NoError(t, err)
	res = IndexRelated(RelatedFiles{Main: main, Files: MediaFiles{other, xmp}}, ind, o)
	require.True(t, res.Success(), "%v", res.Err)
	require.True(t, res.Skipped(), "main file must be skipped")

	markers, err = entity.FindMarkers(primary.FileUID)
	require.NoError(t, err)
	assert.True(t, hasXmpMarkerName(markers, "Hana"), "regions imported for the main photo: %+v", markers)
	otherPrimary, err := entity.PrimaryFile(otherResult.PhotoUID)
	require.NoError(t, err)
	otherMarkers, err := entity.FindMarkers(otherPrimary.FileUID)
	require.NoError(t, err)
	assert.False(t, hasXmpMarkerName(otherMarkers, "Hana"), "regions not imported for the other photo: %+v", otherMarkers)
}

func TestIndexedPhoto(t *testing.T) {
	t.Run("NotIndexed", func(t *testing.T) {
		m, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
		require.NoError(t, err)
		uid, archived := indexedPhoto(m)
		assert.Equal(t, "", uid)
		assert.False(t, archived)
	})
	t.Run("Nil", func(t *testing.T) {
		uid, archived := indexedPhoto(nil)
		assert.Equal(t, "", uid)
		assert.False(t, archived)
	})
}

// TestApplyDetectedFaces covers the deferred vision/metadata worker path: when
// XMP face-tag import is enabled it reconciles XMP regions onto the primary
// file's markers even without AI detection, and it stays a no-op when the
// toggle is off, the media file is missing, or no work is required.
func TestApplyDetectedFaces(t *testing.T) {
	c := config.TestConfig()
	t.Cleanup(func() { c.Options().XMPFaces = false })

	// hasXmpMarker reports whether a SrcXmp marker with the given name exists.
	hasXmpMarker := func(markers entity.Markers, name string) bool {
		for i := range markers {
			if markers[i].MarkerSrc == entity.SrcXmp && markers[i].MarkerName == name {
				return true
			}
		}
		return false
	}

	t.Run("ImportsWhenEnabledAndDetectionDeferred", func(t *testing.T) {
		c.Options().XMPFaces = true

		file := newXmpFile(t)
		m, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
		require.NoError(t, err)

		// No detected faces: the worker path must still import the XMP region.
		saved, count, err := ApplyDetectedFaces(m, file, nil)
		require.NoError(t, err)
		assert.True(t, saved, "XMP-only import must persist markers")
		assert.GreaterOrEqual(t, count, 1, "the imported face must be counted")

		markers, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		require.True(t, hasXmpMarker(markers, "Cara"), "sidecar region 'Cara' must import via ApplyDetectedFaces, got %+v", markers)
		for i := range markers {
			if markers[i].MarkerName == "Cara" {
				assert.NotEmpty(t, markers[i].SubjUID, "imported name must link to a Person")
				assert.Equal(t, entity.SrcXmp, markers[i].SubjSrc)
			}
		}
	})

	t.Run("SkipsWhenDisabled", func(t *testing.T) {
		c.Options().XMPFaces = false

		file := newXmpFile(t)
		m, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
		require.NoError(t, err)

		saved, count, err := ApplyDetectedFaces(m, file, nil)
		require.NoError(t, err)
		assert.False(t, saved, "no persistence when the toggle is off and no faces detected")
		assert.Equal(t, 0, count)

		markers, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		assert.Empty(t, markers, "no markers may be created when the toggle is off")
	})

	t.Run("SkipsWhenMediaFileNil", func(t *testing.T) {
		c.Options().XMPFaces = true

		file := newXmpFile(t)

		// A nil media file disables XMP import even when the toggle is on,
		// because there is nothing to read the embedded XMP or sidecar from.
		saved, _, err := ApplyDetectedFaces(nil, file, nil)
		require.NoError(t, err)
		assert.False(t, saved)

		markers, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		assert.Empty(t, markers)
	})

	t.Run("NilFile", func(t *testing.T) {
		_, _, err := ApplyDetectedFaces(nil, nil, nil)
		assert.Error(t, err, "a nil file must be rejected")
	})
}

// sampleDetectedFace returns a minimal AI-detected face with a single embedding.
func sampleDetectedFace() face.Face {
	return face.Face{
		Rows:       480,
		Cols:       720,
		Score:      45,
		Area:       face.NewArea("face", 250, 200, 10),
		Embeddings: face.Embeddings{{0.1, 0.2, 0.3}}.Normalize(),
	}
}

// TestApplyDetectedFaces_MalformedSidecarKeepsDetectedFaces verifies that a
// broken XMP sidecar does not discard AI-detected faces: its regions are skipped
// and the detected marker is still persisted.
func TestApplyDetectedFaces_MalformedSidecarKeepsDetectedFaces(t *testing.T) {
	c := newXmpIndexConfig(t, "apply-detected-malformed-xmp")
	c.Options().XMPFaces = true

	dir := filepath.Join(c.OriginalsPath(), "detected-malformed")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
	imageName := filepath.Join(dir, "photo.jpg")
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
	require.NoError(t, os.WriteFile(imageName+fs.ExtXMP, []byte("<broken"), fs.ModeFile)) //nolint:gosec // isolated test path

	m, err := NewMediaFile(imageName)
	require.NoError(t, err)

	file := newXmpFile(t)
	saved, count, err := ApplyDetectedFaces(m, file, face.Faces{sampleDetectedFace()})
	require.NoError(t, err, "a malformed sidecar must not abort saving detected faces")
	assert.True(t, saved, "detected faces must be persisted despite the XMP error")
	assert.GreaterOrEqual(t, count, 1)

	markers, err := entity.FindMarkers(file.FileUID)
	require.NoError(t, err)
	found := false
	for i := range markers {
		if markers[i].MarkerSrc == entity.SrcImage {
			found = true
		}
	}
	assert.True(t, found, "the detected face marker must be saved, got %+v", markers)
}

// TestIsXmpFaceSource covers the supported-still-image predicate.
func TestIsXmpFaceSource(t *testing.T) {
	c := config.TestConfig()
	jpg, err := NewMediaFile(c.SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg")
	require.NoError(t, err)
	assert.True(t, isXmpFaceSource(jpg), "a still JPEG is an XMP face source")
	video, err := NewMediaFile(c.SamplesPath() + "/gopher-video.mp4")
	require.NoError(t, err)
	assert.False(t, isXmpFaceSource(video), "a video is not an XMP face source")
	assert.False(t, isXmpFaceSource(nil), "a nil media file is not an XMP face source")
}

// TestIsFullNameSidecar covers full-name vs generic sidecar matching.
func TestIsFullNameSidecar(t *testing.T) {
	m, err := NewMediaFile(config.TestConfig().SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg")
	require.NoError(t, err)
	full := m.FileName() + fs.ExtXMP
	generic := strings.TrimSuffix(m.FileName(), filepath.Ext(m.FileName())) + fs.ExtXMP
	assert.True(t, isFullNameSidecar(full, m), "photo.jpg.xmp must match the full-name form")
	assert.False(t, isFullNameSidecar(generic, m), "photo.xmp must not match the full-name form")
	assert.False(t, isFullNameSidecar(full, nil), "a nil source never matches")
}

// TestFaceOptions covers the nil-source zero value and the MetaData mirror.
func TestFaceOptions(t *testing.T) {
	assert.Equal(t, meta.FaceOptions{}, faceOptions(nil), "a nil source yields zero options")
	m, err := NewMediaFile(config.TestConfig().SamplesPath() + "/iphone_7.heic")
	require.NoError(t, err)
	got := faceOptions(m)
	data := m.MetaData()
	assert.Equal(t, data.Width, got.Width)
	assert.Equal(t, data.Height, got.Height)
	assert.Equal(t, data.Orientation, got.Orientation)
}

// TestXmpFaceSources covers the logical still-image source set: a nil input and
// a video yield nil, a standalone image resolves to itself, and a preview also
// includes its distinct RAW original.
func TestXmpFaceSources(t *testing.T) {
	c := newXmpIndexConfig(t, "xmp-face-sources")

	t.Run("NilReturnsNil", func(t *testing.T) {
		assert.Nil(t, xmpFaceSources(nil), "a nil media file has no XMP face sources")
	})

	t.Run("VideoReturnsNil", func(t *testing.T) {
		video, err := NewMediaFile(filepath.Join(c.SamplesPath(), "gopher-video.mp4"))
		require.NoError(t, err)
		assert.Nil(t, xmpFaceSources(video), "a video is not an XMP face source")
	})

	t.Run("StandaloneImageResolvesToSelf", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "standalone")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		sources := xmpFaceSources(m)
		require.Len(t, sources, 1, "a standalone still image is its own only source")
		assert.Equal(t, m.FileName(), sources[0].FileName())
	})

	t.Run("PreviewIncludesLogicalRawSource", func(t *testing.T) {
		dir := "preview-raw"
		rawName := filepath.Join(c.OriginalsPath(), dir, "face.dng")
		previewName := filepath.Join(c.SidecarPath(), dir, "face.dng.jpg")

		raw, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)
		require.NoError(t, raw.Copy(rawName, false))
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", previewName, false))

		preview, err := NewMediaFile(previewName)
		require.NoError(t, err)
		sources := xmpFaceSources(preview)
		require.Len(t, sources, 2, "a preview and its distinct RAW original must both be returned")
		assert.Equal(t, preview.FileName(), sources[0].FileName())
		assert.True(t, sources[1].IsRaw(), "the second source must be the logical RAW original")
	})
}

// TestApplyXmpFaces covers the guard branches and the success path: a nil file
// is rejected, a nil media file or an empty file hash is a no-op, and a still
// image with a sidecar region imports and persists a named marker.
func TestApplyXmpFaces(t *testing.T) {
	c := newXmpIndexConfig(t, "apply-xmp-faces")

	t.Run("NilFile", func(t *testing.T) {
		saved, count, err := ApplyXmpFaces(nil, nil)
		assert.Error(t, err, "a nil file must be rejected")
		assert.False(t, saved)
		assert.Equal(t, 0, count)
	})

	t.Run("NilMediaFileNoOp", func(t *testing.T) {
		file := newXmpFile(t)
		saved, count, err := ApplyXmpFaces(nil, file)
		require.NoError(t, err, "a nil media file must be a no-op, not an error")
		assert.False(t, saved)
		assert.Equal(t, 0, count)
		markers, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		assert.Empty(t, markers, "a no-op must not create markers")
	})

	t.Run("EmptyFileHashNoOp", func(t *testing.T) {
		m, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
		require.NoError(t, err)
		saved, count, err := ApplyXmpFaces(m, &entity.File{})
		require.NoError(t, err, "an empty file hash must be a no-op, not an error")
		assert.False(t, saved)
		assert.Equal(t, 0, count)
	})

	t.Run("Success", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "apply-success")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg.xmp", imageName+fs.ExtXMP, false))

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		file := newXmpFile(t)

		saved, count, err := ApplyXmpFaces(m, file)
		require.NoError(t, err)
		assert.True(t, saved, "a sidecar region must persist a marker")
		assert.GreaterOrEqual(t, count, 1, "the imported face must be counted")

		markers, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		assert.True(t, hasXmpMarkerName(markers, "Cara"), "sidecar region 'Cara' must import, got %+v", markers)
	})
}

// TestCollectXmpFaces_UndeclaredRegions verifies that a sidecar which tracks no
// face regions is not read as an authoritative "this image has no faces".
func TestCollectXmpFaces_UndeclaredRegions(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-undeclared-xmp")
	if c.ExifToolBin() == "" {
		t.Skip("exiftool not configured")
	}

	t.Run("RatingOnlySidecarFallsBackToEmbedded", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "rating-only")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		require.NoError(t, fs.Copy("testdata/xmp-faces/embedded-mwg.jpg", imageName, false))

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		require.NoError(t, m.CreateExifToolJson(NewConvert(c)))
		require.NoError(t, os.WriteFile(imageName+fs.ExtXMP, []byte(ratingOnlyXmp), fs.ModeFile)) //nolint:gosec // isolated test path

		regions, err := collectXmpFaces(m)
		require.NoError(t, err)
		assert.True(t, regions.Declared, "the embedded packet declares the regions")
		require.Len(t, regions.Faces, 1, "a region-less sidecar must not suppress the embedded regions")
		assert.Equal(t, "Alice", regions.Faces[0].Name)
	})
	t.Run("EmptyRegionListStaysAuthoritative", func(t *testing.T) {
		dir := filepath.Join(c.OriginalsPath(), "empty-list")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		imageName := filepath.Join(dir, "photo.jpg")
		require.NoError(t, fs.Copy("testdata/xmp-faces/embedded-mwg.jpg", imageName, false))

		m, err := NewMediaFile(imageName)
		require.NoError(t, err)
		require.NoError(t, m.CreateExifToolJson(NewConvert(c)))
		require.NoError(t, os.WriteFile(imageName+fs.ExtXMP, []byte(emptyRegionListXmp), fs.ModeFile)) //nolint:gosec // isolated test path

		regions, err := collectXmpFaces(m)
		require.NoError(t, err)
		assert.True(t, regions.Declared, "an empty region container still declares the region set")
		assert.Empty(t, regions.Faces, "an emptied region list must win over the embedded packet")
	})
}

// TestApplyXmpFaces_RegionlessSidecarKeepsMarkers verifies that an ordinary
// rating-only sidecar never deletes previously imported face markers.
func TestApplyXmpFaces_RegionlessSidecarKeepsMarkers(t *testing.T) {
	c := newXmpIndexConfig(t, "regionless-keeps-markers")
	dir := filepath.Join(c.OriginalsPath(), "regionless-keep")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
	imageName := filepath.Join(dir, "photo.jpg")
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg", imageName, false))
	require.NoError(t, os.WriteFile(imageName+fs.ExtXMP, []byte(ratingOnlyXmp), fs.ModeFile)) //nolint:gosec // isolated test path

	m, err := NewMediaFile(imageName)
	require.NoError(t, err)
	file := newXmpFile(t)
	existing := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Cara", false)

	saved, _, err := ApplyXmpFaces(m, file)
	require.NoError(t, err)
	assert.False(t, saved, "a region-less sidecar has nothing to reconcile")
	assert.NotNil(t, entity.FindMarker(existing.MarkerUID), "a region-less sidecar must not delete imported markers")
}

// TestReconcileXmpFaces_UndeclaredSkipsSweep verifies the delete-sweep gate.
func TestReconcileXmpFaces_UndeclaredSkipsSweep(t *testing.T) {
	config.TestConfig()

	t.Run("UndeclaredKeepsUnmatched", func(t *testing.T) {
		file := newXmpFile(t)
		stale := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Keep", false)
		changed, err := reconcileXmpFaces(meta.FaceRegions{}, file, file.Markers())
		require.NoError(t, err)
		assert.Zero(t, changed, "an undeclared set must not report deletions")
		assert.NotNil(t, entity.FindMarker(stale.MarkerUID), "an undeclared set must not delete unmatched markers")
	})
	t.Run("DeclaredEmptyDeletesUnmatched", func(t *testing.T) {
		file := newXmpFile(t)
		stale := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Drop", false)
		changed, err := reconcileXmpFaces(meta.FaceRegions{Declared: true}, file, file.Markers())
		require.NoError(t, err)
		assert.Equal(t, 1, changed, "a declared empty set must delete the stale marker")
		assert.Nil(t, entity.FindMarker(stale.MarkerUID), "a declared empty set must delete unmatched markers")
	})
}

// TestApplyXmpFaceRegions verifies the collect-free apply entry point.
func TestApplyXmpFaceRegions(t *testing.T) {
	config.TestConfig()

	t.Run("NilFile", func(t *testing.T) {
		saved, count, err := applyXmpFaceRegions(meta.FaceRegions{Declared: true}, nil)
		require.Error(t, err)
		assert.False(t, saved)
		assert.Equal(t, 0, count)
	})
	t.Run("EmptyFileHashNoOp", func(t *testing.T) {
		saved, count, err := applyXmpFaceRegions(meta.FaceRegions{Declared: true}, &entity.File{})
		require.NoError(t, err)
		assert.False(t, saved)
		assert.Equal(t, 0, count)
	})
	t.Run("Success", func(t *testing.T) {
		file := newXmpFile(t)
		regions := meta.FaceRegions{Faces: []meta.Face{region("Nina", xmpArea)}, Declared: true}
		saved, count, err := applyXmpFaceRegions(regions, file)
		require.NoError(t, err)
		assert.True(t, saved)
		assert.GreaterOrEqual(t, count, 1)
		markers, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		assert.True(t, hasXmpMarkerName(markers, "Nina"), "the region must import, got %+v", markers)
	})
}

// TestApplyXmpFaceRegions_RegionLimit verifies that a sidecar with more region items than
// the reader accepts is not treated as complete, so unmatched markers are kept.
func TestApplyXmpFaceRegions_RegionLimit(t *testing.T) {
	config.TestConfig()

	// regionLimit is the number of region items read per dialect.
	const regionLimit = 1000

	// sidecar writes an XMP sidecar with n identical MWG regions at xmpArea and parses it.
	sidecar := func(t *testing.T, n int) meta.FaceRegions {
		item := fmt.Sprintf(`<rdf:li><mwg-rs:Area stArea:x="%.6f" stArea:y="%.6f" stArea:w="%.6f" stArea:h="%.6f"/></rdf:li>`,
			xmpArea.X+xmpArea.W/2, xmpArea.Y+xmpArea.H/2, xmpArea.W, xmpArea.H)
		body := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
			`<rdf:Description xmlns:mwg-rs="http://www.metadataworkinggroup.com/schemas/regions/" xmlns:stArea="http://ns.adobe.com/xmp/sType/Area#">` +
			`<mwg-rs:Regions><mwg-rs:RegionList><rdf:Bag>` + strings.Repeat(item, n) + `</rdf:Bag></mwg-rs:RegionList></mwg-rs:Regions>` +
			`</rdf:Description></rdf:RDF></x:xmpmeta>`
		fileName := filepath.Join(t.TempDir(), "regions.xmp")
		require.NoError(t, os.WriteFile(fileName, []byte(body), fs.ModeFile))
		data, err := meta.XMP(fileName)
		require.NoError(t, err)
		return meta.FaceRegions{Faces: data.Faces, Declared: data.FacesDeclared, Partial: data.FacesPartial}
	}

	t.Run("AtLimitDeletesUnmatched", func(t *testing.T) {
		regions := sidecar(t, regionLimit)
		require.False(t, regions.Partial)
		require.Len(t, regions.Faces, 1)
		file := newXmpFile(t)
		stale := addXmpMarker(t, file, xmpFarArea, entity.SrcXmp, entity.SrcXmp, "", "Drop", false)
		_, _, err := applyXmpFaceRegions(regions, file)
		require.NoError(t, err)
		assert.Nil(t, entity.FindMarker(stale.MarkerUID), "a complete set must delete unmatched markers")
	})
	t.Run("AboveLimitKeepsUnmatched", func(t *testing.T) {
		regions := sidecar(t, regionLimit+1)
		require.True(t, regions.Partial)
		require.Len(t, regions.Faces, 1)
		file := newXmpFile(t)
		stale := addXmpMarker(t, file, xmpFarArea, entity.SrcXmp, entity.SrcXmp, "", "Keep", false)
		saved, _, err := applyXmpFaceRegions(regions, file)
		require.NoError(t, err)
		assert.True(t, saved)
		assert.NotNil(t, entity.FindMarker(stale.MarkerUID), "a set above the limit must not delete unmatched markers")
		markers, err := entity.FindMarkers(file.FileUID)
		require.NoError(t, err)
		assert.Len(t, markers, 2, "the region read must still import")
	})
}

// TestCollectXmpFaces_EmbeddedRegionLimit verifies that the embedded regions of a file are limited
// like those of a sidecar, that a cut set is not complete, and that one line is logged for it.
func TestCollectXmpFaces_EmbeddedRegionLimit(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-embedded-limit")
	dir := filepath.Join(c.OriginalsPath(), "embedded-limit")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))

	// collect returns the regions of a copy of sample with n distinct face regions, followed
	// by the given number of pet regions, in its ExifTool metadata.
	collect := func(t *testing.T, sample string, n, pets int) meta.FaceRegions {
		var xs, ys, ws, types []string
		for i := 0; i < n+pets; i++ {
			xs = append(xs, fmt.Sprintf("%.4f", 0.02+float64(i%40)*0.024))
			ys = append(ys, fmt.Sprintf("%.4f", 0.02+float64(i/40)*0.024))
			ws = append(ws, "0.01")
			if i < n {
				types = append(types, `"Face"`)
			} else {
				types = append(types, `"Pet"`)
			}
		}
		fileName := filepath.Join(dir, filepath.Base(sample))
		require.NoError(t, fs.Copy(sample, fileName, false))
		m, err := NewMediaFile(fileName)
		require.NoError(t, err)
		jsonName, err := m.ExifToolJsonName()
		require.NoError(t, err)
		body := `[{"ExifToolVersion":13,"RegionType":[` + strings.Join(types, ",") + `],"RegionAreaX":[` + strings.Join(xs, ",") + `],"RegionAreaY":[` + strings.Join(ys, ",") +
			`],"RegionAreaW":[` + strings.Join(ws, ",") + `],"RegionAreaH":[` + strings.Join(ws, ",") + `]}]`
		require.NoError(t, os.WriteFile(jsonName, []byte(body), fs.ModeFile))
		regions, err := collectXmpFaces(m)
		require.NoError(t, err)
		return regions
	}

	t.Run("AtLimit", func(t *testing.T) {
		hook := captureLog(t)
		regions := collect(t, "testdata/2015-02-04.jpg", meta.MaxFaceRegions, 0)
		assert.Len(t, regions.Faces, meta.MaxFaceRegions)
		assert.True(t, regions.Declared)
		assert.False(t, regions.Partial)
		assert.Empty(t, faceLimitLines(hook))
	})
	t.Run("ExceedsLimit", func(t *testing.T) {
		hook := captureLog(t)
		regions := collect(t, "testdata/apple-test-2.jpg", meta.MaxFaceRegions+1, 0)
		assert.Len(t, regions.Faces, meta.MaxFaceRegions)
		assert.True(t, regions.Declared)
		assert.True(t, regions.Partial, "a cut set must not delete unmatched markers")
		assert.Equal(t, []string{"faces: kept 1000 of 1001 regions in apple-test-2.jpg"}, faceLimitLines(hook))
	})
	t.Run("OtherTypesCounted", func(t *testing.T) {
		hook := captureLog(t)
		regions := collect(t, "testdata/flash.jpg", meta.MaxFaceRegions+1, 2)
		assert.Len(t, regions.Faces, meta.MaxFaceRegions)
		assert.True(t, regions.Partial)
		assert.Equal(t, []string{"faces: kept 1000 of 1003 regions in flash.jpg"}, faceLimitLines(hook))
	})
	t.Run("OtherTypesBelowLimit", func(t *testing.T) {
		hook := captureLog(t)
		regions := collect(t, "testdata/2015-02-04(1).jpg", 3, meta.MaxFaceRegions)
		assert.Len(t, regions.Faces, 3)
		assert.False(t, regions.Partial)
		assert.Empty(t, faceLimitLines(hook), "regions of other types are not left out by the limit")
	})
}

// TestCollectXmpFaces_EmbeddedRegionLimitAcrossSources verifies that the logged total sums the
// regions declared by the preview and its source.
func TestCollectXmpFaces_EmbeddedRegionLimitAcrossSources(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-embedded-sources")
	dir := filepath.Join(c.OriginalsPath(), "embedded-sources")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))

	// writeRegions writes an ExifTool cache with the first n grid regions for the media file.
	writeRegions := func(t *testing.T, m *MediaFile, n int) {
		var xs, ys, ws []string
		for i := 0; i < n; i++ {
			xs = append(xs, fmt.Sprintf("%.4f", 0.02+float64(i%40)*0.024))
			ys = append(ys, fmt.Sprintf("%.4f", 0.02+float64(i/40)*0.024))
			ws = append(ws, "0.01")
		}
		jsonName, err := m.ExifToolJsonName()
		require.NoError(t, err)
		body := `[{"ExifToolVersion":13,"RegionAreaX":[` + strings.Join(xs, ",") + `],"RegionAreaY":[` + strings.Join(ys, ",") +
			`],"RegionAreaW":[` + strings.Join(ws, ",") + `],"RegionAreaH":[` + strings.Join(ws, ",") + `]}]`
		require.NoError(t, os.WriteFile(jsonName, []byte(body), fs.ModeFile))
	}

	previewName := filepath.Join(dir, "photo.jpg")
	sourceName := filepath.Join(dir, "photo.heic")
	require.NoError(t, fs.Copy("testdata/flash.jpg", previewName, false))
	require.NoError(t, fs.Copy(filepath.Join(c.SamplesPath(), "iphone_7.heic"), sourceName, false))
	preview, err := NewMediaFile(previewName)
	require.NoError(t, err)
	source, err := NewMediaFile(sourceName)
	require.NoError(t, err)
	require.Len(t, xmpFaceSources(preview), 2)
	writeRegions(t, preview, 600)
	writeRegions(t, source, 1100)

	hook := captureLog(t)
	regions, err := collectXmpFaces(preview)
	require.NoError(t, err)
	assert.Len(t, regions.Faces, meta.MaxFaceRegions)
	assert.True(t, regions.Partial)
	assert.Equal(t, []string{"faces: kept 1000 of 1700 regions in photo.jpg"}, faceLimitLines(hook))
}

// TestCollectXmpFaces_UnsupportedEncoding verifies that a sidecar declaring an encoding other
// than UTF-8 or US-ASCII yields an undeclared, partial set without an error or a warning.
func TestCollectXmpFaces_UnsupportedEncoding(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-unsupported-encoding")
	dir := filepath.Join(c.OriginalsPath(), "unsupported-encoding")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
	fileName := filepath.Join(dir, "photo.jpg")
	require.NoError(t, fs.Copy("testdata/flash.jpg", fileName, false))

	xmpData, err := os.ReadFile("testdata/xmp-faces/sidecar.jpg.xmp") //nolint:gosec // test fixture
	require.NoError(t, err)
	sidecar := `<?xml version="1.0" encoding="ISO-8859-1"?>` + "\n" + string(xmpData)
	require.NoError(t, os.WriteFile(fileName+".xmp", []byte(sidecar), fs.ModeFile)) //nolint:gosec // isolated test path

	m, err := NewMediaFile(fileName)
	require.NoError(t, err)
	hook := captureLog(t)
	regions, err := collectXmpFaces(m)
	require.NoError(t, err)
	assert.Empty(t, regions.Faces)
	assert.False(t, regions.Declared)
	assert.True(t, regions.Partial)
	assert.Empty(t, loggedMessages(hook, logrus.WarnLevel))
	assert.Contains(t, loggedMessages(hook, logrus.DebugLevel), "faces: metadata: unsupported encoding ISO-8859-1 in photo.jpg.xmp (xmp)")
}

// TestCollectXmpFaces_SidecarRegionLimit verifies that one line is logged when a
// sidecar declares more regions than are read, and none at the limit.
func TestCollectXmpFaces_SidecarRegionLimit(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-sidecar-limit")
	dir := filepath.Join(c.OriginalsPath(), "sidecar-limit")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))

	// collect returns the regions of a copy of sample whose sidecar declares n identical MWG regions.
	collect := func(t *testing.T, sample string, n int) meta.FaceRegions {
		fileName := filepath.Join(dir, filepath.Base(sample))
		require.NoError(t, fs.Copy(sample, fileName, false))
		item := fmt.Sprintf(`<rdf:li><mwg-rs:Area stArea:x="%.6f" stArea:y="%.6f" stArea:w="%.6f" stArea:h="%.6f"/></rdf:li>`,
			xmpArea.X+xmpArea.W/2, xmpArea.Y+xmpArea.H/2, xmpArea.W, xmpArea.H)
		body := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
			`<rdf:Description xmlns:mwg-rs="http://www.metadataworkinggroup.com/schemas/regions/" xmlns:stArea="http://ns.adobe.com/xmp/sType/Area#">` +
			`<mwg-rs:Regions><mwg-rs:RegionList><rdf:Bag>` + strings.Repeat(item, n) + `</rdf:Bag></mwg-rs:RegionList></mwg-rs:Regions>` +
			`</rdf:Description></rdf:RDF></x:xmpmeta>`
		require.NoError(t, os.WriteFile(fileName+".xmp", []byte(body), fs.ModeFile)) //nolint:gosec // isolated test path
		m, err := NewMediaFile(fileName)
		require.NoError(t, err)
		regions, err := collectXmpFaces(m)
		require.NoError(t, err)
		return regions
	}

	t.Run("AtLimit", func(t *testing.T) {
		hook := captureLog(t)
		regions := collect(t, "testdata/2015-02-04.jpg", meta.MaxFaceRegions)
		assert.Len(t, regions.Faces, 1)
		assert.False(t, regions.Partial)
		assert.Empty(t, faceLimitLines(hook))
	})
	t.Run("ExceedsLimit", func(t *testing.T) {
		hook := captureLog(t)
		regions := collect(t, "testdata/apple-test-2.jpg", meta.MaxFaceRegions+1)
		assert.Len(t, regions.Faces, 1)
		assert.True(t, regions.Partial)
		assert.Equal(t, []string{"faces: kept 1 of 1001 regions in apple-test-2.jpg.xmp"}, faceLimitLines(hook))
	})
	t.Run("ReadWithoutLog", func(t *testing.T) {
		collect(t, "testdata/flash.jpg", meta.MaxFaceRegions+1)
		hook := captureLog(t)
		m, err := NewMediaFile(filepath.Join(dir, "flash.jpg"))
		require.NoError(t, err)
		regions, err := readXmpFaces(m, false)
		require.NoError(t, err)
		assert.Len(t, regions.Faces, 1)
		assert.True(t, regions.Partial)
		marker := entity.Markers{{MarkerUID: "m1", X: xmpArea.X, Y: xmpArea.Y, W: xmpArea.W, H: xmpArea.H}}
		assert.Equal(t, map[string]bool{"m1": true}, xmpAnchoredMarkers(m, marker, true))
		assert.Empty(t, faceLimitLines(hook), "the import that follows in the same pass logs the limit")
	})
}

// faceLimitLines returns the messages of the recorded info lines about kept face regions.
func faceLimitLines(hook *test.Hook) (lines []string) {
	for _, entry := range hook.AllEntries() {
		if entry.Level == logrus.InfoLevel && strings.HasPrefix(entry.Message, "faces: kept ") {
			lines = append(lines, entry.Message)
		}
	}
	return lines
}

// distinctXmpFaces returns n faces that do not overlap, so deduplication keeps all of them.
func distinctXmpFaces(n int) []meta.Face {
	faces := make([]meta.Face, n)
	for i := range faces {
		faces[i] = meta.Face{X: 0.02 + float32(i%40)*0.024, Y: 0.02 + float32(i/40)*0.024, W: 0.01, H: 0.01}
	}
	return faces
}

// TestLimitXmpFaces verifies the deduplicated, limited faces and the single info line when regions are left out.
func TestLimitXmpFaces(t *testing.T) {
	t.Run("BelowLimit", func(t *testing.T) {
		hook := captureLog(t)
		faces, cut := limitXmpFaces(distinctXmpFaces(3), 3, false, "photo.jpg", true)
		assert.Len(t, faces, 3)
		assert.False(t, cut)
		assert.Empty(t, faceLimitLines(hook))
	})
	t.Run("AtLimit", func(t *testing.T) {
		hook := captureLog(t)
		faces, cut := limitXmpFaces(distinctXmpFaces(meta.MaxFaceRegions), meta.MaxFaceRegions, false, "photo.jpg", true)
		assert.Len(t, faces, meta.MaxFaceRegions)
		assert.False(t, cut)
		assert.Empty(t, faceLimitLines(hook))
	})
	t.Run("ExceedsLimit", func(t *testing.T) {
		hook := captureLog(t)
		faces, cut := limitXmpFaces(distinctXmpFaces(meta.MaxFaceRegions+1), meta.MaxFaceRegions+1, false, "/originals/2024/photo.jpg", true)
		assert.Len(t, faces, meta.MaxFaceRegions)
		assert.True(t, cut)
		assert.Equal(t, []string{"faces: kept 1000 of 1001 regions in photo.jpg"}, faceLimitLines(hook))
	})
	t.Run("LimitedByReader", func(t *testing.T) {
		hook := captureLog(t)
		faces, cut := limitXmpFaces(distinctXmpFaces(1), 1234, true, "photo.jpg.xmp", true)
		assert.Len(t, faces, 1)
		assert.False(t, cut, "the reader reports its own limit")
		assert.Equal(t, []string{"faces: kept 1 of 1234 regions in photo.jpg.xmp"}, faceLimitLines(hook))
	})
	t.Run("DuplicatesNotLogged", func(t *testing.T) {
		hook := captureLog(t)
		faces, cut := limitXmpFaces(append(distinctXmpFaces(1), distinctXmpFaces(1)[0]), 2, false, "photo.jpg", true)
		assert.Len(t, faces, 1)
		assert.False(t, cut)
		assert.Empty(t, faceLimitLines(hook))
	})
	t.Run("TotalAtLeastKept", func(t *testing.T) {
		hook := captureLog(t)
		_, cut := limitXmpFaces(distinctXmpFaces(meta.MaxFaceRegions+5), 0, false, "photo.jpg", true)
		assert.True(t, cut)
		assert.Equal(t, []string{"faces: kept 1000 of 1005 regions in photo.jpg"}, faceLimitLines(hook))
	})
	t.Run("WithoutLog", func(t *testing.T) {
		hook := captureLog(t)
		faces, cut := limitXmpFaces(distinctXmpFaces(meta.MaxFaceRegions+1), 1234, true, "photo.jpg", false)
		assert.Len(t, faces, meta.MaxFaceRegions)
		assert.True(t, cut)
		assert.Empty(t, faceLimitLines(hook))
	})
	t.Run("FileNameSanitized", func(t *testing.T) {
		hook := captureLog(t)
		name := "photo\x1b[31m.jpg"
		limitXmpFaces(distinctXmpFaces(1), 2000, true, filepath.Join("/originals", name), true)
		lines := faceLimitLines(hook)
		assert.Equal(t, []string{"faces: kept 1 of 2000 regions in " + clean.Log(name)}, lines)
		if assert.Len(t, lines, 1) {
			assert.NotContains(t, lines[0], "\x1b")
		}
	})
}

// TestCollectXmpFaces_UnreadableSourceSkipped verifies that a related source
// whose metadata cannot be parsed does not discard the primary file's own
// regions, and that the resulting set is not treated as authoritative.
func TestCollectXmpFaces_UnreadableSourceSkipped(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-unreadable-source")
	if c.ExifToolBin() == "" {
		t.Skip("exiftool not configured")
	}

	dir := filepath.Join(c.OriginalsPath(), "unreadable-source")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
	imageName := filepath.Join(dir, "photo.jpg")
	rawName := filepath.Join(dir, "photo.cr2")
	require.NoError(t, fs.Copy("testdata/xmp-faces/embedded-mwg.jpg", imageName, false))
	require.NoError(t, os.WriteFile(rawName, []byte("not a raw image"), fs.ModeFile)) //nolint:gosec // isolated test path

	m, err := NewMediaFile(imageName)
	require.NoError(t, err)
	require.NoError(t, m.CreateExifToolJson(NewConvert(c)))

	// Seeding pins the source list to exactly these two files, so the test does
	// not depend on how RelatedFiles happens to resolve the group.
	raw, err := NewMediaFile(rawName)
	require.NoError(t, err)
	require.True(t, isXmpFaceSource(raw), "the unreadable sibling must qualify as a source")
	m.SetRelatedMain(raw)

	regions, err := collectXmpFaces(m)
	require.NoError(t, err, "an unreadable source must not fail the import")
	require.Len(t, regions.Faces, 1, "the primary file's own regions must survive")
	assert.Equal(t, "Alice", regions.Faces[0].Name)
	assert.True(t, regions.Declared)
	assert.True(t, regions.Partial, "an unread source must suppress the delete sweep")
}

// TestCollectXmpFaces_UnreadablePreviewStaysAuthoritative verifies that only the
// logical source can make a region set partial: a generated preview holds no
// regions the source lacks, so failing to read it must not block the sweep.
func TestCollectXmpFaces_UnreadablePreviewStaysAuthoritative(t *testing.T) {
	c := newXmpIndexConfig(t, "collect-unreadable-preview")
	if c.ExifToolBin() == "" {
		t.Skip("exiftool not configured")
	}

	dir := filepath.Join(c.OriginalsPath(), "unreadable-preview")
	require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
	previewName := filepath.Join(dir, "photo.jpg")
	sourceName := filepath.Join(dir, "source.jpg")
	require.NoError(t, os.WriteFile(previewName, []byte("not an image"), fs.ModeFile)) //nolint:gosec // isolated test path
	require.NoError(t, fs.Copy("testdata/xmp-faces/embedded-mwg.jpg", sourceName, false))

	source, err := NewMediaFile(sourceName)
	require.NoError(t, err)
	require.NoError(t, source.CreateExifToolJson(NewConvert(c)))

	m, err := NewMediaFile(previewName)
	require.NoError(t, err)
	require.NotNil(t, m.MetaData().Error, "the preview must be unreadable for this test to mean anything")
	m.SetRelatedMain(source)

	regions, err := collectXmpFaces(m)
	require.NoError(t, err, "an unreadable preview must not fail the import")
	require.Len(t, regions.Faces, 1, "the logical source's regions must be collected")
	assert.Equal(t, "Alice", regions.Faces[0].Name)
	assert.True(t, regions.Declared)
	assert.False(t, regions.Partial, "an unread preview must not suppress the delete sweep")
}

// TestRestoreMarkerName verifies that dropping an obsolete XMP name restores the
// marker's clustered name when one exists and flags it for review otherwise.
func TestRestoreMarkerName(t *testing.T) {
	config.TestConfig()

	t.Run("NilMarker", func(t *testing.T) {
		changed, err := restoreMarkerName(nil)
		require.NoError(t, err)
		assert.False(t, changed)
	})
	t.Run("NonXmpSubjSrcNoOp", func(t *testing.T) {
		file := newXmpFile(t)
		m := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcManual, "", "Manual Name", false)
		changed, err := restoreMarkerName(m)
		require.NoError(t, err)
		assert.False(t, changed, "a manually assigned name must not be restored away")
		assert.Equal(t, "Manual Name", m.MarkerName)
	})
	t.Run("ClearsWithoutClusteredFace", func(t *testing.T) {
		file := newXmpFile(t)
		m := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Gone", false)
		changed, err := restoreMarkerName(m)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Empty(t, m.MarkerName)
		assert.Empty(t, m.SubjUID)
		assert.Empty(t, m.SubjSrc)
		assert.True(t, m.MarkerReview, "an unnamed marker must be flagged for review")

		saved := entity.FindMarker(m.MarkerUID)
		require.NotNil(t, saved)
		assert.Empty(t, saved.MarkerName, "the cleared name must be persisted")
	})
	t.Run("RestoresClusteredName", func(t *testing.T) {
		autoPerson := newXmpSubject(t, "ClusteredCara", entity.SrcAuto)
		cluster := &entity.Face{
			ID:            "XMPRESTORE00000000000000000000000000000001",
			FaceSrc:       entity.SrcAuto,
			SubjUID:       autoPerson.SubjUID,
			EmbeddingJSON: (face.Embeddings{face.NullEmbedding}).JSON(),
			Samples:       2,
		}
		require.NoError(t, entity.Db().Create(cluster).Error)

		file := newXmpFile(t)
		m := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "XmpName", false)
		m.FaceID = cluster.ID
		require.NoError(t, m.Updates(entity.Values{"face_id": m.FaceID}))

		changed, err := restoreMarkerName(m)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, "ClusteredCara", m.MarkerName)
		assert.Equal(t, autoPerson.SubjUID, m.SubjUID)
		assert.Equal(t, entity.SrcAuto, m.SubjSrc)
		assert.False(t, m.MarkerReview, "a restored clustered name needs no review")
	})
	t.Run("Idempotent", func(t *testing.T) {
		// The second call is short-circuited by the SubjSrc guard: a restore
		// always clears SubjSrc away from SrcXmp, so a restored marker is never
		// a candidate again.
		file := newXmpFile(t)
		m := addXmpMarker(t, file, xmpArea, entity.SrcXmp, entity.SrcXmp, "", "Gone", false)
		first, err := restoreMarkerName(m)
		require.NoError(t, err)
		require.True(t, first)
		second, err := restoreMarkerName(m)
		require.NoError(t, err)
		assert.False(t, second, "restoring an already restored marker must report no change")
	})
}

// TestApplyXmpName pins which person an imported name links to and that a renamed marker without a
// cluster is matched again.
func TestApplyXmpName(t *testing.T) {
	config.TestConfig()

	t.Run("DeletedPerson", func(t *testing.T) {
		file := newXmpFile(t)
		gone := newXmpSubject(t, "Xmp Apply Gone", entity.SrcManual)
		require.NoError(t, gone.Delete())
		require.True(t, entity.FindSubject(gone.SubjUID).Deleted())

		m := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcAuto, "", "", false)

		changed, err := applyXmpName(m, "Xmp Apply Gone")
		require.NoError(t, err)
		assert.True(t, changed)
		require.NotEmpty(t, m.SubjUID)

		linked := entity.FindSubject(m.SubjUID)
		require.NotNil(t, linked)
		assert.False(t, linked.Deleted(), "the marker is not linked to a deleted person")
		assert.Equal(t, m.SubjUID, entity.FindMarker(m.MarkerUID).SubjUID)
	})
	t.Run("DeletedPersonLinked", func(t *testing.T) {
		file := newXmpFile(t)
		gone := newXmpSubject(t, "Xmp Apply Same", entity.SrcManual)
		m := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, gone.SubjUID, "Xmp Apply Same", false)
		require.NoError(t, gone.Delete())

		_, err := applyXmpName(m, "Xmp Apply Same")
		require.NoError(t, err)
		assert.Equal(t, gone.SubjUID, m.SubjUID)
		assert.False(t, entity.FindSubject(gone.SubjUID).Deleted(), "the person is restored, as for a name typed by hand")
	})
	t.Run("DeletedPersonCaseVariant", func(t *testing.T) {
		file := newXmpFile(t)
		gone := newXmpSubject(t, "Xmp Apply Case", entity.SrcManual)
		require.NoError(t, gone.Delete())
		m := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcAuto, "", "", false)

		_, err := applyXmpName(m, "xmp apply case")
		require.NoError(t, err)
		assert.Equal(t, gone.SubjUID, m.SubjUID)
		assert.Equal(t, "Xmp Apply Case", m.MarkerName, "the canonical name is adopted")
		assert.False(t, entity.FindSubject(gone.SubjUID).Deleted())

		changed, err := applyXmpName(entity.FindMarker(m.MarkerUID), "xmp apply case")
		require.NoError(t, err)
		assert.False(t, changed, "a re-index with the same sidecar changes nothing")
	})
	t.Run("PrivatePersonStaysWithheld", func(t *testing.T) {
		file := newXmpFile(t)
		priv := newXmpSubject(t, "Xmp Apply Private", entity.SrcManual)
		require.NoError(t, priv.Updates(entity.Values{"SubjPrivate": true}))
		require.NoError(t, entity.FindSubject(priv.SubjUID).Delete())
		m := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcAuto, "", "", false)

		_, err := applyXmpName(m, "Xmp Apply Private")
		require.NoError(t, err)

		restored := entity.FindSubject(m.SubjUID)
		require.NotNil(t, restored)
		assert.Equal(t, priv.SubjUID, restored.SubjUID)
		assert.True(t, restored.SubjPrivate, "the private flag is kept")

		withheld, err := entity.FindWithheldPeople()
		require.NoError(t, err)
		assert.True(t, withheld.Withholds(restored.SubjUID, ""))
	})
	t.Run("RenamedWithoutCluster", func(t *testing.T) {
		file := newXmpFile(t)
		m := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, "", "Xmp Apply Old", false)
		require.NoError(t, entity.UnscopedDb().Model(m).UpdateColumn("matched_at", entity.Now()).Error)
		m = entity.FindMarker(m.MarkerUID)
		require.NotNil(t, m.MatchedAt)
		require.Empty(t, m.FaceID)

		changed, err := applyXmpName(m, "Xmp Apply New")
		require.NoError(t, err)
		assert.True(t, changed)

		stored := entity.FindMarker(m.MarkerUID)
		require.NotNil(t, stored)
		assert.Equal(t, "Xmp Apply New", stored.MarkerName)
		assert.Nil(t, stored.MatchedAt, "matched again on the next run")
	})
	t.Run("RenamedInCluster", func(t *testing.T) {
		file := newXmpFile(t)
		m := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, "", "Xmp Apply Kept", false)
		require.NoError(t, entity.UnscopedDb().Model(m).UpdateColumns(entity.Values{"matched_at": entity.Now(), "face_id": "XMPAPPLYCLUSTER"}).Error)
		m = entity.FindMarker(m.MarkerUID)
		require.NotNil(t, m.MatchedAt)

		_, err := applyXmpName(m, "Xmp Apply Renamed")
		require.NoError(t, err)
		assert.NotNil(t, entity.FindMarker(m.MarkerUID).MatchedAt, "a marker in a cluster keeps its stamp")
	})
	t.Run("ClearedMeanwhile", func(t *testing.T) {
		file := newXmpFile(t)
		m := addXmpMarker(t, file, xmpArea, entity.SrcImage, entity.SrcXmp, "", "Xmp Apply Before", false)
		require.NoError(t, entity.UnscopedDb().Model(m).UpdateColumns(entity.Values{"matched_at": entity.Now(), "face_id": "XMPAPPLYCLUSTER"}).Error)
		m = entity.FindMarker(m.MarkerUID)

		// Another process detaches the marker after it was loaded.
		require.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("marker_uid = ?", m.MarkerUID).
			UpdateColumns(entity.Values{"matched_at": nil, "face_id": ""}).Error)
		require.NotNil(t, m.MatchedAt, "the loaded copy keeps its stamp")

		_, err := applyXmpName(m, "Xmp Apply After")
		require.NoError(t, err)
		assert.Nil(t, entity.FindMarker(m.MarkerUID).MatchedAt, "a stamp loaded earlier is not written back")
	})
}
