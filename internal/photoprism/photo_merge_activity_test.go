package photoprism

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// mergeTestTime is when the pictures in the tests were created, unless they are fresh.
var mergeTestTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// newMergeTestPhoto creates a picture with a primary file that can be merged with others of the same unique ID.
func newMergeTestPhoto(t *testing.T, uuid string, quality int, createdAt time.Time) (*entity.Photo, entity.File) {
	t.Helper()

	name := rnd.Base36(10)
	photo := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), UUID: uuid, PhotoPath: "merge", PhotoName: name, PhotoTitle: "Merge " + name,
		TitleSrc: entity.SrcManual, PhotoQuality: quality, CreatedAt: createdAt}
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	file := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: "merge/" + name + ".jpg",
		FileRoot: entity.RootOriginals, FileHash: testHash(), FileType: "jpg", MediaType: "image", FilePrimary: true}
	require.NoError(t, file.Create())

	return photo, file
}

// failNextQuery lets the next query fail.
func failNextQuery(t *testing.T) {
	t.Helper()

	failed := false
	callbacks := entity.Db().Callback().Query()

	require.NoError(t, callbacks.Before("gorm:query").Register("test:merge", func(db *gorm.DB) {
		if !failed {
			failed = true
			_ = db.AddError(errors.New("failed"))
		}
	}))
	t.Cleanup(func() { _ = entity.Db().Callback().Query().Remove("test:merge") })
}

func TestIsFreshPhoto(t *testing.T) {
	since := entity.Now().Add(-time.Minute)
	checked := since

	for _, tc := range []struct {
		name  string
		photo entity.Photo
		since time.Time
		fresh bool
	}{
		{"Created", entity.Photo{CreatedAt: since.Add(time.Second)}, since, true},
		{"SameSecond", entity.Photo{CreatedAt: since}, since, true},
		{"Before", entity.Photo{CreatedAt: since.Add(-time.Second)}, since, false},
		{"Edited", entity.Photo{CreatedAt: since.Add(time.Second), EditedAt: &checked}, since, false},
		{"Checked", entity.Photo{CreatedAt: since.Add(time.Second), CheckedAt: &checked}, since, false},
		{"Future", entity.Photo{CreatedAt: since.Add(time.Hour)}, since, false},
		{"NoStart", entity.Photo{CreatedAt: since.Add(time.Second)}, time.Time{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.fresh, isFreshPhoto(&tc.photo, tc.since))
		})
	}
}

func TestLostValues(t *testing.T) {
	assert.Empty(t, lostValues(&entity.Photo{TitleSrc: entity.SrcManual}))
	assert.Equal(t, changes.Changes{
		"Title":   {Old: "A", New: "", OldSrc: "manual", NewSrc: "manual"},
		"Caption": {Old: "B", New: "", OldSrc: "meta", NewSrc: "meta"},
	}, lostValues(&entity.Photo{PhotoTitle: "A", TitleSrc: entity.SrcManual, PhotoCaption: "B", CaptionSrc: entity.SrcMeta}))
}

func TestRecordPhotoMerge(t *testing.T) {
	t.Run("RecordingOff", func(t *testing.T) {
		RecordPhotoMerge(itemTestActor, time.Time{})(entity.Photos{{PhotoUID: "ps1"}, {PhotoUID: "ps2"}})()
		(*PhotoTracker)(nil).recordMerge("ps1", "", nil)
	})

	log := activitytest.Start(t)
	started := entity.Now()

	t.Run("Existing", func(t *testing.T) {
		uuid := rnd.UUID()
		kept, keptFile := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		removed, removedFile := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		require.NoError(t, entity.UnscopedDb().Model(removed).UpdateColumns(entity.Values{"photo_caption": "Lost caption", "caption_src": entity.SrcMeta}).Error)

		album := entity.NewUserAlbum("Merge "+rnd.Base36(5), entity.AlbumManual, "", itemTestActor.UserUID)
		require.NoError(t, album.Create())
		t.Cleanup(func() { _ = album.DeletePermanently() })
		require.NoError(t, entity.NewPhotoAlbum(removed.PhotoUID, album.AlbumUID).Create())

		original, merged, err := removed.Merge(false, true, RecordPhotoMerge(itemTestActor, started))
		require.NoError(t, err)
		require.Len(t, merged, 1)
		require.Equal(t, kept.PhotoUID, original.PhotoUID, "the current picture is the one that is removed")

		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		assert.Equal(t, []any{"alice", itemTestActor.UserUID, "web", "succeeded", ""}, []any{e.UserName, e.OwnerUID, e.Source, e.Outcome, e.Path})
		assert.Equal(t, map[string]any{"count": 2.0, "into": kept.PhotoUID, "files": []any{"/" + keptFile.FileName, "/" + removedFile.FileName}}, e.Values)
		assert.Equal(t, map[string]map[string]any{
			kept.PhotoUID: {"Albums": map[string]any{"old": []any{}, "new": []any{album.AlbumUID}, "names": map[string]any{album.AlbumUID: album.AlbumTitle}}},
			removed.PhotoUID: {
				"Title":   map[string]any{"old": removed.PhotoTitle, "new": "", "src": "manual"},
				"Caption": map[string]any{"old": "Lost caption", "new": "", "src": "meta"},
			},
			keptFile.FileUID: nil,
			removedFile.FileUID: {
				"PhotoUID": map[string]any{"old": removed.PhotoUID, "new": kept.PhotoUID},
				"Primary":  map[string]any{"old": true, "new": false},
			},
		}, e.Targets)
	})
	t.Run("Several", func(t *testing.T) {
		// Two pictures existed before, and the third is from the current run.
		uuid := rnd.UUID()
		kept, _ := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		first, firstFile := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		second, secondFile := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		fresh, freshFile := newMergeTestPhoto(t, uuid, 3, entity.Now())

		_, merged, err := kept.Merge(false, true, RecordPhotoMerge(itemTestActor, started))
		require.NoError(t, err)
		require.Len(t, merged, 3)

		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		assert.Equal(t, 3.0, e.Values["count"])
		assert.Len(t, e.Values["files"], 3)

		for _, uid := range []string{kept.PhotoUID, first.PhotoUID, second.PhotoUID, firstFile.FileUID, secondFile.FileUID} {
			assert.Contains(t, e.Targets, uid)
		}

		assert.NotContains(t, e.Targets, fresh.PhotoUID)
		assert.NotContains(t, e.Targets, freshFile.FileUID)
	})
	t.Run("Optimize", func(t *testing.T) {
		// The entry tells what the merge has changed, but not that the labels follow the title afterwards.
		uuid := rnd.UUID()
		kept, _ := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		removed, _ := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		moved, added := entity.NewLabel("Mergegiraffe", 0), entity.NewLabel("Mergeokapi", 0)

		for _, label := range []*entity.Label{moved, added} {
			require.NoError(t, label.Create())
			t.Cleanup(func() {
				_ = entity.DeleteLabelAssignments(label.ID)
				_ = entity.UnscopedDb().Delete(label).Error
				entity.FlushLabelCache()
			})
		}

		require.NoError(t, kept.Updates(entity.Values{"PhotoTitle": "Mergeokapi"}))
		require.NoError(t, entity.NewPhotoLabel(removed.ID, moved.ID, 10, entity.SrcTitle).Create())

		updated, merged, err := kept.Optimize(false, true, false, false, RecordPhotoMerge(itemTestActor, time.Time{}))
		require.NoError(t, err)
		require.True(t, updated)
		require.Len(t, merged, 1)

		labels, err := query.PhotoLabelStates([]string{kept.PhotoUID})
		require.NoError(t, err)
		require.Contains(t, labels[kept.PhotoUID], added.LabelUID)
		require.NotContains(t, labels[kept.PhotoUID], moved.LabelUID)

		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		require.Contains(t, e.Targets[kept.PhotoUID], "Labels")
		change := e.Targets[kept.PhotoUID]["Labels"].(map[string]any)
		assert.Contains(t, change["new"], moved.LabelUID)
		assert.NotContains(t, change["new"], added.LabelUID)
		assert.Len(t, e.Targets[kept.PhotoUID], 1)
	})
	t.Run("Preview", func(t *testing.T) {
		// The remaining picture has a preview of an original that is missing, and is not named by the file that it gains.
		uuid := rnd.UUID()
		kept, keptFile := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		_, removedFile := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", keptFile.FileUID).UpdateColumn("file_root", entity.RootSidecar).Error)

		_, _, err := kept.Merge(false, true, RecordPhotoMerge(itemTestActor, started))
		require.NoError(t, err)

		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		assert.Equal(t, []any{"sidecar/" + keptFile.FileName, "/" + removedFile.FileName}, e.Values["files"])
		assert.Contains(t, e.Targets, keptFile.FileUID)
	})
	t.Run("Original", func(t *testing.T) {
		// The original of the remaining picture is named instead of its preview.
		uuid := rnd.UUID()
		kept, preview := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		_, removedFile := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		original := entity.File{PhotoID: kept.ID, PhotoUID: kept.PhotoUID, FileName: fs.StripExt(preview.FileName) + ".cr2", FileRoot: entity.RootOriginals, FileHash: testHash()}
		require.NoError(t, original.Create())
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", preview.FileUID).
			UpdateColumns(entity.Values{"file_root": entity.RootSidecar, "file_name": original.FileName + ".jpg"}).Error)

		_, _, err := kept.Merge(false, true, RecordPhotoMerge(itemTestActor, started))
		require.NoError(t, err)

		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		assert.Equal(t, []any{"/" + original.FileName, "/" + removedFile.FileName}, e.Values["files"])
		assert.Contains(t, e.Targets, original.FileUID)
		assert.NotContains(t, e.Targets, preview.FileUID)
	})
	t.Run("IntoFresh", func(t *testing.T) {
		uuid := rnd.UUID()
		kept, _ := newMergeTestPhoto(t, uuid, 5, entity.Now())
		removed, _ := newMergeTestPhoto(t, uuid, 3, mergeTestTime)

		_, _, err := kept.Merge(false, true, RecordPhotoMerge(itemTestActor, started))
		require.NoError(t, err)
		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		assert.Equal(t, kept.PhotoUID, e.Values["into"])
		assert.Contains(t, e.Targets[removed.PhotoUID], "Title")
	})
	t.Run("Fresh", func(t *testing.T) {
		// statements returns those of a merge that removes a picture of the current run.
		statements := func(hooks ...entity.PhotoMergeHook) (n int) {
			uuid := rnd.UUID()
			kept, _ := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
			_, _ = newMergeTestPhoto(t, uuid, 3, entity.Now())

			return len(countedIndexStatements(t, Config(), func() {
				_, merged, err := kept.Merge(false, true, hooks...)
				require.NoError(t, err)
				require.Len(t, merged, 1)
			}))
		}

		assert.Equal(t, statements()+1, statements(RecordPhotoMerge(itemTestActor, started)), "looks for entries that name the picture")
		assert.Empty(t, log.Events())
	})
	t.Run("FreshWithEntries", func(t *testing.T) {
		// Somebody has changed the picture since the run has started, but not its details.
		uuid := rnd.UUID()
		kept, _ := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		removed, _ := newMergeTestPhoto(t, uuid, 3, entity.Now())
		tracker := TrackPhotos(itemTestActor, PhotoDetails, removed.PhotoUID)
		require.NoError(t, removed.SetFavorite(true))
		tracker.Record(activity.ActionPhoto, 200)
		log.One(activity.ChannelUpdate, activity.ActionPhoto)
		require.NoError(t, entity.UnscopedDb().Model(removed).UpdateColumn("photo_quality", 3).Error)

		_, _, err := kept.Merge(false, true, RecordPhotoMerge(itemTestActor, started))
		require.NoError(t, err)
		assert.Contains(t, log.One(activity.ChannelUpdate, activity.ActionMerge).Targets[removed.PhotoUID], "Title")
	})
	t.Run("EntriesUnreadable", func(t *testing.T) {
		photos := entity.Photos{{PhotoUID: "ps6sg6be2lvl0yh7", CreatedAt: entity.Now()}}
		assert.Empty(t, existingPhotos(photos, started))
		failNextQuery(t)
		assert.Equal(t, photos, existingPhotos(photos, started))
	})
	t.Run("NothingToMerge", func(t *testing.T) {
		photo, _ := newMergeTestPhoto(t, rnd.UUID(), 5, mergeTestTime)

		assert.Len(t, countedIndexStatements(t, Config(), func() {
			_, merged, err := photo.Merge(false, true, RecordPhotoMerge(itemTestActor, started))
			require.NoError(t, err)
			require.Empty(t, merged)
		}), 1, "only the search for identical pictures")
		assert.Empty(t, log.Events())
	})
	t.Run("Incomplete", func(t *testing.T) {
		uuid := rnd.UUID()
		kept, _ := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		moved, movedFile := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		unchanged, _ := newMergeTestPhoto(t, uuid, 3, mergeTestTime)

		// Only a file was moved, but no picture was removed.
		done := RecordPhotoMerge(itemTestActor, started)(entity.Photos{kept, moved, unchanged})
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", movedFile.FileUID).
			UpdateColumns(entity.Values{"photo_id": kept.ID, "photo_uid": kept.PhotoUID}).Error)
		done()

		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		assert.Equal(t, 2.0, e.Values["count"])
		assert.Empty(t, e.Targets[moved.PhotoUID])
		assert.Contains(t, e.Targets, moved.PhotoUID)
		assert.Contains(t, e.Targets[movedFile.FileUID], "PhotoUID")
		assert.NotContains(t, e.Targets, unchanged.PhotoUID)

		RecordPhotoMerge(itemTestActor, started)(entity.Photos{kept, moved, unchanged})()
		assert.Empty(t, log.Events(), "nothing was changed")
	})
	t.Run("Unreadable", func(t *testing.T) {
		uuid := rnd.UUID()
		kept, _ := newMergeTestPhoto(t, uuid, 5, mergeTestTime)
		removed, _ := newMergeTestPhoto(t, uuid, 3, mergeTestTime)
		done := RecordPhotoMerge(itemTestActor, started)(entity.Photos{kept, removed})

		// The first statement afterwards looks for the removed pictures.
		failNextQuery(t)
		done()

		e := log.One(activity.ChannelUpdate, activity.ActionMerge)
		assert.Equal(t, []any{"failed", "changes could not be determined"}, []any{e.Outcome, e.Message})
		assert.Contains(t, e.Targets, kept.PhotoUID)
		assert.Contains(t, e.Targets, removed.PhotoUID)
	})
}

func TestIndex_RecordsMerges(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	for _, tc := range []struct {
		name     string
		path     string // Folder of the picture that is indexed again first.
		sameRun  bool
		recorded bool
	}{
		{"CurrentRemains", "a", false, true},
		{"CurrentRemoved", "b", false, true},
		{"NewFiles", "a", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := newInsta360StackConfig(t, "mergeactivity"+tc.name, false)
			log := activitytest.Start(t)
			cfg.Settings().Stack.UUID, cfg.Settings().Stack.Meta = false, false

			opt := NewIndexOptions("merge", true, false, true, false, false, cfg)
			opt.Actor = itemTestActor

			// One after the other, since the picture with the lower ID remains.
			for _, dir := range []string{"a", "b"} {
				writeTakenFile(t, cfg, filepath.Join(cfg.OriginalsPath(), "merge", dir, dir+".jpg"), "-EXIF:ImageUniqueID=2f9fd5a8-9a5c-4d4c-8b7c-3d1d0b1f7c55")
				opt.Path = "merge/" + dir
				indexInsta360StackOptions(cfg, opt)
			}

			kept, removed := takenAtOf(t, "merge/a/a.jpg"), takenAtOf(t, "merge/b/b.jpg")
			require.NotEqual(t, kept.ID, removed.ID)
			assert.Empty(t, log.Events(), "nothing was merged")

			// The pictures are found to be the same with the changed setting.
			cfg.Settings().Stack.UUID = true
			opt.Path = "merge/" + tc.path

			if !tc.sameRun {
				require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("1 = 1").UpdateColumn("created_at", mergeTestTime).Error)
			}

			indexInsta360StackOptions(cfg, opt)

			opt.Path = "merge"
			indexInsta360StackOptions(cfg, opt)
			require.Equal(t, kept.ID, takenAtOf(t, "merge/b/b.jpg").ID)

			if !tc.recorded {
				assert.Empty(t, log.Events())
				return
			}

			e := log.One(activity.ChannelUpdate, activity.ActionMerge)
			assert.Equal(t, []any{"alice", "web", kept.PhotoUID}, []any{e.UserName, e.Source, e.Values["into"]})
			assert.Equal(t, []any{"/merge/a/a.jpg", "/merge/b/b.jpg"}, e.Values["files"])
			assert.Contains(t, e.Targets[removed.PhotoUID], "Caption", "the description in the file")
		})
	}
	t.Run("AddedToExisting", func(t *testing.T) {
		cfg := newInsta360StackConfig(t, "mergeactivityadded", false)
		log := activitytest.Start(t)
		cfg.Settings().Stack.UUID = true

		for _, dir := range []string{"a", "b"} {
			writeTakenFile(t, cfg, filepath.Join(cfg.OriginalsPath(), "merge", dir, dir+".jpg"), "-EXIF:ImageUniqueID=2f9fd5a8-9a5c-4d4c-8b7c-3d1d0b1f7c55")
			indexInsta360StackFolder(cfg, "merge", false, true)
		}

		assert.Equal(t, takenAtOf(t, "merge/a/a.jpg").ID, takenAtOf(t, "merge/b/b.jpg").ID)
		assert.Empty(t, log.Events())
	})
	t.Run("Import", func(t *testing.T) {
		cfg := newInsta360StackConfig(t, "mergeactivityimport", false)
		log := activitytest.Start(t)
		cfg.Settings().Stack.UUID = true

		const id = "2f9fd5a8-9a5c-4d4c-8b7c-3d1d0b1f7c55"

		first, _ := newMergeTestPhoto(t, id, 5, mergeTestTime)
		second, _ := newMergeTestPhoto(t, id, 5, mergeTestTime)

		// The new file is added to the first picture, whose quality it changes, so that the second one remains.
		dir := t.TempDir()
		writeTakenFile(t, cfg, filepath.Join(dir, "new.jpg"), "-EXIF:ImageUniqueID="+id)
		imp := NewImport(cfg, NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos()), NewConvert(cfg))
		_, err := imp.RunRecorded(ImportOptionsUpload(dir, ""), activity.Entry{Actor: itemTestActor, Action: activity.ActionUpload, Status: 200})
		require.NoError(t, err)

		events := log.Events()
		require.Equal(t, []string{"update/merge", "upload/upload"}, activitytest.Names(events))
		assert.Equal(t, []any{"alice", "web", second.PhotoUID}, []any{events[0].UserName, events[0].Source, events[0].Values["into"]})
		assert.Contains(t, events[0].Targets[first.PhotoUID], "Title")
	})
}
