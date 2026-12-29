package photoprism

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
