package query

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
)

func TestPurgeOrphans(t *testing.T) {
	fileName := "hd89e5yhb8p9h.jpg"

	if err := entity.AddDuplicate(
		fileName,
		entity.RootOriginals,
		"2cad9168fa6acc5c5c2965ddf6ec465ca42fd811",
		661858,
		time.Date(2019, 3, 6, 2, 6, 51, 0, time.UTC).Unix(),
	); err != nil {
		t.Fatal(err)
	}

	if err := PurgeOrphans(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Create(entity.CameraFixtures.Pointer("canon-eos-5d")).Error)
		require.NoError(t, UnscopedDb().Create(entity.CameraFixtures.Pointer("canon-eos-7d")).Error)
		require.NoError(t, UnscopedDb().Create(entity.CameraFixtures.Pointer("apple-iphone-6")).Error)
		require.NoError(t, UnscopedDb().Create(entity.FileFixtures.Pointer("FileWithoutPhoto.mp4")).Error)
		require.NoError(t, UnscopedDb().Create(entity.LensFixtures.Pointer("4-37")).Error)
		entity.RegenerateIndexForPhotoIDs([]uint{entity.FileFixtures.Get("FileWithoutPhoto.mp4").PhotoID})
	})
}

func TestPurgeOrphanFiles(t *testing.T) {
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Create(entity.FileFixtures.Pointer("FileWithoutPhoto.mp4")).Error)
		entity.RegenerateIndexForPhotoIDs([]uint{entity.FileFixtures.Get("FileWithoutPhoto.mp4").PhotoID})
	})
	files, err := OrphanFiles()

	if err != nil {
		t.Fatal(err)
	}

	assert.IsType(t, entity.Files{}, files)

	t.Logf("%d oprhan files: %#v", len(files), files)

	if count, err := PurgeOrphanFiles(); err != nil {
		t.Fatal(err)
	} else if l := len(files); l != count {
		t.Errorf("found and removed files must match: %d <> %d", l, count)
	} else {
		t.Logf("removed %d orphan files", count)
	}

	if result, err := OrphanFiles(); err != nil {
		t.Fatal(err)
	} else if len(result) != 0 {
		t.Errorf("there should be no more orphan files")
	}
}

func TestPurgeFileDuplicates(t *testing.T) {
	fileName := "hd89e5yhb8p9h.jpg"

	if err := entity.AddDuplicate(
		fileName,
		entity.RootOriginals,
		"2cad9168fa6acc5c5c2965ddf6ec465ca42fd811",
		661858,
		time.Date(2019, 3, 6, 2, 6, 51, 0, time.UTC).Unix(),
	); err != nil {
		t.Fatal(err)
	}

	d := &entity.Duplicate{FileName: fileName, FileRoot: entity.RootOriginals}

	if err := d.Find(); err != nil {
		t.Fatal(err)
	}

	err := PurgeOrphanDuplicates()

	assert.NoError(t, err)

	dp := &entity.Duplicate{FileName: fileName, FileRoot: entity.RootOriginals}

	if err := dp.Find(); err == nil {
		t.Fatalf("duplicate should be removed: %+v", dp)
	}
}

func TestPurgeUnusedCountries(t *testing.T) {
	if err := PurgeOrphanCountries(); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeUnusedCameras(t *testing.T) {
	added, created, err := entity.AddCamera("Minolta", "X-700")
	assert.NoError(t, err)
	assert.True(t, created)
	orphan := entity.FirstOrCreateCamera(entity.NewCamera("Minolta", "XD-7"))
	assert.NotZero(t, orphan.ID)
	t.Cleanup(func() {
		entity.FlushCameraCache()
		require.NoError(t, UnscopedDb().Delete(&entity.Camera{}, "id IN (?)", []uint{added.ID, orphan.ID}).Error)
		require.NoError(t, UnscopedDb().Create(entity.CameraFixtures.Pointer("canon-eos-5d")).Error)
		require.NoError(t, UnscopedDb().Create(entity.CameraFixtures.Pointer("canon-eos-7d")).Error)
		require.NoError(t, UnscopedDb().Create(entity.CameraFixtures.Pointer("apple-iphone-6")).Error)
	})

	if err = PurgeOrphanCameras(); err != nil {
		t.Fatal(err)
	}

	// Orphans are removed unless they have been added manually.
	var count int64
	assert.NoError(t, UnscopedDb().Model(&entity.Camera{}).Where("id = ?", added.ID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	assert.NoError(t, UnscopedDb().Model(&entity.Camera{}).Where("id = ?", orphan.ID).Count(&count).Error)
	assert.EqualValues(t, 0, count)
}

func TestPurgeUnusedLenses(t *testing.T) {
	added, created, err := entity.AddLens("Helios", "44-2 58mm f/2")
	assert.NoError(t, err)
	assert.True(t, created)
	orphan := entity.FirstOrCreateLens(entity.NewLens("Helios", "44M-4 58mm f/2"))
	assert.NotZero(t, orphan.ID)
	t.Cleanup(func() {
		entity.FlushLensCache()
		require.NoError(t, UnscopedDb().Delete(&entity.Lens{}, "id IN (?)", []uint{added.ID, orphan.ID}).Error)
		require.NoError(t, UnscopedDb().Create(entity.LensFixtures.Pointer("4-37")).Error)
	})

	if err = PurgeOrphanLenses(); err != nil {
		t.Fatal(err)
	}

	// Orphans are removed unless they have been added manually.
	var count int64
	assert.NoError(t, UnscopedDb().Model(&entity.Lens{}).Where("id = ?", added.ID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	assert.NoError(t, UnscopedDb().Model(&entity.Lens{}).Where("id = ?", orphan.ID).Count(&count).Error)
	assert.EqualValues(t, 0, count)
}

func TestResetMissingCameras(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo := entity.Photo{}
		assert.NoError(t, UnscopedDb().Order("id").First(&photo).Error)
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("camera_id", photo.CameraID).Error)
		})

		// Point the picture at a camera that does not exist, as a deletion by another process may leave it.
		assert.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("camera_id", 999999999).Error)

		count, err := ResetMissingCameras()
		assert.NoError(t, err)
		assert.EqualValues(t, int64(1), count)

		found := entity.Photo{}
		assert.NoError(t, UnscopedDb().First(&found, "id = ?", photo.ID).Error)
		assert.Equal(t, entity.UnknownCamera.ID, found.CameraID)

		// Existing references are left unchanged.
		count, err = ResetMissingCameras()
		assert.NoError(t, err)
		assert.EqualValues(t, int64(0), count)
	})
	t.Run("Uninitialized", func(t *testing.T) {
		photo := entity.Photo{}
		assert.NoError(t, UnscopedDb().Order("id").First(&photo).Error)
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("camera_id", photo.CameraID).Error)
		})
		assert.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("camera_id", 999999999).Error)

		prev := entity.UnknownCamera
		t.Cleanup(func() { entity.UnknownCamera = prev })
		entity.UnknownCamera.ID = 0

		// Without the placeholder ID, the missing reference must be left as is rather than set to 0.
		count, err := ResetMissingCameras()
		assert.NoError(t, err)
		assert.EqualValues(t, int64(0), count)

		found := entity.Photo{}
		assert.NoError(t, UnscopedDb().First(&found, "id = ?", photo.ID).Error)
		assert.Equal(t, uint(999999999), found.CameraID)
	})
}

func TestResetMissingLenses(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo := entity.Photo{}
		assert.NoError(t, UnscopedDb().Order("id").First(&photo).Error)
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("lens_id", photo.LensID).Error)
		})

		// Point the picture at a lens that does not exist, as a deletion by another process may leave it.
		assert.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("lens_id", 999999999).Error)

		count, err := ResetMissingLenses()
		assert.NoError(t, err)
		assert.EqualValues(t, int64(1), count)

		found := entity.Photo{}
		assert.NoError(t, UnscopedDb().First(&found, "id = ?", photo.ID).Error)
		assert.Equal(t, entity.UnknownLens.ID, found.LensID)

		// Existing references are left unchanged.
		count, err = ResetMissingLenses()
		assert.NoError(t, err)
		assert.EqualValues(t, int64(0), count)
	})
	t.Run("Uninitialized", func(t *testing.T) {
		photo := entity.Photo{}
		assert.NoError(t, UnscopedDb().Order("id").First(&photo).Error)
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("lens_id", photo.LensID).Error)
		})
		assert.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("lens_id", 999999999).Error)

		prev := entity.UnknownLens
		t.Cleanup(func() { entity.UnknownLens = prev })
		entity.UnknownLens.ID = 0

		// Without the placeholder ID, the missing reference must be left as is rather than set to 0.
		count, err := ResetMissingLenses()
		assert.NoError(t, err)
		assert.EqualValues(t, int64(0), count)

		found := entity.Photo{}
		assert.NoError(t, UnscopedDb().First(&found, "id = ?", photo.ID).Error)
		assert.Equal(t, uint(999999999), found.LensID)
	})
}
