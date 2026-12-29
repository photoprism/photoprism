package photoprism

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestCleanUp_Cache(t *testing.T) {
	// The cache folders of this config are its own, so only the files the test writes are walked.
	cfg := config.NewMinimalTestConfigWithDb("cleanup-cache", t.TempDir())
	t.Cleanup(func() {
		_ = cfg.CloseDb()
		Config().RegisterDb()
	})

	// writeCached writes the cached video of a live photo and its transcode, and returns their names.
	writeCached := func(hash string) []string {
		base := filepath.Join(cfg.MediaFileCachePath(hash), hash+fs.ExtMp4)
		names := []string{base, base + fs.ExtAvc}
		for _, name := range names {
			require.NoError(t, fs.WriteString(name, "video"))
		}
		return names
	}

	indexed := writeCached(entity.FileFixtures.Get("exampleFileName.jpg").FileHash)
	orphaned := writeCached(rnd.Base36(40))

	deleted, err := NewCleanUp(cfg).Cache(CleanUpOptions{})
	require.NoError(t, err)
	assert.Equal(t, len(orphaned), deleted)

	t.Run("Indexed", func(t *testing.T) {
		for _, name := range indexed {
			assert.FileExists(t, name)
		}
	})
	t.Run("Orphaned", func(t *testing.T) {
		for _, name := range orphaned {
			_, statErr := os.Stat(name)
			assert.True(t, os.IsNotExist(statErr), name)
		}
	})
}

// TestCleanUp_StartRecorded checks that removed pictures without files are recorded with the actor.
func TestCleanUp_StartRecorded(t *testing.T) {
	cfg := config.NewMinimalTestConfigWithDb("cleanup-start", t.TempDir())
	t.Cleanup(func() {
		_ = cfg.CloseDb()
		Config().RegisterDb()
	})
	require.NoError(t, os.WriteFile(filepath.Join(cfg.OriginalsPath(), "keep.txt"), []byte("keep"), fs.ModeFile))

	photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoTitle: "Orphan", PhotoPath: "gone", PhotoName: "orphan", PhotoQuality: -1}
	require.NoError(t, photo.Create())
	_, err := photo.Delete(false)
	require.NoError(t, err)

	log := activitytest.Start(t)
	actor := activity.Actor{UserUID: "uqxetse3cy5eo9z2", Source: activity.SourceWeb}
	_, _, _, err = NewCleanUp(cfg).Start(CleanUpOptions{Dry: true, Actor: actor})
	require.NoError(t, err)
	assert.Empty(t, log.Events())

	_, orphans, _, err := NewCleanUp(cfg).Start(CleanUpOptions{Actor: actor})
	require.NoError(t, err)
	require.Positive(t, orphans)
	events := log.Events()
	require.Len(t, events, orphans)
	found := false

	for _, e := range events {
		assert.Equal(t, []string{"delete", "delete", actor.UserUID, "web"}, []string{e.Channel, e.Action, e.UserUID, e.Source})

		if _, ok := e.Targets[photo.PhotoUID]; ok {
			found = true
			assert.Equal(t, []any{"Orphan", "gone/orphan"}, []any{e.Values["title"], e.Path})
		}
	}

	assert.True(t, found)
}
