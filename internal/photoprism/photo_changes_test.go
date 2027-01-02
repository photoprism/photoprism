package photoprism

import (
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/fs"
)

// TestPhotoChangesOnly fails if changes to pictures are recorded elsewhere than through RecordPhotoChanges.
func TestPhotoChangesOnly(t *testing.T) {
	found := 0

	for _, dir := range []string{"..", "../../plus/internal", "../../pro/internal", "../../portal/internal"} {
		if !fs.PathExists(dir) {
			continue
		}

		require.NoError(t, filepath.WalkDir(dir, func(name string, d iofs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return err
			}

			b, err := os.ReadFile(name) //nolint:gosec // G304: source file

			if !strings.Contains(string(b), "ChannelUpdate") {
				return err
			}

			found++
			assert.Contains(t, []string{"../event/activity/entry.go", "../photoprism/photo_changes.go"}, filepath.ToSlash(name))

			return err
		}))
	}

	assert.Equal(t, 2, found)
}

// TestRecordPhotoChanges checks that one action on several pictures is one entry.
func TestRecordPhotoChanges(t *testing.T) {
	const photo, other, file = "ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8", "fs6sg6bw45bnlqdw"

	actor := activity.Actor{UserUID: "uqxetse3cy5eo9z2", UserName: "alice", Source: activity.SourceWeb}
	title := changes.Changes{"Title": {Old: "A", New: "B", NewSrc: "manual"}}

	assert.False(t, TracksPhotoChanges())
	RecordPhotoChanges(actor, activity.ActionPhoto, 200, []PhotoChange{{PhotoUID: photo, Changes: title}})

	log := activitytest.Start(t)
	assert.True(t, TracksPhotoChanges())

	t.Run("Batch", func(t *testing.T) {
		RecordPhotoChanges(actor, activity.ActionBatch, 200, []PhotoChange{{PhotoUID: photo, Changes: title}, {PhotoUID: other}})
		e := log.One(activity.ChannelUpdate, activity.ActionBatch)
		assert.Equal(t, []any{"alice", actor.UserUID, "succeeded", 1.0}, []any{e.UserName, e.OwnerUID, e.Outcome, e.Values["count"]})
		assert.Len(t, e.Targets, 1, "unchanged pictures are left out")
		assert.Equal(t, map[string]any{"old": "A", "new": "B", "src": "manual"}, e.Targets[photo]["Title"])
	})
	t.Run("File", func(t *testing.T) {
		RecordPhotoChanges(actor, activity.ActionFile, 200, []PhotoChange{{PhotoUID: photo, FileUID: file, Changes: changes.Changes{"Orientation": {Old: 1, New: 6}}}})
		e := log.One(activity.ChannelUpdate, activity.ActionFile)
		assert.Equal(t, map[string]any{"old": 1.0, "new": 6.0}, e.Targets[file]["Orientation"])
		assert.Contains(t, e.Targets, photo)
		assert.Empty(t, e.Targets[photo])
	})
	t.Run("Unchanged", func(t *testing.T) {
		RecordPhotoChanges(actor, activity.ActionPhoto, 200, nil)
		RecordPhotoChanges(actor, activity.ActionPhoto, 200, []PhotoChange{{PhotoUID: photo}})
		assert.Empty(t, log.Events())
	})
}

func TestAlbumChanges(t *testing.T) {
	assert.Nil(t, AlbumChanges(nil, []string{}))
	assert.Nil(t, AlbumChanges([]string{"a"}, []string{"a"}))
	assert.Equal(t, changes.Changes{"Albums": {Old: []string{"a", "b"}, New: []string{}}}, AlbumChanges([]string{"a", "b"}, nil))
	assert.Equal(t, changes.Changes{"Albums": {Old: []string{}, New: []string{"a"}}}, AlbumChanges(nil, []string{"a"}))
}
