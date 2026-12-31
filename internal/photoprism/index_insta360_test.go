//go:build integration

package photoprism

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/media"
)

// noMergeHook records nothing.
var noMergeHook = RecordPhotoMerge(activity.Actor{}, time.Time{})

// newInsta360ReconcileFixture indexes one capture as three unrelated photos, as an older index run
// would have left them, and returns them in canonical lens order.
// The capture directory is named after the test case because MariaDB runs share one database per
// package. Do not isolate it with PHOTOPRISM_TEST_DSN: that points the driver at MySQL and kills
// the test binary, see entity.TestDbDSN.
func newInsta360ReconcileFixture(t *testing.T, name string) (RelatedFiles, []entity.Photo, []string) {
	t.Helper()
	cfg := config.NewMinimalTestConfigWithDb(name, filepath.Join(t.TempDir(), "storage"))
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	dir := filepath.Join(cfg.OriginalsPath(), name)
	fileNames := []string{
		writeInsta360CaptureFile(t, dir, "VID_20220625_140410_00_008.insv", "testdata/insta360.insv"),
		writeInsta360CaptureFile(t, dir, "VID_20220625_140410_10_008.insv", "testdata/insta360.insv"),
		writeInsta360CaptureFile(t, dir, "LRV_20220625_140410_11_008.insv", "testdata/insta360.insv"),
	}

	left, err := NewMediaFile(fileNames[0])
	require.NoError(t, err)
	related, err := left.RelatedFiles(false)
	require.NoError(t, err)

	photos := make([]entity.Photo, 3)
	for i := range photos {
		photos[i] = entity.NewPhoto(true)
		photos[i].PhotoTitle = ""
		require.NoError(t, photos[i].Create())
	}

	relNames := make([]string, 0, len(fileNames))
	for i, fileName := range fileNames {
		mediaFile, mediaErr := NewMediaFile(fileName)
		require.NoError(t, mediaErr)
		file := entity.File{
			PhotoID:   photos[i].ID,
			PhotoUID:  photos[i].PhotoUID,
			FileName:  mediaFile.RootRelName(),
			FileRoot:  entity.RootOriginals,
			FileHash:  mediaFile.Hash(),
			FileType:  mediaFile.FileType().String(),
			MediaType: media.Video.String(),
			FileVideo: true,
		}
		require.NoError(t, file.Create())
		relNames = append(relNames, file.FileName)
	}

	return related, photos, relNames
}

// linkInsta360Associations adds one album, label, and keyword relation to the specified photo.
func linkInsta360Associations(t *testing.T, photo entity.Photo, albumUID string, labelID, keywordID uint) {
	t.Helper()
	require.NoError(t, entity.NewPhotoAlbum(photo.PhotoUID, albumUID).Create())
	require.NoError(t, entity.NewPhotoLabel(photo.ID, labelID, 100, entity.SrcManual).Create())
	require.NoError(t, entity.NewPhotoKeyword(photo.ID, keywordID).Create())
}

// insta360AlbumUIDs returns the album UIDs currently linked to the specified photo UID.
func insta360AlbumUIDs(t *testing.T, photoUID string) []string {
	t.Helper()
	result := make([]string, 0, 2)
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).
		Where("photo_uid = ?", photoUID).Pluck("album_uid", &result).Error)
	return result
}

// insta360LabelIDs returns the label IDs currently linked to the specified photo.
func insta360LabelIDs(t *testing.T, photoID uint) []uint {
	t.Helper()
	result := make([]uint, 0, 2)
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoLabel{}).
		Where("photo_id = ?", photoID).Pluck("label_id", &result).Error)
	return result
}

// insta360KeywordIDs returns the keyword IDs currently linked to the specified photo.
func insta360KeywordIDs(t *testing.T, photoID uint) []uint {
	t.Helper()
	result := make([]uint, 0, 2)
	require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoKeyword{}).
		Where("photo_id = ?", photoID).Pluck("keyword_id", &result).Error)
	return result
}

// setInsta360PhotoState sets the archive state and quality of a photo without side effects.
func setInsta360PhotoState(t *testing.T, photo entity.Photo, deletedAt *time.Time, quality int) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).
		UpdateColumns(entity.Values{"deleted_at": deletedAt, "photo_quality": quality}).Error)
}

// findInsta360Photo returns the photo with the specified ID, including deleted rows.
func findInsta360Photo(t *testing.T, id uint) (result entity.Photo) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().First(&result, "id = ?", id).Error)
	return result
}

// TestReconcileInsta360Photos verifies force-reindex state preservation and file reassignment.
func TestReconcileInsta360Photos(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		related, photos, relNames := newInsta360ReconcileFixture(t, "insta360reconcile")

		archivedAt := entity.Now()
		photos[1].DeletedAt = entity.DeletedAtTime(archivedAt)
		photos[1].PhotoFavorite = true
		photos[1].PhotoTitle = "Manual Title"
		photos[1].TitleSrc = entity.SrcManual
		photos[2].PhotoPrivate = true
		photos[2].PhotoPanorama = true
		photos[2].PhotoCaption = "preserved manual caption"
		photos[2].CaptionSrc = entity.SrcManual
		for i := range photos {
			require.NoError(t, photos[i].Save())
		}
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_name IN (?)", relNames).
			UpdateColumn("file_primary", true).Error)

		sharedAlbum := entity.NewAlbum("Shared Album", entity.AlbumManual)
		require.NoError(t, sharedAlbum.Create())
		uniqueAlbum := entity.NewAlbum("Unique Album", entity.AlbumManual)
		require.NoError(t, uniqueAlbum.Create())
		sharedLabel := entity.NewLabel("Shared Label", 0)
		require.NoError(t, sharedLabel.Create())
		uniqueLabel := entity.NewLabel("Unique Label", 0)
		require.NoError(t, uniqueLabel.Create())
		sharedKeyword := entity.NewKeyword("shared")
		require.NoError(t, sharedKeyword.Create())
		uniqueKeyword := entity.NewKeyword("unique")
		require.NoError(t, uniqueKeyword.Create())

		// The canonical photo and the first duplicate deliberately share their relations so the
		// merge has to survive primary key conflicts, while the second duplicate contributes
		// relations that must survive the merge.
		linkInsta360Associations(t, photos[0], sharedAlbum.AlbumUID, sharedLabel.ID, sharedKeyword.ID)
		linkInsta360Associations(t, photos[1], sharedAlbum.AlbumUID, sharedLabel.ID, sharedKeyword.ID)
		linkInsta360Associations(t, photos[2], uniqueAlbum.AlbumUID, uniqueLabel.ID, uniqueKeyword.ID)

		// The unique label is cached for its photo, and as missing for the canonical photo.
		_, err := entity.FindPhotoLabel(photos[2].ID, uniqueLabel.ID, true)
		require.NoError(t, err)
		_, err = entity.FindPhotoLabel(photos[0].ID, uniqueLabel.ID, true)
		require.Error(t, err)

		// An entry of another photo stays cached, which shows as the row is not read again.
		other := entity.PhotoFixtures.Get("Photo01")
		require.NotNil(t, entity.FirstOrCreatePhotoLabel(entity.NewPhotoLabel(other.ID, uniqueLabel.ID, 7, entity.SrcManual)))
		_, err = entity.FindPhotoLabel(other.ID, uniqueLabel.ID, true)
		require.NoError(t, err)
		require.NoError(t, entity.UnscopedDb().Exec("DELETE FROM photos_labels WHERE photo_id = ? AND label_id = ?", other.ID, uniqueLabel.ID).Error)
		t.Cleanup(entity.FlushPhotoLabelCache)

		hook := captureLog(t)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		_, err = entity.FindPhotoLabel(photos[2].ID, uniqueLabel.ID, true)
		assert.Error(t, err)
		_, err = entity.FindPhotoLabel(photos[0].ID, uniqueLabel.ID, true)
		assert.NoError(t, err)
		_, err = entity.FindPhotoLabel(other.ID, uniqueLabel.ID, true)
		assert.NoError(t, err)

		var canonical entity.Photo
		require.NoError(t, entity.UnscopedDb().First(&canonical, "id = ?", photos[0].ID).Error)
		assert.True(t, canonical.PhotoFavorite)
		assert.True(t, canonical.PhotoPrivate)
		assert.True(t, canonical.PhotoPanorama)
		assert.False(t, canonical.DeletedAt.Valid)
		assert.Equal(t, "Manual Title", canonical.PhotoTitle)
		assert.Equal(t, entity.SrcManual, canonical.TitleSrc)
		assert.Equal(t, "preserved manual caption", canonical.PhotoCaption)
		assert.Equal(t, entity.SrcManual, canonical.CaptionSrc)

		var files []entity.File
		require.NoError(t, entity.UnscopedDb().Where("file_name IN (?)", relNames).Find(&files).Error)
		require.Len(t, files, 3)
		for _, file := range files {
			assert.Equal(t, canonical.ID, file.PhotoID)
			assert.Equal(t, canonical.PhotoUID, file.PhotoUID)
			assert.Equal(t, file.FileName == relNames[0], file.FilePrimary, file.FileName)
		}

		var merges []string
		for _, entry := range hook.AllEntries() {
			if entry.Level == logrus.InfoLevel && strings.HasPrefix(entry.Message, "index: merged ") {
				merges = append(merges, entry.Message)
			}
		}
		require.Len(t, merges, 2)
		for i, message := range merges {
			assert.Contains(t, message, photos[i+1].String()+" ("+photos[i+1].PhotoUID+") into "+canonical.String()+" ("+canonical.PhotoUID+") for Insta360 capture "+related.MainLogName())
		}

		assert.ElementsMatch(t, []string{sharedAlbum.AlbumUID, uniqueAlbum.AlbumUID}, insta360AlbumUIDs(t, canonical.PhotoUID))
		assert.ElementsMatch(t, []uint{sharedLabel.ID, uniqueLabel.ID}, insta360LabelIDs(t, canonical.ID))
		assert.ElementsMatch(t, []uint{sharedKeyword.ID, uniqueKeyword.ID}, insta360KeywordIDs(t, canonical.ID))
		for _, duplicate := range photos[1:] {
			assert.Empty(t, insta360AlbumUIDs(t, duplicate.PhotoUID))
			assert.Empty(t, insta360LabelIDs(t, duplicate.ID))
			assert.Empty(t, insta360KeywordIDs(t, duplicate.ID))
		}
	})
	t.Run("AllArchived", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360archived")

		archivedAt := entity.Now()
		for i := range photos {
			photos[i].DeletedAt = entity.DeletedAtTime(archivedAt)
			require.NoError(t, photos[i].Save())
		}

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		var canonical entity.Photo
		require.NoError(t, entity.UnscopedDb().First(&canonical, "id = ?", photos[0].ID).Error)
		assert.True(t, canonical.DeletedAt.Valid)
		for _, duplicate := range photos[1:] {
			var merged entity.Photo
			require.NoError(t, entity.UnscopedDb().First(&merged, "id = ?", duplicate.ID).Error)
			assert.True(t, merged.DeletedAt.Valid)
			assert.Equal(t, -1, merged.PhotoQuality)
		}
	})
	t.Run("CanonicalArchived", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360canonicalarchived")
		archivedAt := entity.Now()
		setInsta360PhotoState(t, photos[0], &archivedAt, 3)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		canonical := findInsta360Photo(t, photos[0].ID)
		assert.True(t, canonical.DeletedAt.Valid)
		assert.Equal(t, 3, canonical.PhotoQuality)
	})
	t.Run("MemberArchived", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360memberarchived")
		archivedAt := entity.Now()
		setInsta360PhotoState(t, photos[0], nil, 3)
		setInsta360PhotoState(t, photos[1], &archivedAt, 3)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		canonical := findInsta360Photo(t, photos[0].ID)
		assert.False(t, canonical.DeletedAt.Valid)
		assert.Equal(t, 3, canonical.PhotoQuality)
	})
	t.Run("MemberRemoved", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360memberremoved")
		removedAt := entity.Now()
		setInsta360PhotoState(t, photos[0], nil, 3)
		setInsta360PhotoState(t, photos[2], &removedAt, -1)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		canonical := findInsta360Photo(t, photos[0].ID)
		assert.False(t, canonical.DeletedAt.Valid)
		assert.Equal(t, 3, canonical.PhotoQuality)
	})
	t.Run("CanonicalRemoved", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360canonicalremoved")
		removedAt := entity.Now()
		setInsta360PhotoState(t, photos[0], &removedAt, -1)
		setInsta360PhotoState(t, photos[1], nil, 3)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		canonical := findInsta360Photo(t, photos[0].ID)
		assert.False(t, canonical.DeletedAt.Valid)
		assert.Equal(t, 3, canonical.PhotoQuality)
	})
	t.Run("CanonicalRemovedMemberArchived", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360removedarchived")
		removedAt := entity.Now()
		setInsta360PhotoState(t, photos[0], &removedAt, -1)
		setInsta360PhotoState(t, photos[1], &removedAt, -1)
		setInsta360PhotoState(t, photos[2], &removedAt, 4)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		canonical := findInsta360Photo(t, photos[0].ID)
		assert.True(t, canonical.DeletedAt.Valid)
		assert.Equal(t, 4, canonical.PhotoQuality)
	})
	t.Run("MemberArchivedBeforeRemoval", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360archivedbefore")
		archivedAt := entity.Now().Add(-time.Minute)
		removedAt := entity.Now()
		setInsta360PhotoState(t, photos[0], &removedAt, -1)
		setInsta360PhotoState(t, photos[1], &archivedAt, 4)
		setInsta360PhotoState(t, photos[2], &removedAt, -1)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		// The indexer restores the photo when it indexes the capture again.
		canonical := findInsta360Photo(t, photos[0].ID)
		assert.True(t, canonical.DeletedAt.Valid)
		assert.Equal(t, -1, canonical.PhotoQuality)
	})
	t.Run("AllRemoved", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360allremoved")
		removedAt := entity.Now()
		for _, photo := range photos {
			setInsta360PhotoState(t, photo, &removedAt, -1)
		}

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		// The indexer restores the photo when it indexes the capture again.
		canonical := findInsta360Photo(t, photos[0].ID)
		assert.True(t, canonical.DeletedAt.Valid)
		assert.Equal(t, -1, canonical.PhotoQuality)
	})
	t.Run("AllRemovedRestored", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping test in short mode.")
		}

		_, photos, relNames := newInsta360ReconcileFixture(t, "insta360allremovedrestored")
		removedAt := entity.Now()
		for _, photo := range photos {
			setInsta360PhotoState(t, photo, &removedAt, -1)
		}

		// Indexing the capture again merges its rows and restores the photo.
		indexInsta360StackFolder(Config(), "insta360allremovedrestored", true, true)

		owners := insta360StackOwners(t, "insta360allremovedrestored")
		require.Len(t, owners, len(relNames))
		for _, relName := range relNames {
			owner := owners[filepath.Base(relName)]
			assert.Equal(t, photos[0].ID, owner.ID, relName)
			assert.False(t, owner.DeletedAt.Valid, relName)
			assert.GreaterOrEqual(t, owner.PhotoQuality, 0, relName)
		}
	})
	t.Run("Mixed", func(t *testing.T) {
		related, photos, _ := newInsta360ReconcileFixture(t, "insta360mixed")
		archivedAt := entity.Now()
		setInsta360PhotoState(t, photos[0], &archivedAt, 3)
		setInsta360PhotoState(t, photos[1], nil, 3)
		setInsta360PhotoState(t, photos[2], &archivedAt, -1)

		require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

		canonical := findInsta360Photo(t, photos[0].ID)
		assert.True(t, canonical.DeletedAt.Valid)
		assert.Equal(t, 3, canonical.PhotoQuality)
		for _, duplicate := range photos[1:] {
			merged := findInsta360Photo(t, duplicate.ID)
			assert.True(t, merged.DeletedAt.Valid)
			assert.Equal(t, -1, merged.PhotoQuality)
		}
	})
	t.Run("IncompletePair", func(t *testing.T) {
		related, photos, relNames := newInsta360ReconcileFixture(t, "insta360incomplete")

		// Removing the right lens leaves an incomplete capture, which must not merge anything.
		require.NoError(t, entity.UnscopedDb().Where("file_name = ?", relNames[1]).Delete(&entity.File{}).Error)
		require.NoError(t, os.Remove(filepath.Join(Config().OriginalsPath(), relNames[1])))

		reduced, err := related.Main.RelatedFiles(false)
		require.NoError(t, err)
		require.NoError(t, reconcileInsta360Photos(reduced, noMergeHook))

		for _, photo := range photos {
			var unchanged entity.Photo
			require.NoError(t, entity.UnscopedDb().First(&unchanged, "id = ?", photo.ID).Error)
			assert.False(t, unchanged.DeletedAt.Valid)
			assert.NotEqual(t, -1, unchanged.PhotoQuality)
		}
	})
}

// TestReconcileInsta360Photos_LensCodedPhotos verifies that photos with lens codes are never merged.
func TestReconcileInsta360Photos_LensCodedPhotos(t *testing.T) {
	name := "insta360reconcilephoto"
	cfg := config.NewMinimalTestConfigWithDb(name, filepath.Join(t.TempDir(), "storage"))
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	dir := filepath.Join(cfg.OriginalsPath(), name)
	fileNames := []string{
		writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_00_008.insp", "testdata/flash.jpg"),
		writeInsta360CaptureFile(t, dir, "IMG_20220625_140410_10_008.insp", "testdata/flash.jpg"),
	}

	photos := make([]entity.Photo, len(fileNames))

	for i, fileName := range fileNames {
		photos[i] = entity.NewPhoto(true)
		require.NoError(t, photos[i].Create())
		mediaFile, err := NewMediaFile(fileName)
		require.NoError(t, err)
		file := entity.File{
			PhotoID:   photos[i].ID,
			PhotoUID:  photos[i].PhotoUID,
			FileName:  mediaFile.RootRelName(),
			FileRoot:  entity.RootOriginals,
			FileHash:  mediaFile.Hash(),
			FileType:  mediaFile.FileType().String(),
			MediaType: media.Image.String(),
		}
		require.NoError(t, file.Create())
	}

	left, err := NewMediaFile(fileNames[0])
	require.NoError(t, err)
	related, err := left.RelatedFiles(false)
	require.NoError(t, err)
	require.Len(t, related.Files, 1)

	require.NoError(t, reconcileInsta360Photos(related, noMergeHook))

	var files []entity.File
	require.NoError(t, entity.UnscopedDb().Where("file_name LIKE ?", name+"/%").Order("file_name").Find(&files).Error)
	require.Len(t, files, 2)

	for i, file := range files {
		assert.Equal(t, photos[i].ID, file.PhotoID, file.FileName)
	}

	var other entity.Photo
	require.NoError(t, entity.UnscopedDb().First(&other, "id = ?", photos[1].ID).Error)
	assert.False(t, other.DeletedAt.Valid)
}

// TestReconcileInsta360Photos_Recorded verifies that a merged capture has one entry with all of its photos.
func TestReconcileInsta360Photos_Recorded(t *testing.T) {
	related, photos, relNames := newInsta360ReconcileFixture(t, "insta360recorded")
	log := activitytest.Start(t)
	require.NoError(t, entity.UnscopedDb().Model(&photos[1]).UpdateColumns(entity.Values{"photo_title": "Manual Title", "title_src": entity.SrcManual}).Error)

	// Nothing is recorded if the changes are not saved.
	require.NoError(t, entity.Db().Callback().Raw().Before("gorm:raw").Register("test:reconcile", func(db *gorm.DB) { _ = db.AddError(gorm.ErrInvalidDB) }))
	require.ErrorIs(t, reconcileInsta360Photos(related, RecordPhotoMerge(activity.Actor{}, time.Time{})), gorm.ErrInvalidDB)
	require.NoError(t, entity.Db().Callback().Raw().Remove("test:reconcile"))
	require.Empty(t, log.Events())

	opt := IndexOptionsAll(Config())
	opt.Convert = false
	opt.Actor = activity.Actor{Source: activity.SourceWorker}
	opt.Started = opt.Started.Add(time.Hour)
	IndexRelated(related, NewIndex(Config(), NewConvert(Config()), NewFiles(), NewPhotos()), opt)

	e := log.One(activity.ChannelUpdate, activity.ActionMerge)
	assert.Equal(t, []any{"worker", 3.0, photos[0].PhotoUID}, []any{e.Source, e.Values["count"], e.Values["into"]})
	assert.Len(t, e.Values["files"], len(relNames))
	assert.Equal(t, map[string]any{"old": "", "new": "Manual Title", "src": "manual"}, e.Targets[photos[0].PhotoUID]["Title"])
	assert.Equal(t, map[string]any{"old": "Manual Title", "new": "", "src": "manual"}, e.Targets[photos[1].PhotoUID]["Title"])
	assert.Contains(t, e.Targets, photos[2].PhotoUID)

	require.NoError(t, reconcileInsta360Photos(related, RecordPhotoMerge(activity.Actor{}, time.Time{})))
	assert.Empty(t, log.Events(), "the capture was merged before")
}
