package photoprism

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

type migrationTestEmbedder struct {
	name    string
	dims    int
	aligned bool
}

// ModelName returns the configured test model name.
func (e *migrationTestEmbedder) ModelName() face.ModelName { return e.name }

// Dims returns the configured test embedding length.
func (e *migrationTestEmbedder) Dims() int { return e.dims }

// CropSize returns the configured test crop size.
func (e *migrationTestEmbedder) CropSize() (int, int) { return 16, 16 }

// Aligned reports whether the test embedder requires landmark alignment.
func (e *migrationTestEmbedder) Aligned() bool { return e.aligned }

// Run returns a deterministic test embedding. It has a magnitude, because a vector without one is
// not a face and is refused where embeddings are written.
func (e *migrationTestEmbedder) Run(image.Image) face.Embeddings {
	result := make(face.Embedding, e.dims)

	if e.dims > 0 {
		result[0] = 1
	}

	return face.Embeddings{result}
}

// Close releases the test embedder.
func (e *migrationTestEmbedder) Close() error { return nil }

// TestFacesMigrateIncompleteError_Error pins that the message names what was actually lost. A
// marker an earlier detector placed and this one cannot find again is the ordinary outcome, and
// reporting the total as a fault tells an operator to fix something that is not broken.
func TestFacesMigrateIncompleteError_Error(t *testing.T) {
	// appliedPrefix opens every case, since the run recorded the target before reporting the loss.
	const appliedPrefix = "faces: migration applied; "

	t.Run("Clusterable", func(t *testing.T) {
		err := (&FacesMigrateIncompleteError{Failed: 900, Clusterable: 3}).Error()
		assert.Equal(t, appliedPrefix+"3 marker(s) that clear the clustering thresholds could not be re-detected and lost their vector", err)
		assert.NotContains(t, err, "900")
	})
	t.Run("Unreadable", func(t *testing.T) {
		err := (&FacesMigrateIncompleteError{Failed: 5, Unreadable: 5}).Error()
		assert.Equal(t, appliedPrefix+"5 marker(s) could not be re-embedded because their file is missing or unreadable", err)
	})
	t.Run("EmbedErrors", func(t *testing.T) {
		// A face found and not embedded is a fault of the run, not a face that is gone.
		const suffix = "; 2 lost marker(s) were found but could not be embedded, which running the migration again can regenerate"

		assert.Equal(t, appliedPrefix+"3 marker(s) that clear the clustering thresholds could not be regenerated and lost their vector"+suffix,
			(&FacesMigrateIncompleteError{Failed: 5, Clusterable: 3, EmbedErrors: 2}).Error())
		assert.Equal(t, appliedPrefix+"4 marker(s) could not be re-embedded because their file is missing or unreadable"+suffix,
			(&FacesMigrateIncompleteError{Failed: 6, Unreadable: 4, EmbedErrors: 2}).Error())
		assert.Equal(t, appliedPrefix+"3 marker(s) that clear the clustering thresholds lost their vector, and 4 marker(s) could not "+
			"be re-embedded because their file is missing or unreadable"+suffix,
			(&FacesMigrateIncompleteError{Failed: 9, Clusterable: 3, Unreadable: 4, EmbedErrors: 2}).Error())
		assert.Equal(t, appliedPrefix+"5 marker(s) could not be regenerated and lost their vector, none of which clears the clustering thresholds"+suffix,
			(&FacesMigrateIncompleteError{Failed: 5, EmbedErrors: 2}).Error())
	})
	t.Run("Both", func(t *testing.T) {
		err := (&FacesMigrateIncompleteError{Failed: 9, Clusterable: 4, Unreadable: 5}).Error()
		assert.Equal(t, appliedPrefix+"4 marker(s) that clear the clustering thresholds lost their vector, "+
			"and 5 marker(s) could not be re-embedded because their file is missing or unreadable", err)
	})
	t.Run("NoneClusterable", func(t *testing.T) {
		err := (&FacesMigrateIncompleteError{Failed: 7}).Error()
		assert.Equal(t, appliedPrefix+"7 marker(s) could not be re-detected and lost their vector, none of which clears the clustering thresholds", err)
	})
}

func TestFacesMigrateAbortedError_Error(t *testing.T) {
	t.Run("FacesNotFoundAgain", func(t *testing.T) {
		// Embeddings are checkpointed per file, so the message accounts for the markers earlier
		// runs regenerated, and says that a face not found again is not found on a re-run either.
		err := (&FacesMigrateAbortedError{Unmatched: 7, Failed: 90, Reason: "none of 90 marker(s) could be re-embedded"}).Error()

		assert.Contains(t, err, "clusters were not replaced")
		assert.Contains(t, err, "7 regenerated marker(s) stay unmatched until the migration completes.")
		assert.Contains(t, err, " 90 marker(s) whose face was not found again fail again with the same configuration.")
		assert.Contains(t, err, "Use --force to finalize anyway, which keeps every person and assignment and removes only the vectors that could not be regenerated")
		assert.NotContains(t, err, "once the cause is fixed")
	})
	t.Run("Faults", func(t *testing.T) {
		err := (&FacesMigrateAbortedError{Failed: 12, Unreadable: 10, ReadErrors: 10, EmbedErrors: 2, Reason: "none of 12 marker(s) could be re-embedded"}).Error()

		assert.Contains(t, err, "0 regenerated marker(s)")
		assert.Contains(t, err, " 12 marker(s) that could not be read or embedded may succeed once the cause is fixed.")
		assert.NotContains(t, err, "fail again")
	})
	t.Run("AllKinds", func(t *testing.T) {
		// Each kind of failure is named with what can change it, since fixing one cannot help another.
		err := (&FacesMigrateAbortedError{Failed: 100, Unreadable: 3, ReadErrors: 1, Reason: "none of 100 marker(s) could be re-embedded"}).Error()

		assert.Contains(t, err, "1 marker(s) that could not be read or embedded may succeed once the cause is fixed; "+
			"2 marker(s) of files the index no longer lists may succeed once those files are restored and indexed; "+
			"97 marker(s) whose face was not found again fail again with the same configuration.")
	})
}

func TestUnmatchedMarkers(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Zero(t, unmatchedMarkers(nil))
	})
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, 2, unmatchedMarkers(entity.Markers{{FaceID: ""}, {FaceID: "PI6A2XGOTUXEFI7CBF4KCI5I2I3JEJHS"}, {}}))
	})
}

func TestUnmatchedFromEarlierRuns(t *testing.T) {
	t.Run("ForwardMigration", func(t *testing.T) {
		// The configured model's clusters cannot hold a target vector, so an earlier run regenerated it.
		assert.Equal(t, 5, unmatchedFromEarlierRuns(face.ModelFaceNet, face.ModelSFace, 5))
	})
	t.Run("SameSpace", func(t *testing.T) {
		// Unmatched markers the configured clusters could hold were never regenerated by a migration.
		assert.Zero(t, unmatchedFromEarlierRuns(face.ModelFaceNet, face.ModelFaceNet, 5))
		assert.Zero(t, unmatchedFromEarlierRuns("", face.ModelFaceNet, 5))
	})
}

// installedOtherFaceModel returns an installed model that is not the configured one and can be
// migrated to in this environment, skipping the test when there is none.
func installedOtherFaceModel(t *testing.T, conf *config.Config) face.ModelName {
	t.Helper()

	configured := face.NormalizeModelName(conf.FaceModel())

	for _, name := range []face.ModelName{face.ModelFaceNet, face.ModelSFace} {
		m := face.FindEmbeddingModel(name)

		if name == configured || !m.Installed(conf.ModelsPath()) {
			continue
		} else if m.Aligned() && face.ActiveEngineName() != face.EngineONNX {
			continue
		}

		return name
	}

	t.Skip("faces: no other embedding model is installed")

	return ""
}

// otherFaceModel returns a registered embedding model that is not the specified one.
func otherFaceModel(t *testing.T, configured face.ModelName) face.ModelName {
	t.Helper()

	configured = face.NormalizeModelName(configured)

	for _, name := range face.EmbeddingModelNames() {
		if name != configured {
			return name
		}
	}

	t.Fatalf("no embedding model other than %s is registered", configured)

	return ""
}

// uninstalledOtherFaceModel returns a registered alternative whose artifact is unavailable.
func uninstalledOtherFaceModel(t *testing.T, conf *config.Config) face.ModelName {
	t.Helper()

	configured := face.NormalizeModelName(conf.FaceModel())
	for _, name := range face.EmbeddingModelNames() {
		if name != configured && !face.FindEmbeddingModel(name).Installed(conf.ModelsPath()) {
			return name
		}
	}

	t.Skip("faces: no uninstalled alternative embedding model")

	return ""
}

func TestFaces_PlanMigration(t *testing.T) {
	w := NewFaces(config.TestConfig())

	t.Run("ConfiguredModel", func(t *testing.T) {
		// An empty target means "the model this instance is configured for", which is
		// what makes the migration converge instead of creating a third vector space.
		result, err := w.PlanMigration("")
		require.NoError(t, err)
		assert.Equal(t, face.NormalizeModelName(w.conf.FaceModel()), result.Target)
		assert.Positive(t, result.Markers.Total)
	})
	t.Run("MismatchedTarget", func(t *testing.T) {
		_, err := w.PlanMigration(otherFaceModel(t, w.conf.FaceModel()))
		require.Error(t, err)
	})
	t.Run("DisabledTarget", func(t *testing.T) {
		_, err := w.PlanMigration(face.ModelNone)
		require.Error(t, err)
	})
	t.Run("TensorFlowDisabled", func(t *testing.T) {
		conf := config.TestConfig()
		disabled := conf.Options().DisableTensorFlow
		conf.Options().DisableTensorFlow = true
		t.Cleanup(func() { conf.Options().DisableTensorFlow = disabled })

		_, err := NewFaces(conf).PlanMigration(face.ModelFaceNet)
		require.ErrorContains(t, err, "requires TensorFlow")
	})
	t.Run("MissingConfig", func(t *testing.T) {
		_, err := (&Faces{}).PlanMigration("")
		require.Error(t, err)
	})
	t.Run("OriginalsUnavailable", func(t *testing.T) {
		// The counting queries cannot see the filesystem, so the plan carries this separately.
		// The seeded test library keeps its media elsewhere, which is the unreadable case.
		result, err := w.PlanMigration("")
		require.NoError(t, err)
		assert.True(t, result.OriginalsUnavailable)

		name := filepath.Join(w.conf.OriginalsPath(), "plan-migration-test.jpg")
		require.NoError(t, os.WriteFile(name, []byte("test"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(name) })

		result, err = w.PlanMigration("")
		require.NoError(t, err)
		assert.False(t, result.OriginalsUnavailable)
	})
}

func TestOriginalsUnavailable(t *testing.T) {
	t.Run("Missing", func(t *testing.T) {
		assert.True(t, originalsUnavailable(filepath.Join(t.TempDir(), "not-mounted")))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.True(t, originalsUnavailable(t.TempDir()))
	})
	t.Run("NoPath", func(t *testing.T) {
		assert.True(t, originalsUnavailable(""))
	})
	t.Run("Populated", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "photo.jpg"), []byte("test"), fs.ModeFile))
		assert.False(t, originalsUnavailable(dir))
	})
}

func TestFaces_MigrateDryRun(t *testing.T) {
	w := NewFaces(config.TestConfig())
	configured := face.NormalizeModelName(w.conf.FaceModel())

	result, err := w.Migrate(context.Background(), FacesMigrateOptions{DryRun: true})
	require.NoError(t, err)
	assert.Equal(t, configured, result.Target)
	assert.Equal(t, 0, result.Migrated)

	// A dry run reports the scope and changes nothing, including what is configured.
	assert.Equal(t, configured, face.NormalizeModelName(w.conf.FaceModel()))

	_, err = w.Migrate(context.Background(), FacesMigrateOptions{Target: face.ModelNone, DryRun: true})
	require.Error(t, err)
}

func TestFaces_migrationEmbedder(t *testing.T) {
	w := NewFaces(config.TestConfig())
	configured := face.NormalizeModelName(w.conf.FaceModel())

	embedder, err := w.migrationEmbedder(configured)
	require.NoError(t, err)
	assert.Equal(t, configured, embedder.ModelName())

	_, err = w.migrationEmbedder(uninstalledOtherFaceModel(t, w.conf))
	require.Error(t, err)
}

func TestUnrecordedFaceModel(t *testing.T) {
	t.Run("Saved", func(t *testing.T) {
		assert.NoError(t, unrecordedFaceModel(nil, face.ModelSFace, nil))
	})
	t.Run("SavedWithAnotherError", func(t *testing.T) {
		cause := errors.New("clustering failed")

		assert.Equal(t, cause, unrecordedFaceModel(nil, face.ModelSFace, cause))
	})
	t.Run("Unsaved", func(t *testing.T) {
		err := unrecordedFaceModel(errors.New("permission denied"), face.ModelSFace, nil)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "set FaceModel: sface in options.yml")
	})
	t.Run("UnsavedKeepsWhatFailedAfterIt", func(t *testing.T) {
		// A read-only volume fails the write and then the clustering, so reporting only the
		// second would hide the one that decides whether the library is matched at all.
		cause := errors.New("clustering failed")
		err := unrecordedFaceModel(errors.New("permission denied"), face.ModelSFace, cause)

		require.Error(t, err)
		assert.ErrorIs(t, err, cause)

		var settingErr *FacesMigrateSettingError
		require.True(t, errors.As(err, &settingErr))
		assert.Equal(t, face.ModelSFace, settingErr.Target)
	})
}

func TestFaces_restoreEmbedder(t *testing.T) {
	t.Run("AFailedTargetLeavesTheModelInPlace", func(t *testing.T) {
		// The embedder is the one this process runs on, so a target that cannot be loaded
		// must not leave the instance without the model it was running on.
		w := NewFaces(config.TestConfig())
		configured := face.NormalizeModelName(w.conf.FaceModel())

		_, err := w.migrationEmbedder(uninstalledOtherFaceModel(t, w.conf))

		require.Error(t, err)
		assert.Equal(t, configured, face.ConfiguredModel())
	})
	t.Run("RestoresTheConfiguredModel", func(t *testing.T) {
		w := NewFaces(config.TestConfig())
		configured := face.NormalizeModelName(w.conf.FaceModel())

		require.NoError(t, w.conf.ConfigureFaceEmbedder(face.ModelNone))
		require.Equal(t, face.ModelNone, face.ConfiguredModel())

		w.restoreEmbedder()

		assert.Equal(t, configured, face.ConfiguredModel())
	})
}

func TestFaces_migrateFaceFile(t *testing.T) {
	embedder := &migrationTestEmbedder{name: face.ModelFaceNet, dims: 512}
	w := NewFaces(config.TestConfig())

	empty, err := w.migrateFaceFile(embedder, face.ModelFaceNet, "missing-file")
	require.NoError(t, err)
	assert.Zero(t, empty.Migrated)
	assert.Zero(t, empty.Skipped)
	assert.Zero(t, empty.Retained)
	assert.Empty(t, empty.Failed)
	assert.False(t, empty.Detected)

	_, err = w.migrateFaceFile(embedder, face.ModelFaceNet, "")
	require.Error(t, err)

	marker := &entity.Marker{
		MarkerUID:  rnd.GenerateUID('m'),
		FileUID:    rnd.GenerateUID('f'),
		MarkerType: entity.MarkerFace,
		W:          0.1,
		H:          0.1,
	}
	require.NoError(t, entity.Db().Create(marker).Error)
	t.Cleanup(func() { entity.UnscopedDb().Delete(marker) })

	// A file the library removed is absent from the scoped lookup, and the plan already
	// counted its markers as unreadable, so the error has to name that rather than report a
	// bare "record not found" an operator would read as a database fault.
	deleted, err := w.migrateFaceFile(embedder, face.ModelFaceNet, marker.FileUID)
	require.Error(t, err)
	assert.Equal(t, "file was deleted", err.Error())
	assert.Equal(t, []string{marker.MarkerUID}, deleted.Failed)
	assert.Zero(t, deleted.Retained)

	t.Run("CropPathKeepsTheRecordedDetector", func(t *testing.T) {
		// Re-cropping reads the stored geometry, so the detector that produced it is still
		// the one that produced the crop and must survive the checkpoint.
		hash := "c0ffee00000000000000000000000000000000a5"
		photo := entity.Photo{PhotoUID: rnd.GenerateUID('p'), PhotoName: "migrate-crop", PhotoType: entity.MediaImage}
		require.NoError(t, photo.Save())
		file := &entity.File{
			PhotoID:     photo.ID,
			PhotoUID:    photo.PhotoUID,
			FileUID:     rnd.GenerateUID('f'),
			FileHash:    hash,
			FileName:    "migrate-crop/a.jpg",
			FileRoot:    entity.RootOriginals,
			FilePrimary: true,
			FileType:    "jpg",
		}
		require.NoError(t, file.Create())
		t.Cleanup(func() {
			entity.UnscopedDb().Delete(&file)
			entity.UnscopedDb().Delete(&entity.Details{}, "photo_id = ?", photo.ID)
			entity.UnscopedDb().Delete(&photo)
		})

		stale := &entity.Marker{
			MarkerUID:      rnd.GenerateUID('m'),
			FileUID:        file.FileUID,
			MarkerType:     entity.MarkerFace,
			MarkerSrc:      entity.SrcImage,
			EmbedModel:     face.ModelSFace,
			DetectModel:    "legacy-detector",
			EmbeddingsJSON: face.Embeddings{face.Embedding{1, 0, 0, 0}}.JSON(),
			W:              1,
			H:              1,
		}
		require.NoError(t, entity.Db().Create(stale).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(stale) })

		cropConf := config.NewMinimalTestConfig(t.TempDir())
		require.NoError(t, cropConf.CreateDirectories())
		cropWorker := NewFaces(cropConf)

		thumbName, thumbErr := thumb.Sizes[thumb.Fit720].FileName(hash, cropConf.ThumbCachePath())
		require.NoError(t, thumbErr)
		require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, 64, 64)), thumbName))

		cropEmbedder := &migrationTestEmbedder{name: face.ModelFaceNet, dims: 4}
		cropped, cropErr := cropWorker.migrateFaceFile(cropEmbedder, face.ModelFaceNet, file.FileUID)

		require.NoError(t, cropErr)
		assert.False(t, cropped.Detected)
		assert.Empty(t, cropped.Failed)
		assert.Zero(t, cropped.Retained)
		require.Equal(t, 1, cropped.Migrated)

		saved, savedErr := query.MarkerByUID(stale.MarkerUID)
		require.NoError(t, savedErr)
		assert.Equal(t, face.ModelFaceNet, saved.EmbedModel)
		// Deliberately not the active engine: a value equal to it could not tell a preserved
		// detector from one the crop path wrongly re-attributed.
		assert.NotEqual(t, face.ActiveEngineName(), "legacy-detector")
		assert.Equal(t, "legacy-detector", saved.DetectModel)
	})
}

func TestUnresolvedMigrationMarkers(t *testing.T) {
	markers := entity.Markers{{MarkerUID: "m1"}, {MarkerUID: "m2"}, {MarkerUID: "m3"}}
	t.Run("NothingToRecrop", func(t *testing.T) {
		failed, counts := unresolvedMigrationMarkers(markers, nil)
		assert.Equal(t, []string{"m1", "m2", "m3"}, failed)
		assert.Zero(t, counts.Retained)
		// The fixtures carry neither a size nor a score, so none of them could have clustered.
		assert.Zero(t, counts.Clusterable)
		assert.Zero(t, counts.Named)
		assert.Zero(t, counts.Manual)
	})
	t.Run("RecropIsRetained", func(t *testing.T) {
		// A marker that only needed a new crop keeps the vector it holds, so it must not reach
		// the failed list: that list is what the finalize blanks.
		failed, counts := unresolvedMigrationMarkers(markers, map[string]bool{"m2": true})
		assert.Equal(t, []string{"m1", "m3"}, failed)
		assert.Equal(t, 1, counts.Retained)
	})
	t.Run("EveryMarkerIsRetained", func(t *testing.T) {
		failed, counts := unresolvedMigrationMarkers(markers, map[string]bool{"m1": true, "m2": true, "m3": true})
		assert.Empty(t, failed)
		assert.Equal(t, 3, counts.Retained)
		assert.Zero(t, counts.Clusterable)
	})
	t.Run("NoMarkers", func(t *testing.T) {
		failed, counts := unresolvedMigrationMarkers(nil, map[string]bool{"m1": true})
		assert.Empty(t, failed)
		assert.Zero(t, counts.Retained)
		assert.Zero(t, counts.Clusterable)
	})
	t.Run("CountsOnlyWhatCouldHaveClustered", func(t *testing.T) {
		// The finalize guard measures real loss, so a marker under either clustering bar must
		// not count toward it however many of them a detector change fails to re-find.
		mixed := entity.Markers{
			{MarkerUID: "big", Size: face.ClusterSizeThreshold, Score: 100},
			{MarkerUID: "small", Size: face.ClusterSizeThreshold - 1, Score: 100},
			{MarkerUID: "weak", Size: face.ClusterSizeThreshold, Score: 1},
		}

		failed, counts := unresolvedMigrationMarkers(mixed, nil)

		assert.Len(t, failed, 3)
		assert.Equal(t, 1, counts.Clusterable)
	})
	t.Run("SplitsTheLossByWhatMakesAMarkerWorthKeeping", func(t *testing.T) {
		// A marker nobody named is attrition on a library an unreliable detector indexed; one a
		// person named is the cost, and a hand-drawn one is the least recoverable. A bare failure
		// count cannot tell them apart, which is what makes a migration floor unjudgeable.
		mixed := entity.Markers{
			{MarkerUID: "anon"},
			{MarkerUID: "named", SubjUID: "js6sg6b1qekk9jx8"},
			{MarkerUID: "drawn", SubjUID: "js6sg6b1qekk9jx9", SubjSrc: entity.SrcManual},
			// ClearSubject blanks subj_uid and records the source of the clearing, so this is what
			// a marker somebody named and later un-named looks like. It is effort spent either way.
			{MarkerUID: "unnamed", SubjSrc: entity.SrcManual},
		}

		failed, counts := unresolvedMigrationMarkers(mixed, nil)

		assert.Len(t, failed, 4)
		assert.Equal(t, 2, counts.Named, "every assigned marker counts, however it was assigned")
		assert.Equal(t, 2, counts.Manual, "including one with no subject, so the counts overlap rather than nest")
		// Three of the four markers are named or manual, yet the counts sum to four. That gap is
		// the overlap, and reporting one as a subset of the other is what it would hide.
		assert.Equal(t, 4, counts.Named+counts.Manual)
	})
}

func TestStaleMigrationMarkers(t *testing.T) {
	vector := face.Embeddings{face.Embedding{1, 0, 0, 0}}.JSON()
	detector := face.ActiveDetector()
	require.NotEmpty(t, detector)
	require.NotEqual(t, face.DetectorNone, detector)

	// Every fixture but the last records a sample extent, so the cases below turn on the model
	// and the detector rather than on the column the last one is missing.
	sampled := face.ClusterSizeThresholdDefault

	current := entity.Marker{MarkerUID: "mcurrent", EmbedModel: face.ModelFaceNet, DetectModel: detector, EmbeddingsJSON: vector, ThumbSize: sampled}
	other := entity.Marker{MarkerUID: "mother", EmbedModel: face.ModelFaceNet, DetectModel: "some-other-detector", EmbeddingsJSON: vector, ThumbSize: sampled}
	blank := entity.Marker{MarkerUID: "mblank", EmbedModel: face.ModelFaceNet, EmbeddingsJSON: vector, ThumbSize: sampled}
	wrongModel := entity.Marker{MarkerUID: "mmodel", EmbedModel: face.ModelSFace, DetectModel: detector, EmbeddingsJSON: vector, ThumbSize: sampled}
	unsampled := entity.Marker{MarkerUID: "msize", EmbedModel: face.ModelFaceNet, DetectModel: detector, EmbeddingsJSON: vector, ThumbSize: -1}

	markers := entity.Markers{current, other, blank, wrongModel, unsampled}

	t.Run("Aligned", func(t *testing.T) {
		// An aligned embedder consumes the landmarks, so a crop another detector placed is
		// stale even though its vector is the target's, and is recorded as re-croppable.
		stale, recrop := staleMigrationMarkers(markers, &migrationTestEmbedder{name: face.ModelFaceNet, dims: 4, aligned: true}, face.ModelFaceNet)
		assert.Equal(t, []string{"mother", "mblank", "mmodel", "msize"}, markerUIDsOf(stale))
		assert.Equal(t, map[string]bool{"mother": true, "mblank": true, "msize": true}, recrop)
	})
	t.Run("NotAligned", func(t *testing.T) {
		// A crop-based embedder reads the stored geometry, so the detector that placed it changes
		// nothing and only the incomparable vector and the unmeasured extent are stale.
		stale, recrop := staleMigrationMarkers(markers, &migrationTestEmbedder{name: face.ModelFaceNet, dims: 4}, face.ModelFaceNet)
		assert.Equal(t, []string{"mmodel", "msize"}, markerUIDsOf(stale))
		assert.Equal(t, map[string]bool{"msize": true}, recrop)
	})
	t.Run("MissingSampleExtent", func(t *testing.T) {
		// The case a library already on the target model is in: nothing about the vector is stale,
		// and without this the run skips every marker and leaves the column unset for good.
		stale, recrop := staleMigrationMarkers(entity.Markers{current, unsampled}, &migrationTestEmbedder{name: face.ModelFaceNet, dims: 4, aligned: true}, face.ModelFaceNet)
		assert.Equal(t, []string{"msize"}, markerUIDsOf(stale))
		assert.Equal(t, map[string]bool{"msize": true}, recrop, "its vector is the target's, so a failed re-embedding keeps it")
	})
	t.Run("UnreadableVector", func(t *testing.T) {
		// A vector of the wrong width cannot be compared at all, so it is stale outright and
		// must never be retained: there is nothing usable to keep.
		stale, recrop := staleMigrationMarkers(entity.Markers{current}, &migrationTestEmbedder{name: face.ModelFaceNet, dims: 512, aligned: true}, face.ModelFaceNet)
		assert.Equal(t, []string{"mcurrent"}, markerUIDsOf(stale))
		assert.Empty(t, recrop)
	})
	t.Run("NoMarkers", func(t *testing.T) {
		stale, recrop := staleMigrationMarkers(nil, &migrationTestEmbedder{name: face.ModelFaceNet, dims: 4, aligned: true}, face.ModelFaceNet)
		assert.Empty(t, stale)
		assert.Empty(t, recrop)
	})
}

func TestSavedMigrationMarker(t *testing.T) {
	small := entity.Marker{Size: 10, ThumbSize: 10, Score: face.ClusterScore("") + 10}

	t.Run("RecropRecordsTheExtent", func(t *testing.T) {
		saved := savedMigrationMarker(small, "", query.MigrationDetection{ThumbSize: 400})
		assert.Equal(t, 400, saved.ThumbSize)
		assert.True(t, saved.Clusterable())
		assert.False(t, small.Clusterable(), "the marker itself is left unchanged")
	})
	t.Run("UnmeasuredExtent", func(t *testing.T) {
		saved := savedMigrationMarker(small, "", query.MigrationDetection{})
		assert.Equal(t, entity.ThumbSizeUnmeasured, saved.ThumbSize)
		assert.False(t, saved.Clusterable())
	})
	t.Run("RedetectionRecordsItsScoreAndSize", func(t *testing.T) {
		saved := savedMigrationMarker(small, face.DetectorYuNet, query.MigrationDetection{ThumbSize: 400, Size: 80, Score: 1})
		assert.Equal(t, face.DetectorYuNet, saved.DetectModel)
		assert.Equal(t, 80, saved.Size)
		assert.Equal(t, 1, saved.Score)
		assert.False(t, saved.Clusterable(), "a score below the bar keeps it out")
	})
	t.Run("RedetectionWithoutSizeKeepsTheSize", func(t *testing.T) {
		saved := savedMigrationMarker(entity.Marker{Size: 70}, face.DetectorYuNet, query.MigrationDetection{Score: 1})
		assert.Equal(t, 70, saved.Size)
	})
}

func TestFaces_cropMigrationEmbeddings(t *testing.T) {
	embedder := &migrationTestEmbedder{name: face.ModelFaceNet, dims: 4}
	w := NewFaces(config.TestConfig())
	file := &entity.File{FileHash: "0123456789012345678901234567890123456789", FileName: "missing.jpg", FileRoot: entity.RootOriginals}
	markers := entity.Markers{{MarkerUID: "m1", MarkerType: entity.MarkerFace, W: 0.5, H: 0.5}}

	result, _, unreadable, _, err := w.cropMigrationEmbeddings(embedder, file, markers)
	require.NoError(t, err)
	assert.Empty(t, result)
	// A crop whose source cannot be read is reported apart from a face that was not found again.
	assert.Equal(t, map[string]bool{"m1": true}, unreadable)

	_, _, _, _, err = w.cropMigrationEmbeddings(embedder, nil, markers)
	require.Error(t, err)

	successConf := config.NewMinimalTestConfig(t.TempDir())
	require.NoError(t, successConf.CreateDirectories())
	successWorker := NewFaces(successConf)
	hash := "0123456789012345678901234567890123456789"
	thumbName, err := thumb.Sizes[thumb.Fit720].FileName(hash, successConf.ThumbCachePath())
	require.NoError(t, err)
	require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, 64, 64)), thumbName))
	var unembedded map[string]bool
	result, _, unreadable, unembedded, err = successWorker.cropMigrationEmbeddings(
		embedder,
		&entity.File{FileHash: hash},
		entity.Markers{{MarkerUID: "m2", W: 1, H: 1}},
	)
	require.NoError(t, err)
	assert.NotEmpty(t, result)
	assert.Empty(t, unreadable)
	assert.Empty(t, unembedded)

	t.Run("RecordsWhatTheCropWasDrawnFrom", func(t *testing.T) {
		// The extent the vector was sampled at, and how much of the 16 px crop this embedder
		// asked for that extent supplied. A re-crop runs no detector, so these are all it records.
		sized := "1123456789012345678901234567890123456789"
		name, nameErr := thumb.Sizes[thumb.Fit720].FileName(sized, successConf.ThumbCachePath())
		require.NoError(t, nameErr)
		require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, 640, 480)), name))

		file := &entity.File{FileHash: sized, FileWidth: 640, FileHeight: 480}

		_, details, _, _, cropErr := successWorker.cropMigrationEmbeddings(embedder, file,
			entity.Markers{{MarkerUID: "m3", W: 0.02, H: 0.02}, {MarkerUID: "m4", W: 1, H: 1}})
		require.NoError(t, cropErr)

		assert.Equal(t, 12, details["m3"].ThumbSize)
		assert.Equal(t, 75, details["m3"].EmbedDetail, "12 px of the 16 px the crop asked for")
		assert.Equal(t, 640, details["m4"].ThumbSize)
		assert.Equal(t, 100, details["m4"].EmbedDetail, "a face larger than the crop is not upscaled")
	})
}

func TestFaces_detectMigrationEmbeddings(t *testing.T) {
	embedder := &migrationTestEmbedder{name: face.ModelSFace, dims: 4, aligned: true}
	w := NewFaces(config.TestConfig())

	result, landmarks, _, detectModel, unaligned, err := w.detectMigrationEmbeddings(embedder, nil, nil, nil)
	require.Error(t, err)
	assert.Empty(t, result)
	assert.Empty(t, landmarks)
	assert.Empty(t, detectModel, "a run that could not detect names no detector")
	assert.Zero(t, unaligned, "and embedded nothing, aligned or not")
}

// TestFaces_detectMigrationEmbeddings_Landmarks pins the producer half of the provenance pair:
// the landmarks a re-detection placed have to travel with the vector it produced, or the recorded
// detector attests a crop while the stored landmarks are an earlier detector's.
func TestFaces_detectMigrationEmbeddings_Landmarks(t *testing.T) {
	prev := face.UseEngine(nil)
	t.Cleanup(func() {
		if current := face.UseEngine(prev); current != nil {
			_ = current.Close()
		}
	})

	c := config.TestConfig()
	detectorPath := face.DefaultDetector().Path(c.ModelsPath())

	if _, err := os.Stat(detectorPath); err != nil {
		t.Skipf("faces: skipping, %s is not available", filepath.Base(detectorPath))
	}

	require.NoError(t, face.ConfigureEngine(face.EngineSettings{
		Name: face.EngineONNX,
		ONNX: face.ONNXOptions{ModelPath: detectorPath, Threads: 1},
	}))

	// The detection thumbnail is what the migration re-detects, so a real face has to be cached
	// under the file's hash for the run to have anything to map.
	source, _, err := fs.DecodeImageFile(filepath.Join("..", "ai", "face", "testdata", "1.jpg"))
	require.NoError(t, err)

	hash := "1111111111111111111111111111111111111111"
	thumbName, err := thumb.Sizes[thumb.Fit720].FileName(hash, c.ThumbCachePath())
	require.NoError(t, err)
	require.NoError(t, thumb.Save(source, thumbName))

	detected, err := face.DetectWithRetry(thumbName, c.FaceSize(), c.FaceSizeRetry())
	require.NoError(t, err)
	require.NotEmpty(t, detected, "the test image must yield a face to map")

	file := &entity.File{FileUID: rnd.GenerateUID('f'), FileHash: hash}
	marker := entity.NewFaceMarker(detected[0], *file, "")
	require.NotNil(t, marker)
	marker.MarkerUID = rnd.GenerateUID('m')

	markers := entity.Markers{*marker}
	embedder := &migrationTestEmbedder{name: face.ModelSFace, dims: 4, aligned: true}

	w := NewFaces(c)
	result, details, unembedded, detectModel, unaligned, err := w.detectMigrationEmbeddings(embedder, file, markers, markers)

	require.NoError(t, err)
	assert.Zero(t, unaligned, "a detection that placed a complete landmark set aligns onto the template")
	require.Contains(t, result, marker.MarkerUID)
	assert.Empty(t, unembedded, "a matched face that was embedded is not a fault")
	assert.Equal(t, face.DefaultDetector().Name, detectModel)
	require.Contains(t, details, marker.MarkerUID, "what the detection recorded must travel with the vector")

	detection := details[marker.MarkerUID]
	assert.True(t, json.Valid(detection.Landmarks))
	assert.Contains(t, string(detection.Landmarks), "eye_l")

	// The clustering bars are looked up by detect_model, so the score has to come from the
	// detection the provenance names rather than from whatever placed the marker originally.
	assert.Positive(t, detection.Score)
	assert.Positive(t, detection.Size)

	// A face the detection matched that the embedder returns nothing for is a fault, not a miss.
	result, _, unembedded, _, _, err = w.detectMigrationEmbeddings(&missingFaceEmbedder{oneHotEmbedder{dims: 4}}, file, markers, markers)
	require.NoError(t, err)
	assert.Empty(t, result)
	assert.Equal(t, map[string]bool{marker.MarkerUID: true}, unembedded)
}

func TestMigrationDetectionThumb(t *testing.T) {
	c := config.TestConfig()
	thumbPath := t.TempDir()
	hash := "0123456789012345678901234567890123456789"
	name, err := thumb.Sizes[thumb.Fit720].FileName(hash, thumbPath)
	require.NoError(t, err)
	require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, 8, 8)), name))

	result, err := migrationDetectionThumb(c, thumbPath, &entity.File{FileHash: hash})
	require.NoError(t, err)
	assert.Equal(t, name, result)

	_, err = migrationDetectionThumb(c, thumbPath, nil)
	require.Error(t, err)
}

// TestAssignedMigrationDetections pins that only the detections a stale marker claims are handed
// on to be embedded. Migration detects at the smallest size the detectors are trained for, so a
// file yields detections no marker accounts for, and inferring those would cost the run their
// time and the real crops their rendition.
func TestAssignedMigrationDetections(t *testing.T) {
	markers := entity.Markers{
		{MarkerUID: "m1", X: 0.1, Y: 0.1, W: 0.2, H: 0.2},
		{MarkerUID: "m2", X: 0.6, Y: 0.6, W: 0.2, H: 0.2},
	}
	detected := face.Faces{
		{Rows: 100, Cols: 100, Area: face.NewArea("face", 20, 20, 20)},
		{Rows: 100, Cols: 100, Area: face.NewArea("face", 70, 70, 20)},
		{Rows: 100, Cols: 100, Area: face.NewArea("face", 5, 90, 4)},
	}

	t.Run("Success", func(t *testing.T) {
		// Only m2 needs work, so the detection m1 accounts for must not be embedded, and must
		// still be unavailable to m2.
		assigned, order := assignedMigrationDetections(markers, entity.Markers{markers[1]}, detected)

		require.Len(t, assigned, 1)
		assert.Equal(t, detected[1].Area, assigned[0].Area)
		assert.Equal(t, map[string]int{"m2": 0}, order)
	})
	t.Run("ContestedDetection", func(t *testing.T) {
		// One detection, two markers overlapping it, and the one that needs no work wins it.
		// Matching only the stale markers would hand it to m2 instead, which is the regression
		// passing every marker exists to prevent - and which a fixture where each marker has
		// its own detection cannot see.
		contested := entity.Markers{
			{MarkerUID: "m1", X: 0.40, Y: 0.40, W: 0.10, H: 0.10},
			{MarkerUID: "m2", X: 0.42, Y: 0.42, W: 0.10, H: 0.10},
		}
		one := face.Faces{{Rows: 100, Cols: 100, Score: 80, Area: face.NewArea("face", 45, 45, 10)}}

		require.Equal(t, map[string]int{"m1": 0}, contested.MatchFaces(one),
			"the detection must belong to m1")

		assigned, order := assignedMigrationDetections(contested, entity.Markers{contested[1]}, one)

		assert.Empty(t, assigned, "m2 must not be given a detection m1 accounts for")
		assert.Empty(t, order)
	})
	t.Run("EveryMarkerIsStale", func(t *testing.T) {
		assigned, order := assignedMigrationDetections(markers, markers, detected)

		require.Len(t, assigned, 2, "the unclaimed detection must be left out")
		assert.Equal(t, detected[0].Area, assigned[order["m1"]].Area)
		assert.Equal(t, detected[1].Area, assigned[order["m2"]].Area)
	})
	t.Run("NoDetections", func(t *testing.T) {
		assigned, order := assignedMigrationDetections(markers, markers, nil)

		assert.Empty(t, assigned)
		assert.Empty(t, order)
	})
}

func TestClusterableMarkers(t *testing.T) {
	markers := entity.Markers{
		{MarkerUID: "big", Size: face.ClusterSizeThreshold, Score: 100},
		{MarkerUID: "small", Size: face.ClusterSizeThreshold - 1, Score: 100},
	}

	assert.Equal(t, 1, clusterableMarkers(markers))
	assert.Zero(t, clusterableMarkers(nil))
}

func TestRetainedMigrationMarkers(t *testing.T) {
	markers := entity.Markers{{MarkerUID: "m1"}, {MarkerUID: "m2"}}

	assert.Len(t, retainedMigrationMarkers(markers, map[string]bool{"m2": true}), 1)
	assert.Empty(t, retainedMigrationMarkers(markers, nil))
}

func TestValidMigrationEmbeddingsUsage(t *testing.T) {
	assert.True(t, face.ValidEmbeddings(face.Embeddings{{0.6, 0.8}}, 2))
	assert.False(t, face.ValidEmbeddings(nil, 2))
	assert.False(t, face.ValidEmbeddings(face.Embeddings{{1}}, 2))
	assert.False(t, face.ValidEmbeddings(face.Embeddings{{0.6, math.NaN()}}, 2))
}

// TestBuildFaceMigrationClustersOneMarker pins that the migration does not mint a cluster a matching
// pass would never offer. One rebuilt from a single embedding is the subject's only cluster, so
// merging never sees a group either and the person could not be recognized again by any run.
func TestBuildFaceMigrationClustersOneMarker(t *testing.T) {
	target := face.ConfiguredModel()
	subjectUID := rnd.GenerateUID('j')

	for i := 0; i < 1; i++ {
		m := &entity.Marker{
			MarkerUID: rnd.GenerateUID('m'), FileUID: "fs6sg6bw45bnlqdw", MarkerType: entity.MarkerFace,
			SubjUID: subjectUID, SubjSrc: entity.SrcManual,
			Size: face.ClusterSizeThreshold + 10, Score: face.ClusterScore("") + 10,
			EmbedModel: target, EmbeddingsJSON: face.Embeddings{face.RandomEmbedding()}.JSON(),
			W: 0.1, H: 0.1,
		}
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(m) })
	}

	result, _, _, err := buildFaceMigrationClusters(target)
	require.NoError(t, err)

	for i := range result {
		assert.NotEqual(t, subjectUID, result[i].Face.SubjUID,
			"one face must not become a cluster nothing can use")
	}
}

func TestBuildFaceMigrationClusters(t *testing.T) {
	// RandomEmbedding follows the configured model, so the marker has to claim that same
	// model or its vector is the wrong length for the space the clusters are rebuilt in.
	target := face.ConfiguredModel()
	subjectUID := rnd.GenerateUID('j')

	newMarker := func(subjSrc string) *entity.Marker {
		m := &entity.Marker{
			MarkerUID:      rnd.GenerateUID('m'),
			FileUID:        "fs6sg6bw45bnlqdw",
			MarkerType:     entity.MarkerFace,
			SubjUID:        subjectUID,
			SubjSrc:        subjSrc,
			Size:           face.ClusterSizeThreshold + 10,
			Score:          face.ClusterScore("") + 10,
			EmbedModel:     target,
			EmbeddingsJSON: face.Embeddings{face.RandomEmbedding()}.JSON(),
			W:              0.1,
			H:              0.1,
		}
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(m) })

		return m
	}

	manual := newMarker(entity.SrcManual)
	automatic := newMarker(entity.SrcAuto)

	result, rebuilt, excluded, err := buildFaceMigrationClusters(target)
	require.NoError(t, err)
	assert.Equal(t, rebuilt, len(result))
	assert.GreaterOrEqual(t, excluded, 0)

	var cluster *query.FaceMigrationCluster
	for i := range result {
		if result[i].Face.SubjUID == subjectUID {
			cluster = &result[i]
		}
	}
	require.NotNil(t, cluster, "the subject must get a replacement cluster")

	// Both assignments have to seed the cluster, or it comes out too narrow to match with.
	assert.Contains(t, cluster.MarkerDistances, manual.MarkerUID)
	assert.Contains(t, cluster.MarkerDistances, automatic.MarkerUID)
	assert.Equal(t, 2, cluster.Face.Samples)

	_, _, _, err = buildFaceMigrationClusters("unknown")
	require.Error(t, err)
}

func TestDeprecatedMigrationTarget(t *testing.T) {
	t.Run("FaceNet", func(t *testing.T) {
		assert.Equal(t, "faces: facenet is deprecated and intended for testing only, and will be removed together with TensorFlow",
			deprecatedMigrationTarget(face.ModelFaceNet))
	})
	t.Run("OnnxModels", func(t *testing.T) {
		assert.Empty(t, deprecatedMigrationTarget(face.ModelSFace))
		assert.Empty(t, deprecatedMigrationTarget(face.ModelArcFaceR50))
	})
	t.Run("Unknown", func(t *testing.T) {
		assert.Empty(t, deprecatedMigrationTarget("unknown"))
	})
}

func TestFaces_PlanMigrationWarnsAboutFaceNet(t *testing.T) {
	w := NewFaces(config.TestConfig())

	if _, err := w.migrationTarget(face.ModelFaceNet); err != nil {
		t.Skipf("faces: skipping, facenet cannot be a migration target here (%s)", err)
	}

	hook := test.NewGlobal()
	t.Cleanup(hook.Reset)

	// The target stays accepted, since migrating to it is useful for testing, but it is flagged.
	plan, err := w.PlanMigration(face.ModelFaceNet)
	require.NoError(t, err)
	assert.Equal(t, face.ModelFaceNet, plan.Target)
	assert.Contains(t, loggedMessages(hook, logrus.WarnLevel), deprecatedMigrationTarget(face.ModelFaceNet))

	// The command hands its plan to Migrate, which must not warn a second time.
	_, err = w.Migrate(context.Background(), FacesMigrateOptions{Target: face.ModelFaceNet, DryRun: true, Plan: &plan})
	require.NoError(t, err)

	warned := 0

	for _, msg := range loggedMessages(hook, logrus.WarnLevel) {
		if msg == deprecatedMigrationTarget(face.ModelFaceNet) {
			warned++
		}
	}

	assert.Equal(t, 1, warned)

	hook.Reset()

	if _, err = w.migrationTarget(face.ModelSFace); err == nil {
		_, err = w.PlanMigration(face.ModelSFace)
		require.NoError(t, err)
		assert.NotContains(t, strings.Join(loggedMessages(hook, logrus.WarnLevel), "\n"), "deprecated")
	}
}

func TestFaces_migrationTarget(t *testing.T) {
	w := NewFaces(config.TestConfig())
	configured := face.NormalizeModelName(w.conf.FaceModel())
	t.Run("EmptyResolvesToConfigured", func(t *testing.T) {
		target, err := w.migrationTarget("")
		require.NoError(t, err)
		assert.Equal(t, configured, target)
	})
	t.Run("OtherModelIsAllowed", func(t *testing.T) {
		// The migration is how the model is changed, so a target that differs from the
		// configured model is its normal input rather than a refusal.
		other := installedOtherFaceModel(t, w.conf)

		target, err := w.migrationTarget(other)
		require.NoError(t, err)
		assert.Equal(t, other, target)
	})
	t.Run("GatedModelWithoutAcceptance", func(t *testing.T) {
		t.Setenv(face.LicenseAcceptanceVar, "")

		_, err := w.migrationTarget(face.ModelArcFaceR50)
		require.Error(t, err)
		assert.Contains(t, err.Error(), face.LicenseAcceptanceVar)
	})
	t.Run("Disabled", func(t *testing.T) {
		_, err := w.migrationTarget(face.ModelNone)
		require.Error(t, err)
	})
	t.Run("MissingConfig", func(t *testing.T) {
		_, err := (&Faces{}).migrationTarget("")
		require.Error(t, err)
	})
}

func TestFaces_migratePlan(t *testing.T) {
	w := NewFaces(config.TestConfig())
	configured := face.NormalizeModelName(w.conf.FaceModel())
	t.Run("WithoutPlan", func(t *testing.T) {
		plan, err := w.migratePlan(FacesMigrateOptions{})
		require.NoError(t, err)
		assert.Equal(t, configured, plan.Target)
		assert.Positive(t, plan.Markers.Total)
	})
	t.Run("ReusesSuppliedPlan", func(t *testing.T) {
		// Counts the caller already gathered are trusted; the target never is.
		supplied := FacesMigratePlan{Target: configured, Subjects: 7, AssignedMarkers: 42}
		plan, err := w.migratePlan(FacesMigrateOptions{Target: configured, Plan: &supplied})
		require.NoError(t, err)
		assert.Equal(t, 7, plan.Subjects)
		assert.Equal(t, 42, plan.AssignedMarkers)
		assert.Zero(t, plan.Markers.Total, "a supplied plan must not be re-counted")
	})
	t.Run("RejectsForeignTarget", func(t *testing.T) {
		supplied := FacesMigratePlan{Target: otherFaceModel(t, w.conf.FaceModel())}
		_, err := w.migratePlan(FacesMigrateOptions{Plan: &supplied})
		require.Error(t, err)
	})
}

func TestManualSubjectAssignment(t *testing.T) {
	t.Run("Manual", func(t *testing.T) {
		assert.True(t, manualSubjectAssignment(entity.SrcManual))
	})
	t.Run("Automatic", func(t *testing.T) {
		// What the previous model decided is what the outlier rule is looking for.
		assert.False(t, manualSubjectAssignment(entity.SrcAuto))
	})
	t.Run("Xmp", func(t *testing.T) {
		// XMP names never seed a shared face either, so they follow the automatic rule.
		assert.False(t, manualSubjectAssignment(entity.SrcXmp))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.False(t, manualSubjectAssignment(""))
	})
	t.Run("Image", func(t *testing.T) {
		assert.True(t, manualSubjectAssignment(entity.SrcImage))
	})
}

func TestCentroidSamples(t *testing.T) {
	registered := face.FindEmbeddingModel(face.ModelSFace)
	require.NotNil(t, registered)

	// A tight group plus one vector pointing elsewhere, which is what an assignment the
	// previous model got wrong looks like once it has been re-embedded.
	marker := func(v []float32) entity.Marker {
		m := entity.Marker{MarkerUID: rnd.GenerateUID('m'), MarkerType: entity.MarkerFace}
		m.SetEmbeddings(face.NewEmbeddings([][]float32{v}), face.ModelSFace, face.EngineONNX)

		return m
	}
	near := func(i int) []float32 {
		v := make([]float32, registered.Dims)
		v[0] = 1
		v[1+i] = 0.05

		return v
	}
	// The two bands the exemption is defined by, taken from the model rather than written
	// down, so a recalibration cannot silently move a fixture out of the band it names.
	maxAccept := min(registered.ClusterRadius+registered.MatchDist, face.AcceptDistMax)

	// atGroupDist returns a vector whose distance to the midpoint of {near(0..2), itself}
	// is target. The outlier pulls that midpoint toward itself, so the angle that produces
	// a given distance is searched for rather than derived.
	atGroupDist := func(target float64) []float32 {
		best := make([]float32, registered.Dims)
		bestErr := math.Inf(1)

		for step := 0; step <= 400; step++ {
			theta := float64(step) / 400 * math.Pi
			v := make([]float32, registered.Dims)
			v[0] = float32(math.Cos(theta))
			v[registered.Dims-1] = float32(math.Sin(theta))

			group := entity.Markers{marker(near(0)), marker(near(1)), marker(near(2)), marker(v)}

			embeddings := make(face.Embeddings, 0, len(group))
			for i := range group {
				embeddings = append(embeddings, group[i].Embeddings()...)
			}

			midpoint, _, count := face.EmbeddingsMidpoint(embeddings)
			if count == 0 {
				continue
			}

			if e := math.Abs(group[3].Embeddings().Dist(midpoint) - target); e < bestErr {
				bestErr, best = e, v
			}
		}

		require.Less(t, bestErr, 0.02, "fixture must be able to reach %.2f from the midpoint", target)

		return best
	}

	// Beyond the outlier distance but inside the widest distance the resulting cluster can
	// accept, which is the band where the manual exemption applies.
	far := func() []float32 {
		return atGroupDist((registered.ClusterDist + maxAccept) / 2)
	}
	// Past that bound, where no cluster of this model would re-accept it.
	beyondAcceptance := func() []float32 {
		return atGroupDist(min(maxAccept+0.15, 1.9))
	}

	t.Run("DropsOutlier", func(t *testing.T) {
		outlier := marker(far())
		group := entity.Markers{marker(near(0)), marker(near(1)), marker(near(2)), outlier}

		kept, dropped := centroidSamples(group, registered, "jsubject00000001")
		assert.Equal(t, 1, dropped)
		assert.Len(t, kept, 3)
		for _, m := range kept {
			assert.NotEqual(t, outlier.MarkerUID, m.MarkerUID, "the outlier must not define the centroid")
		}
	})
	t.Run("KeepsAgreeingGroup", func(t *testing.T) {
		group := entity.Markers{marker(near(0)), marker(near(1)), marker(near(2))}
		kept, dropped := centroidSamples(group, registered, "jsubject00000002")
		assert.Len(t, kept, 3)
		assert.Zero(t, dropped)
	})
	t.Run("TooFewToJudge", func(t *testing.T) {
		// Two samples have no majority to appeal to, so neither is treated as the outlier.
		group := entity.Markers{marker(near(0)), marker(far())}
		kept, _ := centroidSamples(group, registered, "jsubject00000003")
		assert.Len(t, kept, 2)
	})
	t.Run("AllScattered", func(t *testing.T) {
		// Nothing agrees with the midpoint, so there is no signal to separate from noise.
		group := entity.Markers{}
		for i := range 4 {
			v := make([]float32, registered.Dims)
			v[i*8] = 1
			group = append(group, marker(v))
		}
		kept, _ := centroidSamples(group, registered, "jsubject00000004")
		assert.Len(t, kept, 4)
	})
	t.Run("KeepsManualOutlier", func(t *testing.T) {
		// Hand-named faces are concentrated on what embedding matching handles worst, so a
		// long distance measures the model rather than the assignment. Dropping the sample
		// would take away the width the cluster needs to reach that face.
		outlier := marker(far())
		outlier.SubjSrc = entity.SrcManual
		group := entity.Markers{marker(near(0)), marker(near(1)), marker(near(2)), outlier}

		kept, dropped := centroidSamples(group, registered, "jsubject00000006")

		assert.Len(t, kept, 4, "a hand-set assignment is exempt from the outlier distance")
		assert.Zero(t, dropped)
	})
	t.Run("DropsManualBeyondAcceptance", func(t *testing.T) {
		// Seeding past the widest distance the cluster can accept would relink the marker
		// to a cluster that then refuses it, which is a link matching would never make and
		// cannot renew. The exemption reaches to that bound and no further.
		outlier := marker(beyondAcceptance())
		outlier.SubjSrc = entity.SrcManual
		group := entity.Markers{marker(near(0)), marker(near(1)), marker(near(2)), outlier}

		kept, dropped := centroidSamples(group, registered, "jsubject00000007")

		require.Len(t, kept, 3, "acceptance bounds every source, hand-set included")
		assert.Equal(t, 1, dropped)
		for _, m := range kept {
			assert.NotEqual(t, outlier.MarkerUID, m.MarkerUID)
		}
	})
	t.Run("SeededSamplesStayReAcceptable", func(t *testing.T) {
		// The invariant the bound buys: whatever survives can be matched into the cluster
		// it seeded, so the migration never hands the matcher a link it would refuse.
		outlier := marker(far())
		outlier.SubjSrc = entity.SrcManual
		group := entity.Markers{marker(near(0)), marker(near(1)), marker(near(2)), outlier}

		kept, _ := centroidSamples(group, registered, "jsubject00000008")
		require.NotEmpty(t, kept)

		embeddings := make(face.Embeddings, 0, len(kept))
		for _, m := range kept {
			embeddings = append(embeddings, m.Embeddings()[0])
		}

		midpoint, radius, _ := face.EmbeddingsMidpoint(embeddings)

		// Derived from the registered model rather than from face.AcceptDist, which reads
		// the process-wide thresholds another test may have pointed at a different model.
		accept := min(min(radius, registered.ClusterRadius)+registered.MatchDist, face.AcceptDistMax)

		for _, m := range kept {
			assert.LessOrEqual(t, m.Embeddings().Dist(midpoint), accept,
				"a seeded sample must be within the cluster's own accept distance")
		}
	})
	t.Run("SkipsIncomparableWidth", func(t *testing.T) {
		// Embeddings.Dist reports -1 when nothing is comparable, which must not read as
		// the closest possible sample and let a foreign vector define the centroid.
		odd := entity.Marker{MarkerUID: rnd.GenerateUID('m'), MarkerType: entity.MarkerFace}
		odd.SetEmbeddings(face.Embeddings{face.Embedding{1, 0}}, face.ModelSFace, face.EngineONNX)

		group := entity.Markers{marker(near(0)), marker(near(1)), marker(near(2)), odd}

		kept, _ := centroidSamples(group, registered, "jsubject00000005")
		assert.Len(t, kept, 3)
		for _, m := range kept {
			assert.NotEqual(t, odd.MarkerUID, m.MarkerUID, "an incomparable vector is not a sample")
		}
	})
}

func TestFaceMigrationSubjectCounts(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		subjects, assigned := faceMigrationSubjectCounts([]query.FaceMigrationIdentity{
			{MarkerUID: "m1", SubjUID: "s1", SubjSrc: entity.SrcManual},
			{MarkerUID: "m2", SubjUID: "s1", SubjSrc: entity.SrcAuto},
			{MarkerUID: "m3", SubjUID: "s2", SubjSrc: entity.SrcAuto},
		})
		assert.Equal(t, 2, subjects)
		assert.Equal(t, 3, assigned)
	})
	t.Run("NamedWithoutSubject", func(t *testing.T) {
		// Counting a name that has no subject row yet would report it as needing
		// attention, although the rebuild creates its subject right afterwards.
		subjects, assigned := faceMigrationSubjectCounts([]query.FaceMigrationIdentity{
			{MarkerUID: "m1", MarkerName: "Nameless", SubjSrc: entity.SrcManual},
		})
		assert.Zero(t, subjects)
		assert.Zero(t, assigned)
	})
	t.Run("Empty", func(t *testing.T) {
		subjects, assigned := faceMigrationSubjectCounts(nil)
		assert.Zero(t, subjects)
		assert.Zero(t, assigned)
	})
}

func TestMigrationCanceled(t *testing.T) {
	assert.NoError(t, migrationCanceled(context.Background(), nil))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, migrationCanceled(ctx, nil))
}

// lockProbeContext runs a probe each time a migration checks it for cancellation, which is the
// moment its checkpoints are reached, and so observes the run from inside.
type lockProbeContext struct {
	context.Context
	probe func()
}

// Done runs the probe and returns the parent's channel.
func (c *lockProbeContext) Done() <-chan struct{} {
	c.probe()
	return c.Context.Done()
}

// TestFaces_MigrateLock pins that a run interrupted at a checkpoint still holds the lock there and
// releases it on its way out, so a second run is accepted at once, and that a live lock refuses one.
func TestFaces_MigrateLock(t *testing.T) {
	w := NewFaces(config.TestConfig())
	target := face.NormalizeModelName(w.conf.FaceModel())
	lockFile := w.conf.FacesLockFile()
	require.Empty(t, mutex.FileLockHeld(lockFile))

	t.Run("InterruptedRunReleasesTheLock", func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		cancel()

		var checked, held, locked bool
		var secondErr error

		ctx := &lockProbeContext{Context: parent, probe: func() {
			if checked {
				return
			}

			checked = true
			held = mutex.FileLockHeld(lockFile) != ""
			locked = w.conf.FacesLocked() != ""

			if second, err := mutex.AcquireFileLock(lockFile, "faces migration"); err != nil {
				secondErr = err
			} else {
				second.Release()
			}
		}}

		// The cancellation is noticed at the first checkpoint, after the lock was taken.
		_, err := w.Migrate(ctx, FacesMigrateOptions{Target: target})
		require.ErrorIs(t, err, context.Canceled)
		require.True(t, checked, "the run must reach a checkpoint")
		assert.True(t, held, "the lock is held while the run is at its checkpoint")
		assert.True(t, locked, "indexing and the workers hold off while it runs")
		assert.ErrorContains(t, secondErr, "faces migration is already in progress")

		assert.NoFileExists(t, lockFile)
		assert.False(t, mutex.FacesWorker.Running())

		lock, err := mutex.AcquireFileLock(lockFile, "faces migration")
		require.NoError(t, err)
		lock.Release()
	})
	t.Run("CarriesAnEarlierRecord", func(t *testing.T) {
		// A committed record an earlier run could not apply is carried into this run's own record
		// before anything else happens, rather than applied or dropped.
		require.NoError(t, writeHiddenFacesRecord(w.conf.FacesHiddenFile(), hiddenFacesRecord{
			Clusters: []hiddenCluster{{ID: "MIGRATELOCKCARRIED000000000000000000000", Markers: []string{"ms6sg6b1zzzzzz99"}}},
			Target:   target, Committed: true}))
		t.Cleanup(func() { _ = removeHiddenFacesRecord(w.conf.FacesHiddenFile()) })

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := w.Migrate(ctx, FacesMigrateOptions{Target: target})
		require.ErrorIs(t, err, context.Canceled)

		record, found, err := readHiddenFacesRecord(w.conf.FacesHiddenFile())
		require.NoError(t, err)
		require.True(t, found)
		assert.Contains(t, record.markers(), "ms6sg6b1zzzzzz99")
		assert.False(t, record.Committed, "this run has not finalized")
	})
	t.Run("LiveLockRefusesASecondRun", func(t *testing.T) {
		lock, err := mutex.AcquireFileLock(lockFile, "faces migration")
		require.NoError(t, err)
		t.Cleanup(lock.Release)

		// Canceled, so a refusal that regressed stops at the first checkpoint rather than finalizing.
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err = w.Migrate(ctx, FacesMigrateOptions{Target: target})
		require.Error(t, err)
		assert.NotErrorIs(t, err, context.Canceled)
		assert.Contains(t, err.Error(), "faces migration is already in progress")
		assert.Contains(t, err.Error(), "its lock expires within")
		assert.NotEmpty(t, mutex.FileLockHeld(lockFile), "the refused run leaves the holder's lock alone")
	})
}

func TestFacesMigrateRerunError_Error(t *testing.T) {
	t.Run("IdentitiesChanged", func(t *testing.T) {
		// The rollback is the safe outcome, so the message has to describe the state it
		// leaves rather than the failure, and name the one action that resolves it.
		err := &FacesMigrateRerunError{Unmatched: 12, Cause: query.ErrFaceMigrationIdentitiesChanged}

		assert.Contains(t, err.Error(), "a person assignment changed")
		assert.Contains(t, err.Error(), "nothing was lost")
		assert.Contains(t, err.Error(), "12 regenerated marker(s) stay unmatched")
		assert.Contains(t, err.Error(), "stay unmatched until the migration is run again")
		// The invariant the wording carries: a rolled-back run is resolved by repeating it, and
		// the lock rather than the operator is what keeps the instance off those rows.
		assert.NotContains(t, err.Error(), "server")
	})
	t.Run("Unwraps", func(t *testing.T) {
		// The identity case is the one a caller may want to tell apart from a storage error.
		err := error(&FacesMigrateRerunError{Unmatched: 1, Cause: query.ErrFaceMigrationIdentitiesChanged})
		assert.ErrorIs(t, err, query.ErrFaceMigrationIdentitiesChanged)
	})
	t.Run("OtherCause", func(t *testing.T) {
		err := &FacesMigrateRerunError{Unmatched: 0, Cause: errors.New("database is locked")}

		assert.Contains(t, err.Error(), "database is locked")
		assert.NotErrorIs(t, error(err), query.ErrFaceMigrationIdentitiesChanged)
	})
}

func TestMigrationProgress(t *testing.T) {
	// The loop is silent for the best part of an hour on a large library, so this is the only
	// signal a run is making progress. Every processed state counts, or a re-run that skips
	// most of the library would appear to stall.
	t.Run("CountsEveryProcessedState", func(t *testing.T) {
		plan := FacesMigratePlan{Markers: query.FaceMigrationMarkerCounts{Valid: 200}}
		result := FacesMigrateResult{Migrated: 40, Skipped: 30, Failed: 20, Retained: 10}

		done, total := migrationProgress(plan, result)

		assert.Equal(t, 100, done)
		assert.Equal(t, 200, total)
	})
	t.Run("NothingToDo", func(t *testing.T) {
		// Zero would divide by zero rather than report nothing.
		done, total := migrationProgress(FacesMigratePlan{}, FacesMigrateResult{})

		assert.Zero(t, done)
		assert.Zero(t, total)
		assert.NotPanics(t, func() { logMigrationProgress(FacesMigratePlan{}, FacesMigrateResult{}) })
	})
	t.Run("MoreProcessedThanPlanned", func(t *testing.T) {
		// The plan is counted before the run, so a marker added meanwhile must not report 101%.
		plan := FacesMigratePlan{Markers: query.FaceMigrationMarkerCounts{Valid: 10}}

		done, total := migrationProgress(plan, FacesMigrateResult{Migrated: 99})

		assert.Equal(t, 10, done)
		assert.Equal(t, 10, total)
	})
}

func TestFaces_useMigrationDetector(t *testing.T) {
	c := config.TestConfig()
	w := NewFaces(c)

	t.Run("LowersAndRestoresTheFloor", func(t *testing.T) {
		previous := face.ScoreThreshold()

		restore, err := w.useMigrationDetector()
		require.NoError(t, err)
		require.NotNil(t, restore)

		assert.Equal(t, c.FaceMigrateScore(), face.ScoreThreshold())

		restore()

		assert.Equal(t, previous, face.ScoreThreshold())
	})
	t.Run("KeepsAConfiguredScore", func(t *testing.T) {
		// FACE_SCORE is a decision rather than a calibration, so the migration must not overrule
		// it the way it overrules the detector's own cutoff.
		previous := face.ScoreThreshold()
		options := c.Options()
		configured := options.FaceScore
		options.FaceScore = 55
		t.Cleanup(func() { options.FaceScore = configured })

		restore, err := w.useMigrationDetector()
		require.NoError(t, err)

		assert.Equal(t, 55.0, face.ScoreThreshold())

		restore()

		assert.Equal(t, previous, face.ScoreThreshold())
	})
	t.Run("FollowsFaceMigrateScore", func(t *testing.T) {
		// The floor has to be tunable without a rebuild: it is the value the preview is
		// collecting data on, and a Docker image build per experiment is not a feedback loop.
		previous := face.ScoreThreshold()
		options := c.Options()
		configured := options.FaceMigrateScore
		options.FaceMigrateScore = 25
		t.Cleanup(func() { options.FaceMigrateScore = configured })

		restore, err := w.useMigrationDetector()
		require.NoError(t, err)

		assert.Equal(t, 25.0, face.ScoreThreshold())
		assert.InDelta(t, 0.25, float64(face.ActiveEngineSettings().ONNX.ScoreThreshold), 0.0001)

		restore()

		assert.Equal(t, previous, face.ScoreThreshold())
	})
	t.Run("KeepsADisabledScore", func(t *testing.T) {
		// -1 switches the cutoff off, which is as much a decision as a number is. Treating it
		// as unset re-imposed a floor of 9 on an operator who had removed one.
		previous := face.ScoreThreshold()
		options := c.Options()
		configured := options.FaceScore
		options.FaceScore = -1
		t.Cleanup(func() { options.FaceScore = configured })
		// FACE_MIGRATE_SCORE is unset, so the decision FACE_SCORE records carries into the run.

		restore, err := w.useMigrationDetector()
		require.NoError(t, err)

		assert.Equal(t, face.NoScoreThreshold, face.ScoreThreshold())

		restore()

		assert.Equal(t, previous, face.ScoreThreshold())
	})
	t.Run("MovesTheDetectionSessionToo", func(t *testing.T) {
		// The cutoff lives in the inference session as well as in the filter Detect applies
		// afterwards, so a run that moved only the second would have the first undo it.
		restore, err := w.useMigrationDetector()
		require.NoError(t, err)
		t.Cleanup(restore)

		settings := face.ActiveEngineSettings()

		assert.InDelta(t, c.FaceMigrateScore()/100, float64(settings.ONNX.ScoreThreshold), 0.0001)
	})
	t.Run("NilWorker", func(t *testing.T) {
		restore, err := (*Faces)(nil).useMigrationDetector()
		require.NoError(t, err)
		require.NotNil(t, restore)
		assert.NotPanics(t, restore)
	})
}

func TestMigrationCropThumbSize(t *testing.T) {
	landscape := &entity.File{FileWidth: 3648, FileHeight: 2736}

	t.Run("SmallestThatSupplies", func(t *testing.T) {
		// Fit1920 delivers 1600 px of this 4:3 picture and Fit2560 delivers 2133.
		assert.Equal(t, thumb.Fit1920, migrationCropThumbSize(landscape, 1600))
		assert.Equal(t, thumb.Fit2560, migrationCropThumbSize(landscape, 1601))
	})
	t.Run("NativeResolution", func(t *testing.T) {
		// Fit4096 holds this picture at its own resolution, which is the most any rendition can
		// supply, so a requirement above it must not name a wider box than indexing would write.
		assert.Equal(t, thumb.Fit4096, migrationCropThumbSize(landscape, 3648))
		assert.Equal(t, thumb.Fit4096, migrationCropThumbSize(landscape, 99000))
	})
	t.Run("SmallOriginal", func(t *testing.T) {
		assert.Equal(t, thumb.Fit720, migrationCropThumbSize(&entity.File{FileWidth: 600, FileHeight: 400}, 99000))
	})
	t.Run("BoundedAtTheMeasuredRung", func(t *testing.T) {
		// A 24 MP portrait is held at its own resolution only by Fit15360, which nothing else
		// writes, refreshes or purges - and a face gains nothing measurable above Fit4096.
		portrait := &entity.File{FileWidth: 4000, FileHeight: 6000}

		assert.Equal(t, thumb.Fit15360, thumb.FitBounds(image.Rect(0, 0, 4000, 6000)).Name)
		assert.Equal(t, facesMigrateThumbLimit, migrationCropThumbSize(portrait, 99000))
		assert.Equal(t, facesMigrateThumbLimit, migrationCropThumbSize(&entity.File{FileWidth: 20000, FileHeight: 13000}, 99000))
	})
}

// TestMigrationCropCoverage covers the pre-flight that tells an operator, before the prompt,
// whether the thumbnails can supply the crops this run takes. A marker embedded from an upscaled
// crop is indistinguishable from one that was not, so the alternative is repeating the migration.
func TestMigrationCropCoverage(t *testing.T) {
	c := newMigrateTestConfig(t, "migratecoverage")
	w := NewFaces(c)

	restore := thumb.SizeCached
	t.Cleanup(func() { thumb.SizeCached = restore })

	// A 4:3 landscape original: Fit1920 fits it to 1600x1200, so the box height decides what the
	// rendition delivers and the 1920 in its name does not.
	file := &entity.File{
		FileUID:    rnd.GenerateUID('f'),
		PhotoUID:   rnd.GenerateUID('p'),
		FileHash:   "7a7d777777777777777777777777777777777777",
		FileName:   "coverage/landscape.jpg",
		FileRoot:   entity.RootOriginals,
		FileWidth:  3648,
		FileHeight: 2736,
	}
	require.NoError(t, entity.Db().Create(file).Error)

	// The crops are requested at 160 px, so these markers ask for 320, 2667, 3286 and 8000 px of
	// source width.
	for _, mw := range []float32{0.5, 0.06, 0.0487, 0.02} {
		require.NoError(t, entity.Db().Create(&entity.Marker{
			MarkerUID:  rnd.GenerateUID('m'),
			FileUID:    file.FileUID,
			MarkerType: entity.MarkerFace,
			W:          mw,
			H:          mw,
		}).Error)
	}

	t.Run("NoCachedRendition", func(t *testing.T) {
		// Nothing is cached yet, and a file with no rendition at all is cropped from the original
		// instead, so there is no shortfall to report.
		thumb.SizeCached = 4096

		widest, counts, err := w.migrationCropCoverage(face.ModelSFace)

		require.NoError(t, err)
		assert.Zero(t, widest.Width)
		assert.Zero(t, counts.Total)
	})
	t.Run("MeasuresTheCacheNotTheLimit", func(t *testing.T) {
		// The limit says 4096 while the cache was written at 1920, which is what raising the
		// setting without running "photoprism thumbs" leaves behind. Reading the limit here would
		// report full coverage while every crop still comes from the 1920 renditions.
		thumb.SizeCached = 4096
		cacheThumbSizes(t, c, file, thumb.Fit1920)

		widest, counts, err := w.migrationCropCoverage(face.ModelSFace)

		require.NoError(t, err)
		assert.Equal(t, thumb.Fit1920, widest.Name)
		assert.Equal(t, 4, counts.Total)
		assert.Equal(t, 1, counts.FullDetail)
		assert.Equal(t, 2, counts.Upscaled, "two markers need more than the 1600px this box delivers")
		assert.Equal(t, 1, counts.SourceTooSmall)
	})
	t.Run("RenditionsWiderThanTheLimit", func(t *testing.T) {
		// The other direction: the cache holds renditions the limit no longer pre-generates, and
		// the crop path reads them, so there is nothing left to forecast.
		thumb.SizeCached = 1920
		cacheThumbSizes(t, c, file, thumb.Fit4096)

		widest, counts, err := w.migrationCropCoverage(face.ModelSFace)

		require.NoError(t, err)
		assert.Equal(t, thumb.Fit4096, widest.Name)
		assert.Equal(t, 3, counts.FullDetail)
		assert.Zero(t, counts.Upscaled)
		assert.Equal(t, 1, counts.SourceTooSmall, "an original too small for the crop is not a cache problem")
	})
}

// cacheThumbSizes writes the thumbnail ladder for a file up to and including the named size, so a
// test can state what the cache holds rather than what the configured limit would generate.
func cacheThumbSizes(t *testing.T, c *config.Config, file *entity.File, upTo thumb.Name) {
	t.Helper()

	// Naming a rendition is refused above the configured limit, and what is being staged here is
	// a cache that was written under a different one.
	cached := thumb.SizeCached
	thumb.SizeCached = 15360
	defer func() { thumb.SizeCached = cached }()

	bounds := image.Rect(0, 0, file.FileWidth, file.FileHeight)

	for _, size := range crop.UsableSizes() {
		if thumb.Skip(size, bounds) {
			continue
		}

		name, err := size.FileName(file.FileHash, c.ThumbCachePath())
		require.NoError(t, err)
		require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, 8, 8)), name))

		if size.Name == upTo {
			return
		}
	}

	t.Fatalf("thumbnail size %s is not generated for a %dx%d picture", upTo, file.FileWidth, file.FileHeight)
}

// TestFaces_cacheMigrationCropThumb covers the rendition a migration renders for itself when the
// cache holds none wide enough, which is what it does instead of embedding from upscaled pixels
// and leaving the operator to repeat the whole run.
func TestFaces_cacheMigrationCropThumb(t *testing.T) {
	c := newMigrateTestConfig(t, "migraterender")
	w := NewFaces(c)

	cached, onDemand := thumb.SizeCached, thumb.SizeOnDemand
	t.Cleanup(func() { thumb.SizeCached, thumb.SizeOnDemand = cached, onDemand })

	// Below what the crops need, which is the configuration this exists for: what indexing wrote
	// is all the cache has, and raising the limit regenerates nothing.
	thumb.SizeCached, thumb.SizeOnDemand = 720, 720

	file := newRenderTestFile(t, c, "4a4d444444444444444444444444444444444444", 2000, 1500)

	// 160/0.1 asks for 1600 px, which is what Fit1920 delivers for this 4:3 picture and five
	// times what the 720 px rendition on disk holds.
	markers := entity.Markers{{W: 0.1, H: 0.1}}

	t.Run("RefusedAtTheOrdinaryLimit", func(t *testing.T) {
		// The negative control for the case below: naming a rendition above the limit is refused,
		// so without the lift a migration would keep the upscaled crop - and has to say so.
		rendered, err := w.cacheMigrationCropThumb(file, markers, 160)

		assert.False(t, rendered)
		assert.Error(t, err)
	})

	defer useMigrationThumbSizes()()

	t.Run("Renders", func(t *testing.T) {
		rendered, err := w.cacheMigrationCropThumb(file, markers, 160)
		require.NoError(t, err)
		require.True(t, rendered)

		// Under the hash the index recorded, which is where the crop path looks for it.
		assert.True(t, crop.CachedSizeExists(thumb.Sizes[thumb.Fit1920], file.FileHash, c.ThumbCachePath()))

		// The point of writing it: the selection that a crop goes through has to choose it, or
		// the run rendered a file and embedded from the narrow one anyway.
		area := crop.Area{Name: "face", X: 0.1, Y: 0.1, W: 0.1, H: 0.1}
		size := crop.Size{Width: 160, Height: 160, Options: crop.DefaultOptions}

		selected, err := crop.ThumbFileName(file.FileHash, area, size, c.ThumbCachePath())
		require.NoError(t, err)
		assert.Contains(t, selected, "_1920x1200_fit.jpg")
	})
	t.Run("NotAgain", func(t *testing.T) {
		rendered, err := w.cacheMigrationCropThumb(file, markers, 160)

		assert.NoError(t, err)
		assert.False(t, rendered)
	})
	t.Run("AlreadyCovered", func(t *testing.T) {
		rendered, err := w.cacheMigrationCropThumb(file, entity.Markers{{W: 1}}, 160)

		assert.NoError(t, err)
		assert.False(t, rendered)
	})
	t.Run("SourceTooSmall", func(t *testing.T) {
		// The original holds less than the crop asks for, so the rendition it already has is the
		// best there is: comparing against the request instead would re-render on every run.
		small := newRenderTestFile(t, c, "4a4d444444444444444444444444444444444446", 600, 400)

		rendered, err := w.cacheMigrationCropThumb(small, markers, 160)

		assert.NoError(t, err)
		assert.False(t, rendered)
	})
	t.Run("ModifiedSinceIndexing", func(t *testing.T) {
		// The only writer that renders under a hash it did not compute: bytes that are not the
		// ones the hash names would be written beside the detection thumbnail of the picture they
		// replaced, and a crop taken across the two describes neither.
		replaced := newRenderTestFile(t, c, "4a4d444444444444444444444444444444444448", 2000, 1500)
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).
			Where("file_uid = ?", replaced.FileUID).
			UpdateColumn("file_size", 4096).Error)
		replaced.FileSize = 4096

		rendered, err := w.cacheMigrationCropThumb(replaced, markers, 160)

		assert.NoError(t, err, "a file that changed is not a fault, so it is not reported as one")
		assert.False(t, rendered)
		assert.False(t, crop.CachedSizeExists(thumb.Sizes[thumb.Fit1920], replaced.FileHash, c.ThumbCachePath()))
	})
	t.Run("WithoutDimensions", func(t *testing.T) {
		// Which rendition would help cannot be worked out, and the coverage report leaves such a
		// marker out as well.
		rendered, err := w.cacheMigrationCropThumb(&entity.File{FileHash: file.FileHash}, markers, 160)

		assert.NoError(t, err)
		assert.False(t, rendered)
	})
	t.Run("UnreadableFile", func(t *testing.T) {
		missing := &entity.File{
			FileHash:   "4a4d444444444444444444444444444444444445",
			FileName:   "coverage/not-here.jpg",
			FileRoot:   entity.RootOriginals,
			FileWidth:  4000,
			FileHeight: 3000,
		}

		// Counted and reported by the caller, which is what makes an unwritable cache visible.
		rendered, err := w.cacheMigrationCropThumb(missing, markers, 160)

		assert.False(t, rendered)
		assert.Error(t, err)
	})
	t.Run("NilWorker", func(t *testing.T) {
		rendered, err := (*Faces)(nil).cacheMigrationCropThumb(file, markers, 160)

		assert.NoError(t, err)
		assert.False(t, rendered)
	})
}

// newRenderTestFile writes an original of the given size with only its smallest rendition cached,
// which is the state a library indexed at a lower thumbnail limit is in.
func newRenderTestFile(t *testing.T, c *config.Config, hash string, width, height int) *entity.File {
	t.Helper()

	file := &entity.File{
		FileUID:    rnd.GenerateUID('f'),
		PhotoUID:   rnd.GenerateUID('p'),
		FileHash:   hash,
		FileName:   "coverage/" + hash + ".jpg",
		FileRoot:   entity.RootOriginals,
		FileWidth:  width,
		FileHeight: height,
	}

	require.NoError(t, entity.Db().Create(file).Error)

	originalName := FileName(file.FileRoot, file.FileName)
	require.NoError(t, fs.MkdirAll(filepath.Dir(originalName)))
	require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, width, height)), originalName))

	name, err := thumb.Sizes[thumb.Fit720].FileName(hash, c.ThumbCachePath())
	require.NoError(t, err)
	fitted, _ := thumb.Sizes[thumb.Fit720].Fitted(width, height)
	require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, fitted, fitted)), name))

	return file
}

// TestFaces_insufficientStorage covers the guard that stops a run which cannot write. Its crops
// would be taken from whatever the cache holds, and nothing in the resulting vectors records that.
func TestFaces_insufficientStorage(t *testing.T) {
	t.Run("Sufficient", func(t *testing.T) {
		assert.False(t, NewFaces(config.NewMinimalTestConfig(t.TempDir())).insufficientStorage())
	})
	t.Run("QuotaReached", func(t *testing.T) {
		// Reading the quota needs a database, which is also what makes this the state the run has
		// to refuse in: the volume it would write renditions to is the one that is full.
		oldCfg := Config()
		c := config.NewMinimalTestConfigWithDb("faces_quota", t.TempDir())

		t.Cleanup(func() {
			_ = c.CloseDb()

			if oldCfg != nil {
				oldCfg.RegisterDb()
			}
		})

		c.Options().FilesQuota = 1

		assert.True(t, NewFaces(c).insufficientStorage())
	})
	t.Run("NilWorker", func(t *testing.T) {
		assert.False(t, (*Faces)(nil).insufficientStorage())
	})
}

// TestUseMigrationThumbSizes covers the limit a migration lifts. The on-demand limit protects a
// search results page from rendering hundreds of thumbnails at once, which a batch run in a
// terminal does not do - and leaving it in force would refuse the one rendition a crop needs.
func TestUseMigrationThumbSizes(t *testing.T) {
	cached, onDemand := thumb.SizeCached, thumb.SizeOnDemand
	t.Cleanup(func() { thumb.SizeCached, thumb.SizeOnDemand = cached, onDemand })

	thumb.SizeCached, thumb.SizeOnDemand = 720, 720
	widest := crop.UsableSizes()[len(crop.UsableSizes())-1]

	restore := useMigrationThumbSizes()

	assert.GreaterOrEqual(t, thumb.MaxSize(), max(widest.Width, widest.Height))
	assert.Equal(t, 720, thumb.SizeCached, "what indexing pre-generates must not change")

	restore()

	assert.Equal(t, 720, thumb.SizeOnDemand)
	assert.Equal(t, 720, thumb.SizeCached)
}

// TestThumbSizeGenerated covers the check that tells a cache written at a smaller limit from one
// whose widest renditions were never generated because the sources are smaller than the box.
func TestThumbSizeGenerated(t *testing.T) {
	thumbPath := t.TempDir()
	large := query.FaceMigrationSampleFile{FileHash: "8a8d888888888888888888888888888888888888", FileWidth: 3648, FileHeight: 2736}
	small := query.FaceMigrationSampleFile{FileHash: "9a9d999999999999999999999999999999999999", FileWidth: 600, FileHeight: 400}

	cached := thumb.SizeCached
	thumb.SizeCached = 15360
	t.Cleanup(func() { thumb.SizeCached = cached })

	write := func(t *testing.T, f query.FaceMigrationSampleFile, name thumb.Name) {
		t.Helper()
		fileName, err := thumb.Sizes[name].FileName(f.FileHash, thumbPath)
		require.NoError(t, err)
		require.NoError(t, thumb.Save(image.NewNRGBA(image.Rect(0, 0, 8, 8)), fileName))
	}

	files := []query.FaceMigrationSampleFile{large, small}

	t.Run("Missing", func(t *testing.T) {
		assert.False(t, thumbSizeGenerated(thumb.Sizes[thumb.Fit720], files, thumbPath))
	})
	t.Run("Present", func(t *testing.T) {
		write(t, large, thumb.Fit720)
		write(t, small, thumb.Fit720)

		assert.True(t, thumbSizeGenerated(thumb.Sizes[thumb.Fit720], files, thumbPath))
	})
	t.Run("SkippedForEveryFile", func(t *testing.T) {
		// No sampled picture is large enough to be given this rendition, so it says nothing about
		// the cache and must not extend the ladder past the size that holds them at full size.
		assert.False(t, thumbSizeGenerated(thumb.Sizes[thumb.Fit15360], files, thumbPath))
	})
	t.Run("SkippedForTheSmallFileOnly", func(t *testing.T) {
		// The small picture is never given a 1920 rendition, so only the large one decides.
		assert.False(t, thumbSizeGenerated(thumb.Sizes[thumb.Fit1920], files, thumbPath))

		write(t, large, thumb.Fit1920)

		assert.True(t, thumbSizeGenerated(thumb.Sizes[thumb.Fit1920], files, thumbPath))
	})
	t.Run("NothingToSample", func(t *testing.T) {
		assert.False(t, thumbSizeGenerated(thumb.Sizes[thumb.Fit720], nil, thumbPath))
	})
}

// TestFaces_migrationThumbSize covers the fallback for a library with nothing to sample, which is
// the only case the configured limit still answers.
func TestFaces_migrationThumbSize(t *testing.T) {
	restore := thumb.SizeCached
	t.Cleanup(func() { thumb.SizeCached = restore })
	thumb.SizeCached = 2560

	t.Run("NoSample", func(t *testing.T) {
		w := NewFaces(config.NewMinimalTestConfig(t.TempDir()))

		assert.Equal(t, thumb.Fit2560, w.migrationThumbSize(nil).Name)
	})
	t.Run("NilWorker", func(t *testing.T) {
		assert.Equal(t, thumb.Fit2560, (*Faces)(nil).migrationThumbSize(nil).Name)
	})
}

// TestFacesRunResult_Moved covers the predicate the settle loop terminates on. It must not read
// FacesOptions.Force, which a migration's pass sets by construction, and Recognized alone is not
// work: a marker recognized without being updated changed nothing a later pass can build on.
func TestFacesRunResult_Moved(t *testing.T) {
	t.Run("Nothing", func(t *testing.T) {
		assert.False(t, facesRunResult{}.Moved())
	})
	t.Run("RecognizedOnly", func(t *testing.T) {
		assert.False(t, facesRunResult{Recognized: 9791}.Moved())
	})
	t.Run("EachKindOfWork", func(t *testing.T) {
		assert.True(t, facesRunResult{Subjects: 1}.Moved())
		assert.True(t, facesRunResult{Resolved: 1}.Moved())
		assert.True(t, facesRunResult{Merged: 1}.Moved())
		assert.True(t, facesRunResult{Added: 1}.Moved())
		assert.True(t, facesRunResult{Retried: 1}.Moved())
		assert.True(t, facesRunResult{Named: 1}.Moved())
		assert.True(t, facesRunResult{Updated: 1}.Moved())
	})
	t.Run("AssignedOnly", func(t *testing.T) {
		// A pass that only propagated subjects from clusters that already carry one writes
		// subj_uid without touching Updated, and the markers it moved are work.
		assert.True(t, facesRunResult{Assigned: 1, Recognized: 9791}.Moved())
	})
	t.Run("MatchesTheMatchPredicate", func(t *testing.T) {
		// The two must not diverge: this is the same question the pass logs by.
		for _, r := range []facesRunResult{{}, {Updated: 1}, {Assigned: 1}, {Updated: 1, Assigned: 1}} {
			matches := FacesMatchResult{Updated: int64(r.Updated), Assigned: int64(r.Assigned)}
			assert.Equal(t, matches.MovedSubjects(), r.Moved())
		}
	})
}

// TestSettleFaceClusters covers the loop a migration runs after replacing the clusters: a pass
// evaluates collisions and merges before it clusters, so the clusters it adds defer their own and
// one pass is never a fixed point.
func TestSettleFaceClusters(t *testing.T) {
	t.Run("StopsWhenNothingMoved", func(t *testing.T) {
		// The shape a real run has: work falls off sharply and the last pass is a no-op.
		moved := []int{12395, 5195, 139, 0}
		rounds := 0

		err := settleFaceClusters(8, func(round int) (facesRunResult, error) {
			assert.Equal(t, rounds+1, round, "the round number counts from one")
			rounds++

			return facesRunResult{Updated: moved[rounds-1]}, nil
		})

		require.NoError(t, err)
		assert.Equal(t, 4, rounds, "it stops on the pass that moved nothing, not before")
	})
	t.Run("StopsAtTheCap", func(t *testing.T) {
		// A pass that keeps finding work must not hold the migration lock indefinitely.
		rounds := 0

		err := settleFaceClusters(3, func(int) (facesRunResult, error) {
			rounds++
			return facesRunResult{Updated: 1}, nil
		})

		require.NoError(t, err)
		assert.Equal(t, 3, rounds)
	})
	t.Run("ReturnsTheFirstError", func(t *testing.T) {
		rounds := 0

		err := settleFaceClusters(4, func(int) (facesRunResult, error) {
			rounds++
			return facesRunResult{Updated: 1}, fmt.Errorf("clustering failed")
		})

		require.Error(t, err)
		assert.Equal(t, 1, rounds, "a failed pass is not retried here")
	})
	t.Run("NoRounds", func(t *testing.T) {
		assert.NoError(t, settleFaceClusters(0, func(int) (facesRunResult, error) {
			t.Fatal("must not run")
			return facesRunResult{}, nil
		}))
	})
}

func TestLiftsRejection(t *testing.T) {
	vector := face.Embeddings{{0.1, 0.2, 0.3, 0.4}}.JSON()
	rejected := func(model string, emb []byte) entity.Marker {
		return entity.Marker{MarkerType: entity.MarkerFace, SubjSrc: entity.SrcManual, EmbedModel: model, EmbeddingsJSON: emb}
	}

	t.Run("OtherModel", func(t *testing.T) {
		assert.True(t, liftsRejection(rejected(face.ModelSFace, vector), face.ModelFaceNet))
	})
	t.Run("LegacyFaceNet", func(t *testing.T) {
		assert.True(t, liftsRejection(rejected("", vector), face.ModelSFace))
	})
	t.Run("SameModel", func(t *testing.T) {
		assert.False(t, liftsRejection(rejected(face.ModelFaceNet, vector), face.ModelFaceNet))
	})
	t.Run("NoVector", func(t *testing.T) {
		assert.False(t, liftsRejection(rejected("", nil), face.ModelSFace))
	})
	t.Run("NotRejected", func(t *testing.T) {
		m := rejected(face.ModelSFace, vector)
		m.SubjSrc = entity.SrcAuto
		assert.False(t, liftsRejection(m, face.ModelFaceNet))
	})
}
