package query

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestPhotoByID validates photo query behavior.
func TestPhotoByID(t *testing.T) {
	t.Run("PhotoFound", func(t *testing.T) {
		result, err := PhotoByID(1000000)
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 2790, result.PhotoYear)
	})
	t.Run("NoPhotoFound", func(t *testing.T) {
		result, err := PhotoByID(99999)
		assert.Error(t, err, "record not found")
		t.Log(result)
	})
}

// TestPhotoByUID validates photo query behavior.
func TestPhotoByUID(t *testing.T) {
	t.Run("PhotoFound", func(t *testing.T) {
		result, err := PhotoByUID("ps6sg6be2lvl0y12")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "Reunion", result.PhotoTitle)
	})
	t.Run("NoPhotoFound", func(t *testing.T) {
		result, err := PhotoByUID("99999")
		assert.Error(t, err, "record not found")
		t.Log(result)
	})
}

// TestPreloadPhotoByUID validates photo query behavior.
func TestPreloadPhotoByUID(t *testing.T) {
	t.Run("PhotoFound", func(t *testing.T) {
		result, err := PhotoPreloadByUID("ps6sg6be2lvl0y12")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "Reunion", result.PhotoTitle)
	})
	t.Run("NoPhotoFound", func(t *testing.T) {
		result, err := PhotoPreloadByUID("99999")
		assert.Error(t, err, "record not found")
		t.Log(result)
	})
}

func TestPhotoPreloads_DeletedAssociations(t *testing.T) {
	photo := entity.NewPhoto(false)
	require.NoError(t, photo.Save())
	label := entity.NewLabel("Deleted Query Preload "+rnd.GenerateUID('l'), 0)
	require.NoError(t, label.Create())
	require.NoError(t, entity.NewPhotoLabel(photo.ID, label.ID, 10, entity.SrcManual).Create())
	t.Cleanup(func() {
		entity.UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Delete(&entity.Details{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Delete(&photo)
		entity.UnscopedDb().Delete(label)
	})
	require.NoError(t, entity.UnscopedDb().Model(label).UpdateColumn("deleted_at", entity.Now()).Error)

	camera := entity.NewCamera("Deleted Preload", "Camera "+rnd.GenerateUID('c'))
	require.NoError(t, entity.UnscopedDb().Create(camera).Error)
	lens := entity.NewLens("Deleted Preload", "Lens "+rnd.GenerateUID('l'))
	require.NoError(t, entity.UnscopedDb().Create(lens).Error)
	t.Cleanup(func() {
		entity.UnscopedDb().Delete(camera)
		entity.UnscopedDb().Delete(lens)
	})
	require.NoError(t, entity.UnscopedDb().Model(&photo).UpdateColumns(entity.Values{"camera_id": camera.ID, "lens_id": lens.ID}).Error)
	require.NoError(t, entity.UnscopedDb().Model(camera).UpdateColumn("deleted_at", entity.Now()).Error)
	require.NoError(t, entity.UnscopedDb().Model(lens).UpdateColumn("deleted_at", entity.Now()).Error)

	t.Run("PhotoByID", func(t *testing.T) {
		found, err := PhotoByID(uint64(photo.ID))
		require.NoError(t, err)
		require.Len(t, found.Labels, 1)
		assert.Nil(t, found.Labels[0].Label)
		assert.Nil(t, found.Camera)
		assert.Nil(t, found.Lens)
	})
	t.Run("PhotoByUID", func(t *testing.T) {
		found, err := PhotoByUID(photo.PhotoUID)
		require.NoError(t, err)
		require.Len(t, found.Labels, 1)
		assert.Nil(t, found.Labels[0].Label)
	})
	t.Run("PhotoPreloadByUID", func(t *testing.T) {
		found, err := PhotoPreloadByUID(photo.PhotoUID)
		require.NoError(t, err)
		require.Len(t, found.Labels, 1)
		assert.Nil(t, found.Labels[0].Label)
	})
}

// TestPhotoPreloadByUIDs validates photo query behavior.
func TestPhotoPreloadByUIDs(t *testing.T) {
	t.Run("Multiple", func(t *testing.T) {
		uids := []string{"ps6sg6be2lvl0y12", "ps6sg6be2lvl0y25", "ps6sg6be2lvl0y12"}
		photos, err := PhotoPreloadByUIDs(uids)
		if err != nil {
			t.Fatal(err)
		}

		if len(photos) != 2 {
			t.Fatalf("expected two unique photos, got %d", len(photos))
		}

		photoMap := make(map[string]*entity.Photo, len(photos))
		for _, p := range photos {
			if p == nil {
				continue
			}
			photoMap[p.PhotoUID] = p
		}

		first := photoMap["ps6sg6be2lvl0y12"]
		if first == nil {
			t.Fatalf("expected photo ps6sg6be2lvl0y12 to be preloaded")
		}
		assert.Greater(t, len(first.Files), 0)
		assert.True(t, first.CameraID > 0)

		second := photoMap["ps6sg6be2lvl0y25"]
		if second == nil {
			t.Fatalf("expected photo ps6sg6be2lvl0y25 to be preloaded")
		}
		assert.Greater(t, len(second.Labels), 0)
	})
	t.Run("Empty", func(t *testing.T) {
		photos, err := PhotoPreloadByUIDs(nil)
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 0, len(photos))
	})
}

// TestMissingPhotos validates photo query behavior.
func TestMissingPhotos(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		result, err := MissingPhotos(15, 0)

		if err != nil {
			t.Fatal(err)
		}

		assert.LessOrEqual(t, 1, len(result))
	})
	t.Run("ArchivedNotRemoved", func(t *testing.T) {
		deletedAt := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
		active := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoName: "MissingActive", PhotoQuality: 3}
		archived := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoName: "MissingArchived", PhotoQuality: 3, DeletedAt: entity.DeletedAtTime(deletedAt)}
		removed := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoName: "MissingRemoved", PhotoQuality: -1, DeletedAt: entity.DeletedAtTime(deletedAt)}

		for _, photo := range []*entity.Photo{&active, &archived, &removed} {
			require.NoError(t, UnscopedDb().Create(photo).Error)
		}

		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Where("id IN (?)", []uint{active.ID, archived.ID, removed.ID}).Delete(&entity.Photo{}).Error)
		})

		result, err := MissingPhotos(100000, 0)
		require.NoError(t, err)

		found := make(map[uint]bool, len(result))

		for _, photo := range result {
			found[photo.ID] = true
		}

		assert.True(t, found[active.ID])
		assert.True(t, found[archived.ID])
		assert.False(t, found[removed.ID])
	})
}

// TestArchivedPhotos validates photo query behavior.
func TestArchivedPhotos(t *testing.T) {
	results, err := ArchivedPhotos(15, 0)

	if err != nil {
		t.Fatal(err)
	}

	assert.Equal(t, 1, len(results))

	if len(results) > 1 {
		result := results[0]
		assert.Equal(t, "image", result.PhotoType)
		assert.Equal(t, "ps6sg6be2lvl0y25", result.PhotoUID)
	}
}

func TestArchivedPhotos_Hidden(t *testing.T) {
	hidden := likeTestPhoto(t, "zz-archived-hidden-"+rnd.Base36(6), "photo")
	require.NoError(t, hidden.Update("photo_quality", -1))
	archived := likeTestPhoto(t, "zz-archived-hidden-"+rnd.Base36(6), "photo")
	require.NoError(t, archived.Archive())

	results, err := ArchivedPhotos(1000000, 0)
	require.NoError(t, err)

	uids := results.UIDs()
	assert.Contains(t, uids, archived.PhotoUID)
	assert.NotContains(t, uids, hidden.PhotoUID)
}

// TestPhotosMetadataUpdate validates photo query behavior.
func TestPhotosMetadataUpdate(t *testing.T) {
	// Without a delay, all photos of the library are selected, as the interval ends in the future.
	all, err := PhotosMetadataUpdate(1000, 0, -time.Hour, -time.Hour)
	require.NoError(t, err)
	require.Greater(t, len(all), 5)

	var ids, paged []uint

	for _, photo := range all {
		ids = append(ids, photo.ID)
	}

	assert.True(t, slices.IsSorted(ids))

	for afterID := uint(0); len(paged) <= len(ids); afterID = paged[len(paged)-1] {
		page, pageErr := PhotosMetadataUpdate(4, afterID, -time.Hour, -time.Hour)
		require.NoError(t, pageErr)

		if len(page) == 0 {
			break
		}

		assert.LessOrEqual(t, len(page), 4)

		for _, photo := range page {
			paged = append(paged, photo.ID)
		}
	}

	assert.Equal(t, ids, paged)

	// Photos that were updated recently are not selected.
	recent, err := PhotosMetadataUpdate(1000, 0, 100*365*24*time.Hour, -time.Hour)
	require.NoError(t, err)
	assert.Empty(t, recent)
}

// TestOrphanPhotos validates photo query behavior.
func TestOrphanPhotos(t *testing.T) {
	result, err := OrphanPhotos()

	if err != nil {
		t.Fatal(err)
	}

	assert.IsType(t, entity.Photos{}, result)
}

// TestFixPrimaries validates photo query behavior.
func TestFixPrimaries(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		err := FixPrimaries()
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("PromotesPresentFileWhenPrimaryDeleted", func(t *testing.T) {
		taken := time.Date(2017, 5, 5, 12, 0, 0, 0, time.UTC)
		p := entity.Photo{
			PhotoUID:        rnd.GenerateUID(entity.PhotoUID),
			PhotoType:       entity.MediaImage,
			TakenAt:         taken,
			TakenAtLocal:    taken,
			TakenSrc:        entity.SrcMeta,
			PhotoName:       "fixprim-" + rnd.GenerateUID(entity.PhotoUID),
			PhotoQuality:    -1,
			PhotoResolution: 3,
		}
		if err := Db().Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		defer func() {
			require.NoError(t, UnscopedDb().Delete(&p).Error)
		}()
		// Primary file that has since been soft-deleted but still carries the primary flag.
		deletedPrimary := entity.File{
			PhotoID:     p.ID,
			PhotoUID:    p.PhotoUID,
			FileUID:     rnd.GenerateUID(entity.FileUID),
			FileName:    "fixprim/" + p.PhotoUID + "-old.jpg",
			FileRoot:    entity.RootOriginals,
			FileHash:    rnd.GenerateUID(entity.FileUID),
			FilePrimary: true,
			FileType:    "jpg",
			DeletedAt:   entity.DeletedAtTime(*entity.TimeStamp()),
		}
		if err := Db().Create(&deletedPrimary).Error; err != nil {
			t.Fatal(err)
		}
		defer func() {
			require.NoError(t, UnscopedDb().Delete(&deletedPrimary).Error)
		}()
		// Present preview file that is not yet flagged primary.
		present := entity.File{
			PhotoID:  p.ID,
			PhotoUID: p.PhotoUID,
			FileUID:  rnd.GenerateUID(entity.FileUID),
			FileName: "fixprim/" + p.PhotoUID + ".jpg",
			FileRoot: entity.RootOriginals,
			FileHash: rnd.GenerateUID(entity.FileUID),
			FileType: "jpg",
		}
		if err := Db().Create(&present).Error; err != nil {
			t.Fatal(err)
		}
		defer func() {
			require.NoError(t, UnscopedDb().Delete(&present).Error)
		}()

		if err := FixPrimaries(); err != nil {
			t.Fatal(err)
		}

		var gotFile entity.File
		if err := Db().Where("file_uid = ?", present.FileUID).First(&gotFile).Error; err != nil {
			t.Fatal(err)
		}
		assert.True(t, gotFile.FilePrimary, "present file must be promoted to primary")

		var gotPhoto entity.Photo
		if err := UnscopedDb().Select("photo_quality").Where("photo_uid = ?", p.PhotoUID).First(&gotPhoto).Error; err != nil {
			t.Fatal(err)
		}
		assert.Greater(t, gotPhoto.PhotoQuality, -1, "photo must recover once a valid primary is set")
	})
}

// TestFlagHiddenPhotos validates photo query behavior.
func TestFlagHiddenPhotos(t *testing.T) {
	defer func() {
		for _, photo := range entity.PhotoFixtures {
			require.NoError(t, UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("photo_quality", photo.PhotoQuality).Error)
		}
	}()
	t.Run("Success", func(t *testing.T) {
		// Set photo quality scores to -1 if files are missing.
		if err := FlagHiddenPhotos(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("SuccessWith1000", func(t *testing.T) {
		var checkedTime = time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
		// Load 1000 photos that need to be hidden, in batches so the inserts stay cheap on SQLite.
		photos := make([]entity.Photo, 0, 1000)
		for range 1000 {
			newPhoto := entity.Photo{ // JPG, Geo from metadata, indexed
				//ID:               1000049,
				PhotoUID:         rnd.GenerateUID(entity.PhotoUID),
				TakenAt:          time.Date(2020, 11, 11, 9, 7, 18, 0, time.UTC),
				TakenAtLocal:     time.Date(2020, 11, 11, 9, 7, 18, 0, time.UTC),
				TakenSrc:         entity.SrcMeta,
				PhotoType:        "image",
				TypeSrc:          "",
				PhotoTitle:       "desk\"",
				TitleSrc:         entity.SrcManual,
				PhotoCaption:     "",
				CaptionSrc:       "",
				PhotoPath:        "2000\"/02\"",
				PhotoName:        "SuccessWith1000",
				OriginalName:     "",
				PhotoFavorite:    false,
				PhotoPrivate:     false,
				PhotoScan:        false,
				PhotoPanorama:    false,
				TimeZone:         "America/Mexico_City",
				PlaceSrc:         "meta",
				CellAccuracy:     0,
				PhotoAltitude:    3,
				PhotoLat:         48.519234,
				PhotoLng:         9.057997,
				PhotoCountry:     entity.CellFixtures.Pointer("caravan park").Place.CountryCode(),
				PhotoYear:        2020,
				PhotoMonth:       11,
				PhotoDay:         11,
				PhotoIso:         0,
				PhotoExposure:    "",
				PhotoFocalLength: 0,
				PhotoFNumber:     0,
				PhotoQuality:     5,
				PhotoResolution:  0,
				Camera:           entity.CameraFixtures.Pointer("canon-eos-6d"),
				CameraID:         entity.CameraFixtures.Pointer("canon-eos-6d").ID,
				CameraSerial:     "",
				CameraSrc:        "",
				Lens:             entity.LensFixtures.Pointer("lens-f-380"),
				LensID:           entity.LensFixtures.Pointer("lens-f-380").ID,
				Keywords:         []entity.Keyword{},
				Albums:           []entity.Album{},
				Files:            []entity.File{},
				Labels:           []entity.PhotoLabel{},
				CreatedAt:        time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
				UpdatedAt:        time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC),
				EditedAt:         nil,
				CheckedAt:        &checkedTime,
				PhotoColor:       14,
				PhotoStack:       0,
				PhotoFaces:       0,
			}
			photos = append(photos, newPhoto)
		}
		if err := Db().CreateInBatches(&photos, 250).Error; err != nil {
			t.Fatal(err)
		}
		// Set photo quality scores to -1 if files are missing.
		if err := FlagHiddenPhotos(); err != nil {
			t.Fatal(err)
		}

		var actual int64
		var expected int64 = 1000
		if err := Db().Model(&entity.Photo{}).Where("photo_name = ? AND photo_quality = ?", "SuccessWith1000", -1).Count(&actual).Error; err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, expected, actual)

		if err := UnscopedDb().Where("photo_name = ? AND photo_quality = ?", "SuccessWith1000", -1).Delete(&entity.Photo{}).Error; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("SkipArchived", func(t *testing.T) {
		archivedAt := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
		archived := entity.Photo{
			PhotoUID:     rnd.GenerateUID(entity.PhotoUID),
			PhotoName:    "FlagHiddenArchived",
			PhotoQuality: 3,
			DeletedAt:    entity.DeletedAtTime(archivedAt),
		}
		active := entity.Photo{
			PhotoUID:     rnd.GenerateUID(entity.PhotoUID),
			PhotoName:    "FlagHiddenActive",
			PhotoQuality: 3,
		}

		require.NoError(t, UnscopedDb().Create(&archived).Error)
		require.NoError(t, UnscopedDb().Create(&active).Error)

		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Where("id IN (?)", []uint{archived.ID, active.ID}).Delete(&entity.Photo{}).Error)
		})

		require.NoError(t, FlagHiddenPhotos())

		var result entity.Photo
		require.NoError(t, UnscopedDb().Where("id = ?", archived.ID).First(&result).Error)
		assert.Equal(t, 3, result.PhotoQuality)
		require.True(t, result.DeletedAt.Valid)

		result = entity.Photo{}
		require.NoError(t, UnscopedDb().Where("id = ?", active.ID).First(&result).Error)
		assert.Equal(t, -1, result.PhotoQuality)
	})
}

// qualifyingPhotoPaths returns the distinct photo paths photoPathMaxDates is expected to
// report, so the assertions below track the fixtures instead of a hard-coded total.
func qualifyingPhotoPaths() map[string]bool {
	paths := make(map[string]bool)

	for _, photo := range entity.PhotoFixtures {
		if !photo.DeletedAt.Valid && photo.PhotoQuality >= 3 && photo.TakenSrc == entity.SrcMeta && !photo.TakenAtLocal.IsZero() {
			paths[photo.PhotoPath] = true
		}
	}

	return paths
}

// reportedPaths returns the key set of a photoPathMaxDates result for comparison.
func reportedPaths(m map[string]time.Time) map[string]bool {
	paths := make(map[string]bool, len(m))

	for path := range m {
		paths[path] = true
	}

	return paths
}

func TestPhotoPathMaxDates(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		p, err := photoPathMaxDates()
		require.NoError(t, err)
		assert.Equal(t, qualifyingPhotoPaths(), reportedPaths(p))
		minDate := entity.PhotoFixtures.Get("Photo03").TakenAtLocal
		maxDate := entity.PhotoFixtures.Get("Photo55").TakenAtLocal
		for path, d := range p {
			assert.LessOrEqual(t, d.UTC().Format(time.DateOnly), maxDate.UTC().Format(time.DateOnly), path)
			assert.GreaterOrEqual(t, d.UTC().Format(time.DateOnly), minDate.UTC().Format(time.DateOnly), path)
		}
		for _, photo := range entity.PhotoFixtures {
			if (!photo.DeletedAt.Valid && photo.PhotoQuality >= 3 && photo.TakenSrc == entity.SrcMeta && photo.TakenAtLocal != time.Time{}) {
				_, ok := p[photo.PhotoPath]
				assert.True(t, ok, photo.PhotoPath)
			}
		}
	})
	t.Run("ForcedBadDate", func(t *testing.T) {
		if entity.DbDialect() != dsn.DialectSQLite {
			t.Skip("This test is only for SQLite")
		}
		bp := entity.PhotoFixtures.Pointer("Photo18")
		bp.PhotoQuality = 4
		bp.DeletedAt = entity.DeletedAt{}
		require.NoError(t, entity.UnscopedDb().Save(bp).Error)

		// Saving Photo18 above adds its path to the reported set; the unreadable date below
		// removes it again, since no other qualifying picture shares that path.
		withoutPhoto18 := qualifyingPhotoPaths()
		promoted := qualifyingPhotoPaths()
		promoted[bp.PhotoPath] = true

		p, err := photoPathMaxDates()
		require.NoError(t, err)
		assert.Equal(t, promoted, reportedPaths(p))

		// Force the taken_at_local to return a NULL from MAX(DATE('RUBBISH'))
		require.NoError(t, entity.UnscopedDb().Exec("UPDATE photos SET taken_at_local = 'RUBBISH' WHERE id = ?", bp.ID).Error)
		defer func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.PhotoFixtures.Pointer("Photo18")).Error)
		}()

		p, err = photoPathMaxDates()
		require.NoError(t, err)
		assert.Equal(t, withoutPhoto18, reportedPaths(p))

		minDate := entity.PhotoFixtures.Get("Photo03").TakenAtLocal
		maxDate := entity.PhotoFixtures.Get("Photo55").TakenAtLocal
		for path, d := range p {
			assert.LessOrEqual(t, d.UTC().Format(time.DateOnly), maxDate.UTC().Format(time.DateOnly), path)
			assert.GreaterOrEqual(t, d.UTC().Format(time.DateOnly), minDate.UTC().Format(time.DateOnly), path)
		}
		for _, photo := range entity.PhotoFixtures {
			if (!photo.DeletedAt.Valid && photo.PhotoQuality >= 3 && photo.TakenSrc == entity.SrcMeta && photo.TakenAtLocal != time.Time{}) {
				_, ok := p[photo.PhotoPath]
				assert.True(t, ok, photo.PhotoPath)
			}
		}
	})
}

func TestHiddenPhotoUIDs(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := "zz-hidden-uids-" + rnd.Base36(6)
		normal := likeTestPhoto(t, dir, "normal")
		hidden := likeTestPhoto(t, dir, "hidden")
		archived := likeTestPhoto(t, dir, "archived")
		removed := likeTestPhoto(t, dir, "removed")
		require.NoError(t, hidden.Update("photo_quality", -1))
		require.NoError(t, archived.Archive())
		require.NoError(t, removed.Archive())
		require.NoError(t, removed.Update("photo_quality", -1))

		result, err := HiddenPhotoUIDs([]string{normal.PhotoUID, hidden.PhotoUID, archived.PhotoUID, removed.PhotoUID, "ps6sg6be2lvl0y99"})
		require.NoError(t, err)
		assert.Equal(t, []string{hidden.PhotoUID}, result)
	})
	t.Run("Empty", func(t *testing.T) {
		result, err := HiddenPhotoUIDs(nil)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Empty(t, result)
	})
}

func TestDeletablePhoto(t *testing.T) {
	t.Run("Archived", func(t *testing.T) {
		photo := likeTestPhoto(t, "zz-archived-"+rnd.Base36(6), "photo")

		result, err := DeletablePhoto(photo.ID, entity.PhotoHiddenCond)
		require.NoError(t, err)
		assert.Nil(t, result)

		require.NoError(t, photo.Archive())
		result, err = DeletablePhoto(photo.ID, entity.PhotoArchivedCond)
		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Equal(t, photo.PhotoUID, result.PhotoUID)

		// Archived photos are not returned when hidden ones are requested.
		result, err = DeletablePhoto(photo.ID, entity.PhotoHiddenCond)
		require.NoError(t, err)
		assert.Nil(t, result)

		// The row is read again, so later changes are returned.
		require.NoError(t, photo.Update("photo_name", "renamed"))
		require.NoError(t, photo.Update("photo_quality", 0))
		result, err = DeletablePhoto(photo.ID, entity.PhotoArchivedCond)
		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Equal(t, "renamed", result.PhotoName)

		// Removed photos are neither archived nor hidden.
		require.NoError(t, photo.Update("photo_quality", -1))
		for _, cond := range []string{entity.PhotoArchivedCond, entity.PhotoHiddenCond, entity.PhotoNotRemovedCond, entity.PhotoNotHiddenCond} {
			result, err = DeletablePhoto(photo.ID, cond)
			require.NoError(t, err)
			assert.Nil(t, result, cond)
		}
	})
	t.Run("Hidden", func(t *testing.T) {
		photo := likeTestPhoto(t, "zz-hidden-"+rnd.Base36(6), "photo")
		require.NoError(t, photo.Update("photo_quality", -1))

		result, err := DeletablePhoto(photo.ID, entity.PhotoArchivedCond)
		require.NoError(t, err)
		assert.Nil(t, result)

		result, err = DeletablePhoto(photo.ID, entity.PhotoHiddenCond)
		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Equal(t, photo.PhotoUID, result.PhotoUID)
	})
	t.Run("NotRemoved", func(t *testing.T) {
		photo := likeTestPhoto(t, "zz-not-removed-"+rnd.Base36(6), "photo")

		// Normal photos are neither hidden nor removed.
		for cond, want := range map[string]bool{entity.PhotoNotRemovedCond: true, entity.PhotoNotHiddenCond: true, entity.PhotoArchivedCond: false} {
			result, err := DeletablePhoto(photo.ID, cond)
			require.NoError(t, err)
			assert.Equal(t, want, result != nil, cond)
		}

		// Hidden photos are not removed, but hidden.
		require.NoError(t, photo.Update("photo_quality", -1))
		for cond, want := range map[string]bool{entity.PhotoNotRemovedCond: true, entity.PhotoNotHiddenCond: false} {
			result, err := DeletablePhoto(photo.ID, cond)
			require.NoError(t, err)
			assert.Equal(t, want, result != nil, cond)
		}
	})
	t.Run("NotFound", func(t *testing.T) {
		result, err := DeletablePhoto(0, entity.PhotoHiddenCond)
		require.NoError(t, err)
		assert.Nil(t, result)
	})
}

func TestArchivedPhotoUIDs(t *testing.T) {
	photo := entity.NewPhoto(false)
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	uids := []string{photo.PhotoUID, "psunknown"}
	result, err := ArchivedPhotoUIDs(uids)
	require.NoError(t, err)
	assert.Empty(t, result)

	require.NoError(t, photo.Archive())
	result, err = ArchivedPhotoUIDs(uids)
	require.NoError(t, err)
	assert.Equal(t, []string{photo.PhotoUID}, result)

	result, err = ArchivedPhotoUIDs(nil)
	require.NoError(t, err)
	assert.Empty(t, result)
}

// TestPhotoLabelCategories checks that photos whose keywords are indexed are loaded with the categories of their labels.
func TestPhotoLabelCategories(t *testing.T) {
	photo := entity.NewPhoto(false)
	require.NoError(t, photo.Create())

	labels := []*entity.Label{entity.NewLabel("Queryzebra", 0), entity.NewLabel("Querymammal", 0), entity.NewLabel("Querydeleted", 0)}
	ids := make([]uint, len(labels))

	for i, label := range labels {
		require.NoError(t, label.Create())
		ids[i] = label.ID
	}

	for _, id := range ids[1:] {
		require.NoError(t, entity.Db().Create(&entity.Category{LabelID: ids[0], CategoryID: id}).Error)
	}

	require.NoError(t, UnscopedDb().Model(labels[2]).UpdateColumn("deleted_at", time.Now()).Error)
	require.NoError(t, entity.NewPhotoLabel(photo.ID, ids[0], 10, entity.SrcImage).Create())

	t.Cleanup(func() {
		_ = UnscopedDb().Delete(&entity.PhotoLabel{}, "photo_id = ?", photo.ID).Error
		_ = UnscopedDb().Delete(&entity.Category{}, "label_id = ?", ids[0]).Error
		_ = UnscopedDb().Delete(&entity.Label{}, "id IN (?)", ids).Error
		_ = UnscopedDb().Delete(&entity.Details{}, "photo_id = ?", photo.ID).Error
		_ = UnscopedDb().Delete(&photo).Error
		entity.FlushLabelCache()
	})

	check := func(t *testing.T, m *entity.Photo) {
		t.Helper()
		require.Len(t, m.Labels, 1)
		require.NotNil(t, m.Labels[0].Label)
		require.Len(t, m.Labels[0].Label.LabelCategories, 1)
		assert.Equal(t, "Querymammal", m.Labels[0].Label.LabelCategories[0].LabelName)
		assert.Equal(t, []string{"queryzebra", "querymammal"}, m.LabelKeywords())
	}

	t.Run("PhotoByUID", func(t *testing.T) {
		m, err := PhotoByUID(photo.PhotoUID)
		require.NoError(t, err)
		check(t, &m)
	})
	t.Run("PhotoByID", func(t *testing.T) {
		m, err := PhotoByID(uint64(photo.ID))
		require.NoError(t, err)
		check(t, &m)
	})
	t.Run("PhotoPreloadByUID", func(t *testing.T) {
		m, err := PhotoPreloadByUID(photo.PhotoUID)
		require.NoError(t, err)
		check(t, &m)
	})
	t.Run("PhotosMetadataUpdate", func(t *testing.T) {
		photos, err := PhotosMetadataUpdate(1, photo.ID-1, -time.Hour, -time.Hour)
		require.NoError(t, err)
		require.Len(t, photos, 1)
		check(t, photos[0])
	})
	t.Run("PreloadLabels", func(t *testing.T) {
		m := &entity.Photo{ID: photo.ID, PhotoUID: photo.PhotoUID}
		assert.Equal(t, []string{"queryzebra", "querymammal"}, m.LabelKeywords())
		m.PreloadLabels()
		assert.Empty(t, m.Labels[0].Label.LabelCategories)
	})
}
