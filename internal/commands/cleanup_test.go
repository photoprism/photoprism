package commands

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestCleanUpCommand checks dry and real runs of the cleanup command after a purge of a missing original.
func TestCleanUpCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode, as it runs the command in a child process.")
	}
	if commandTestProcess(t) {
		return
	}
	c := resetConfigAndDB(t)
	clearCommandTestIndex(t)
	t.Cleanup(func() {
		// Purge command causes UnknownPlace to be updated in the database, which is then collected by subsequent commands, updating the in memory value.
		// Have to reset it here, so the cleanups will correctly populate the database in MariaDB and Postgres.
		entity.UnknownPlace.PhotoCount = -1
	})
	l := newCommandTestLibrary(t, c, "cleanup-"+rnd.Base36(8))
	logs := captureCommandTestLog(t)
	_, err := RunWithTestContext(PurgeCommand, []string{"purge"})
	require.NoError(t, err)
	require.Contains(t, logs.Take(), "purged 1 file and 1 photo")
	before := newCommandTestSnapshot(t, c)
	t.Run("DryRun", func(t *testing.T) {
		_, err := RunWithTestContext(CleanUpCommand, []string{"cleanup", "--dry-run"})
		require.NoError(t, err)
		out := logs.Take()
		assert.Contains(t, out, "dry run, nothing will actually be removed")
		assert.Contains(t, out, l.missing.String()+" would be removed from index")
		// Sidecar files are found only by a real run, so the dry run counts index entries and cache files.
		assert.Contains(t, out, "cleanup: would remove 1 index entry and related sidecar files")
		assert.Contains(t, out, "cleanup: would delete 2 files from cache")
		assert.Contains(t, out, "would remove 1 index entry and delete 2 files from cache in ")
		assert.NotRegexp(t, `(?i)\b(removed|deleted) (\d|\S+ from )`, out)
		before.assertUntouched(t)
	})
	t.Run("CleanUp", func(t *testing.T) {
		_, err := RunWithTestContext(CleanUpCommand, []string{"cleanup"})
		require.NoError(t, err)
		out := logs.Take()
		assert.Contains(t, out, "removed "+l.missing.String()+" from index")
		assert.Contains(t, out, "cleanup: removed 1 index entry and deleted 3 sidecar files")
		assert.Contains(t, out, "cleanup: deleted 2 files from cache")
		assert.Contains(t, out, "removed 5 files in ")
		l.assertRemoved(t)
		assert.Equal(t, []bool{false, false, false, false}, l.remaining())
		// Only the rows and files of the removed picture and the orphaned cache file are gone.
		removed := []string{l.preview, l.yaml, l.json, l.thumb, l.stray}
		stored := slices.DeleteFunc(slices.Clone(before.storage), func(name string) bool { return slices.Contains(removed, name) })
		assert.Equal(t, stored, commandTestStorage(t, c))
		photos, files := commandTestIndex(t)
		assert.Equal(t, slices.DeleteFunc(slices.Clone(before.photos), func(p entity.Photo) bool { return p.PhotoUID == l.missing.PhotoUID }), photos)
		assert.Equal(t, slices.DeleteFunc(slices.Clone(before.files), func(f entity.File) bool { return f.PhotoUID == l.missing.PhotoUID }), files)
	})
	t.Run("Again", func(t *testing.T) {
		// A cleaned up library has nothing left to remove.
		before = newCommandTestSnapshot(t, c)
		_, err := RunWithTestContext(CleanUpCommand, []string{"cleanup"})
		require.NoError(t, err)
		assert.NotRegexp(t, `removed \d+ files? in`, logs.Take())
		before.assertUnchanged(t)
	})
}

// TestCleanUpCommandPurgeHard checks that a purge with --hard leaves the same files as a purge and a cleanup,
// apart from the thumbnail that the next cleanup removes.
func TestCleanUpCommandPurgeHard(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode, as it runs the command in a child process.")
	}
	if commandTestProcess(t) {
		return
	}
	c := resetConfigAndDB(t)
	clearCommandTestIndex(t)
	t.Cleanup(func() {
		// Purge command causes UnknownPlace to be updated in the database, which is then collected by subsequent commands, updating the in memory value.
		// Have to reset it here, so the cleanups will correctly populate the database in MariaDB and Postgres.
		entity.UnknownPlace.PhotoCount = -1
	})
	hard := newCommandTestLibrary(t, c, "hard-"+rnd.Base36(8))
	_, err := RunWithTestContext(PurgeCommand, []string{"purge", "--hard"})
	require.NoError(t, err)
	assert.Equal(t, []bool{false, false, false, true}, hard.remaining())
	soft := newCommandTestLibrary(t, c, "soft-"+rnd.Base36(8))
	_, err = RunWithTestContext(PurgeCommand, []string{"purge"})
	require.NoError(t, err)
	assert.Equal(t, []bool{true, true, true, true}, soft.remaining())
	_, err = RunWithTestContext(CleanUpCommand, []string{"cleanup"})
	require.NoError(t, err)
	assert.Equal(t, []bool{false, false, false, false}, soft.remaining())
	assert.Equal(t, soft.remaining(), hard.remaining())
	hard.assertRemoved(t)
	soft.assertRemoved(t)
}
