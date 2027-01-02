package photoprism

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/fs"
)

// TestDeletePhotoRecorded checks that the entry has what is needed to identify the deleted files.
func TestDeletePhotoRecorded(t *testing.T) {
	entry := activity.Entry{Actor: activity.Actor{UserUID: "uqxetse3cy5eo9z2", UserName: "alice", Source: activity.SourceWeb}, Status: 200}

	t.Run("Off", func(t *testing.T) {
		p := newPurgeTestPhoto(t)
		_, err := DeletePhotoRecorded(p.photo, true, true, entry)
		require.NoError(t, err)
	})

	log := activitytest.Start(t)

	t.Run("Success", func(t *testing.T) {
		p := newPurgeTestPhoto(t)
		require.NoError(t, os.MkdirAll(filepath.Dir(p.original), fs.ModeDir))
		require.NoError(t, os.WriteFile(p.original, []byte("raw"), fs.ModeFile))
		files := p.photo.AllFiles()
		require.Len(t, files, 2)
		numFiles, err := DeletePhotoRecorded(p.photo, true, true, entry)
		require.NoError(t, err)
		e := log.One(activity.ChannelDelete, activity.ActionDelete)
		assert.Equal(t, []any{"alice", "succeeded", 200, p.photo.PhotoPath + "/raw"}, []any{e.UserName, e.Outcome, e.Status, e.Path})
		assert.Equal(t, []any{"Purge Photo Test", 2.0, float64(numFiles)}, []any{e.Values["title"], e.Values["count"], e.Values["removed"]})
		assert.NotContains(t, e.Values, "parts")
		assert.Contains(t, e.Targets, p.photo.PhotoUID)

		for _, file := range files {
			assert.Contains(t, e.Targets, file.FileUID)
			assert.Contains(t, string(e.Data), file.FileHash)
			assert.Contains(t, string(e.Data), file.FileName)
		}

		assert.NotContains(t, string(e.Data), "kept")
	})
	t.Run("OriginalKept", func(t *testing.T) {
		p := newPurgeTestPhoto(t)
		require.NoError(t, os.MkdirAll(filepath.Dir(p.original), fs.ModeDir))
		require.NoError(t, os.WriteFile(p.original, []byte("raw"), fs.ModeFile))
		_, err := DeletePhotoRecorded(p.photo, true, false, entry)
		require.NoError(t, err)
		files, _ := log.One(activity.ChannelDelete, activity.ActionDelete).Values["files"].([]any)
		require.Len(t, files, 2)
		assert.Equal(t, true, files[0].(map[string]any)["kept"])
	})
	t.Run("Albums", func(t *testing.T) {
		album := entity.AlbumFixtures.Get("christmas2030")
		left := func(albums ...any) map[string]any {
			return map[string]any{"Albums": map[string]any{"old": []any{album.AlbumUID}, "new": append([]any{}, albums...), "names": map[string]any{album.AlbumUID: album.AlbumTitle}}}
		}

		for _, tc := range []struct {
			name     string
			values   entity.Values
			archive  bool
			refused  []string // Tables from which nothing can be deleted.
			unknown  bool     // The albums cannot be read after that.
			expected map[string]any
		}{
			{"Active", nil, false, nil, false, left()},
			{"Hidden", entity.Values{"photo_quality": -1}, false, nil, false, left()},
			{"Removed", entity.Values{"photo_quality": -1, "deleted_at": entity.Now()}, false, nil, false, left()},
			// It has left the albums before, and was added to this one while it was archived.
			{"Archived", nil, true, nil, false, nil},
			// The album entries are deleted before the photo.
			{"Refused", nil, false, []string{"photos"}, false, left()},
			{"EntriesRefused", nil, false, []string{"photos", "photos_albums"}, false, nil},
			{"Unknown", nil, false, []string{"photos"}, true, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				p := newPurgeTestPhoto(t)

				if tc.archive {
					require.NoError(t, p.photo.Archive())
				}

				require.NoError(t, entity.NewPhotoAlbum(p.photo.PhotoUID, album.AlbumUID).Create())

				if tc.values != nil {
					require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", p.photo.PhotoUID).UpdateColumns(tc.values).Error)
					require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("photo_uid = ?", p.photo.PhotoUID).UpdateColumn("missing", true).Error)
				}

				photo := entity.FindPhoto(*p.photo)
				require.NotNil(t, photo)

				if len(tc.refused) > 0 {
					const name = "test:refuse-delete"
					refused := false
					require.NoError(t, entity.Db().Callback().Delete().Before("gorm:delete").Register(name, func(db *gorm.DB) {
						if slices.Contains(tc.refused, db.Statement.Table) {
							refused = refused || db.Statement.Table == "photos"
							_ = db.AddError(errors.New("refused"))
						}
					}))
					require.NoError(t, entity.Db().Callback().Row().Before("gorm:row").Register(name, func(db *gorm.DB) {
						if refused && tc.unknown && db.Statement.Table == "pa" {
							_ = db.AddError(errors.New("refused"))
						}
					}))
					t.Cleanup(func() { _, _ = entity.Db().Callback().Delete().Remove(name), entity.Db().Callback().Row().Remove(name) })
				}

				_, err := DeletePhotoRecorded(photo, true, true, entry)
				require.Equal(t, len(tc.refused) > 0, err != nil)
				e := log.One(activity.ChannelDelete, activity.ActionDelete)
				assert.Equal(t, tc.expected, e.Targets[photo.PhotoUID])
				assert.Len(t, e.Targets, int(e.Values["count"].(float64))+1)
				assert.Empty(t, entry.Targets, "the entry can be used again")
			})
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		_, err := DeletePhotoRecorded(nil, true, true, entry)
		assert.Error(t, err)
		_, err = DeletePhotoRecorded(&entity.Photo{}, true, true, entry)
		assert.Error(t, err)
		assert.Empty(t, log.Events())
	})
}

// TestRecordDeletedFiles checks that all names are recorded, also if they do not fit into one entry.
func TestRecordDeletedFiles(t *testing.T) {
	const photoUID = "ps6sg6be2lvl0yh7"

	files := make(entity.Files, 40)

	for i := range files {
		files[i] = entity.File{FileUID: "fs" + strconv.Itoa(i), FileRoot: entity.RootOriginals, FileName: strings.Repeat("folder/", 20) + strconv.Itoa(i) + ".jpg", FileHash: testHash(), FileSize: 100}
	}

	RecordDeletedFiles(activity.Entry{}, photoUID, files, nil)
	log := activitytest.Start(t)

	t.Run("Parts", func(t *testing.T) {
		RecordDeletedFiles(activity.Entry{Data: map[string]any{"title": "Title"}}, photoUID, files, nil)
		events := log.Events()
		require.Greater(t, len(events), 1)
		found := 0

		for i, e := range events {
			assert.Equal(t, []any{"Title", 40.0, float64(i + 1), float64(len(events))}, []any{e.Values["title"], e.Values["count"], e.Values["part"], e.Values["parts"]})
			assert.NotContains(t, e.Values, "omitted")
			assert.Contains(t, e.Targets, photoUID)
			part, _ := e.Values["files"].([]any)
			assert.Len(t, e.Targets, len(part)+1)

			for _, file := range part {
				assert.Equal(t, files[found].FileHash, file.(map[string]any)["hash"])
				assert.Contains(t, e.Targets, files[found].FileUID)
				assert.Equal(t, 100.0, file.(map[string]any)["size"])
				found++
			}
		}

		assert.Equal(t, len(files), found)
	})
	t.Run("InvisibleCharacters", func(t *testing.T) {
		// They are stored as longer markers, which must not remove the list from the entry.
		long := make(entity.Files, 30)

		for i := range long {
			long[i] = entity.File{FileUID: "fs" + strconv.Itoa(i), FileRoot: "/", FileName: strings.Repeat("\u200b", 32) + strconv.Itoa(i) + ".jpg", FileHash: testHash()}
		}

		RecordDeletedFiles(activity.Entry{Data: map[string]any{"title": strings.Repeat("a", maxDeletedTitleBytes)}}, photoUID, long, nil)
		count := 0

		for _, e := range log.Events() {
			assert.NotContains(t, e.Values, "omitted")
			part, _ := e.Values["files"].([]any)
			count += len(part)

			for _, file := range part {
				assert.NotContains(t, file.(map[string]any)["name"], "…")
			}
		}

		assert.Equal(t, len(long), count)
	})
	t.Run("NoFiles", func(t *testing.T) {
		RecordDeletedFiles(activity.Entry{}, photoUID, nil, errors.New("failed"))
		e := log.One(activity.ChannelDelete, activity.ActionDelete)
		assert.Equal(t, []any{"failed", 0.0}, []any{e.Outcome, e.Values["count"]})
		assert.Len(t, e.Targets, 1)
	})
	t.Run("LongName", func(t *testing.T) {
		// A list has at least one file, whatever its size.
		long := entity.Files{{FileUID: "fslong", FileRoot: "/", FileName: strings.Repeat("a", 1000)}, {FileUID: "fslong2", FileRoot: "/", FileName: strings.Repeat("b", 1000)}, {FileUID: "fslong3", FileRoot: "/", FileName: strings.Repeat("c", 1000)}}
		assert.Len(t, deletedFileParts(long), 2)
	})
}

func TestFileGone(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "file.jpg")
	assert.True(t, fileGone(fileName))
	require.NoError(t, os.WriteFile(fileName, nil, fs.ModeFile))
	assert.False(t, fileGone(fileName))
	assert.False(t, fileGone(filepath.Join(fileName, "x")), "not known")
}
