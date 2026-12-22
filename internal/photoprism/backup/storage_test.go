package backup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/log/status"
)

func TestAlbums_InsufficientStorage(t *testing.T) {
	conf := get.Config()
	prev := config.DisableStorageCheck.Load()
	t.Cleanup(func() { config.DisableStorageCheck.Store(prev); disk.FlushFree() })
	config.DisableStorageCheck.Store(false)

	t.Run("BackupPathLow", func(t *testing.T) {
		backupPath := t.TempDir()
		disk.FlushFree()
		disk.SetFree(backupPath, 1*disk.MB, 1000*disk.MB)

		count, err := Albums(backupPath, true)

		require.ErrorIs(t, err, status.ErrInsufficientStorage)
		assert.Contains(t, err.Error(), "1.0 MB free")
		// The loop aborts before writing the first YAML.
		assert.Equal(t, 0, count)
	})
	t.Run("StoragePathLow", func(t *testing.T) {
		backupPath := t.TempDir()
		disk.FlushFree()
		disk.SetFree(conf.StoragePath(), 1*disk.MB, 1000*disk.MB)
		disk.SetFree(backupPath, 900*disk.MB, 1000*disk.MB)

		count, err := Albums(backupPath, true)

		require.NoError(t, err)
		assert.Positive(t, count)
	})
	t.Run("QuotaReached", func(t *testing.T) {
		backupPath := t.TempDir()
		withFilesQuotaReached(t, conf)

		count, err := Albums(backupPath, true)

		require.NoError(t, err)
		assert.Positive(t, count)
	})
}

// withFilesQuotaReached sets a files quota that the test fixtures exceed, restoring it when the test ends.
func withFilesQuotaReached(t *testing.T, conf *config.Config) {
	t.Helper()

	quota := conf.Options().FilesQuota
	t.Cleanup(func() { conf.Options().FilesQuota = quota; config.FlushUsageCache() })
	conf.Options().FilesQuota = 1
	config.FlushUsageCache()
	require.True(t, conf.FilesQuotaReached())
}

func TestDatabase_InsufficientStorage(t *testing.T) {
	conf := get.Config()
	testconfig.CleanupTestResetNamedOptions(t, conf, "DatabaseName", "DatabaseServer", "DatabaseUser", "DatabasePassword")
	prev := config.DisableStorageCheck.Load()
	t.Cleanup(func() { config.DisableStorageCheck.Store(prev); disk.FlushFree() })
	config.DisableStorageCheck.Store(false)

	// seedRefusal returns a backup path with an expired dump and a stale staged file, which a run must not remove.
	seedRefusal := func(t *testing.T) string {
		dir := seedDumps(t, "2026-09-01_120000.sql", "2026-09-02_120000.sql", "2026-09-03_120000.sql", "2026-09-04_120000.sql", ".2026-09-04_120000.sql.abcd1234.tmp.sql")
		old := time.Now().Add(-48 * time.Hour)
		require.NoError(t, os.Chtimes(filepath.Join(dir, ".2026-09-04_120000.sql.abcd1234.tmp.sql"), old, old))
		return dir
	}

	t.Run("BackupPathLow", func(t *testing.T) {
		dir := seedRefusal(t)
		before := dirNames(t, dir)
		disk.FlushFree()
		disk.SetFree(dir, 1*disk.MB, 1000*disk.MB)

		err := Database(dir, "", false, true, 2)

		require.ErrorIs(t, err, status.ErrInsufficientStorage)
		assert.Contains(t, err.Error(), "1.0 MB free")
		assert.Equal(t, before, dirNames(t, dir))
	})
	t.Run("FileNameDirectoryLow", func(t *testing.T) {
		dir, target := t.TempDir(), t.TempDir()
		disk.FlushFree()
		disk.SetFree(target, 1*disk.MB, 1000*disk.MB)

		err := Database(dir, filepath.Join(target, "index.sql"), false, true, 0)

		require.ErrorIs(t, err, status.ErrInsufficientStorage)
		assert.Empty(t, dirNames(t, target))
	})
	t.Run("StoragePathLow", func(t *testing.T) {
		dir := t.TempDir()
		disk.FlushFree()
		disk.SetFree(conf.StoragePath(), 1*disk.MB, 1000*disk.MB)
		disk.SetFree(dir, 900*disk.MB, 1000*disk.MB)

		require.NoError(t, Database(dir, "", false, true, 2))
		assert.Len(t, dirNames(t, dir), 1)
	})
	t.Run("QuotaReached", func(t *testing.T) {
		dir := t.TempDir()
		disk.FlushFree()
		disk.SetFree(dir, 900*disk.MB, 1000*disk.MB)
		withFilesQuotaReached(t, conf)

		require.NoError(t, Database(dir, "", false, true, 2))
		assert.Len(t, dirNames(t, dir), 1)
	})
	t.Run("CheckDisabled", func(t *testing.T) {
		dir := t.TempDir()
		config.DisableStorageCheck.Store(true)
		t.Cleanup(func() { config.DisableStorageCheck.Store(false) })
		disk.FlushFree()
		disk.SetFree(dir, 1*disk.MB, 1000*disk.MB)

		require.NoError(t, Database(dir, "", false, true, 2))
		assert.Len(t, dirNames(t, dir), 1)
	})
}

func TestDatabase_StdoutBypassesStorageGate(t *testing.T) {
	conf := get.Config()
	testconfig.CleanupTestResetNamedOptions(t, conf, "DatabaseName", "DatabaseServer", "DatabaseUser", "DatabasePassword")
	disk.FlushFree()
	t.Cleanup(disk.FlushFree)
	disk.SetFree(conf.StoragePath(), 1*disk.MB, 1000*disk.MB)

	// Stdout dumps must not be blocked by the storage gate so an operator can
	// still offload a backup (for example over ssh) when the local volume is
	// full. The actual mariadb-dump invocation will fail in this minimal
	// fixture, but the error must not be status.ErrInsufficientStorage.
	err := Database("", "-", true, true, 0)

	assert.False(t, errors.Is(err, status.ErrInsufficientStorage),
		"stdout backups must bypass the storage gate, got %v", err)
}
