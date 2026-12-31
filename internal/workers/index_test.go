package workers

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestIndex_Start(t *testing.T) {
	conf := config.TestConfig()

	t.Logf("database-dsn: %s", conf.DatabaseDSN())

	worker := NewIndex(conf)

	assert.IsType(t, &Index{}, worker)

	if err := worker.Start(); err != nil {
		t.Error(err)
	}
}

// TestIndex_Start_RecordsMerges verifies that pictures merged by a run without a user are recorded as such.
func TestIndex_Start_RecordsMerges(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	// The run removes fixtures without files as well.
	t.Cleanup(entity.ResetTestFixtures)

	conf := config.TestConfig()
	folder := "merge-" + rnd.Base36(8)
	fileName := filepath.Join(conf.OriginalsPath(), folder, "new.jpg")
	require.NoError(t, fs.Copy("../../pkg/fs/testdata/directory/example.jpg", fileName, false))
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(fileName)) })

	var uids []string

	// Two pictures have the name of the new file, which is added to one of them.
	for range 2 {
		photo := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: folder, PhotoName: "new", CreatedAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
		require.NoError(t, photo.Create())
		t.Cleanup(func() { _, _ = photo.DeletePermanently() })
		uids = append(uids, photo.PhotoUID)
	}

	log := activitytest.Start(t)
	require.NoError(t, NewIndex(conf).Start())

	e := log.One(activity.ChannelUpdate, activity.ActionMerge)
	assert.Equal(t, []any{"worker", ""}, []any{e.Source, e.UserUID})
	assert.Contains(t, e.Targets, uids[0])
	assert.Contains(t, e.Targets, uids[1])
}
