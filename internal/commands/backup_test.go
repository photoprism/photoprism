package commands

import (
	"flag"
	iofs "io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/photoprism/backup"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// newBackupContext parses args against the backup command's own flags. The command is attached
// because Context.IsSet resolves a name through Command.Flags. Pass the long form: urfave copies
// an alias onto its other names in normalizeFlags during a real run, which this set does not do,
// so "-r 2" would read as set with a zero value here.
func newBackupContext(t *testing.T, args ...string) *cli.Context {
	t.Helper()

	set := flag.NewFlagSet("backup", flag.ContinueOnError)

	for _, f := range BackupCommand.Flags {
		if err := f.Apply(set); err != nil {
			t.Fatal(err)
		}
	}

	if err := set.Parse(args); err != nil {
		t.Fatal(err)
	}

	ctx := cli.NewContext(cli.NewApp(), set, nil)
	ctx.Command = BackupCommand

	return ctx
}

func TestBackupRetain(t *testing.T) {
	t.Run("UnsetTakesConfiguredValue", func(t *testing.T) {
		assert.Equal(t, 7, backupRetain(newBackupContext(t), 7))
	})
	t.Run("UnsetTakesConfiguredKeepAll", func(t *testing.T) {
		assert.Equal(t, -1, backupRetain(newBackupContext(t), -1))
	})
	t.Run("FlagOverridesConfiguredValue", func(t *testing.T) {
		assert.Equal(t, 2, backupRetain(newBackupContext(t, "--retain", "2"), 7))
	})
	t.Run("FlagKeepAllOverridesConfiguredValue", func(t *testing.T) {
		assert.Equal(t, -1, backupRetain(newBackupContext(t, "--retain", "-1"), 3))
	})
	t.Run("FlagZeroOverridesConfiguredValue", func(t *testing.T) {
		assert.Equal(t, 0, backupRetain(newBackupContext(t, "--retain", "0"), 3))
	})
}

func TestBackupIndex(t *testing.T) {
	t.Run("FileName", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "index.sql")

		require.NoError(t, backupIndex("", fileName, false, 0))
		assert.True(t, fs.FileExistsNotEmpty(fileName))
	})
	t.Run("Path", func(t *testing.T) {
		dir := t.TempDir()

		require.NoError(t, backupIndex(dir, "", false, 0))
		assertDumpCreated(t, dir)
	})
	t.Run("FileNameKeepsBackups", func(t *testing.T) {
		dir := t.TempDir()
		older := []string{filepath.Join(dir, "2020-01-01.sql"), filepath.Join(dir, "2020-01-02.sql")}

		for _, fileName := range older {
			require.NoError(t, os.WriteFile(fileName, []byte("keep"), fs.ModeFile))
		}

		require.NoError(t, backupIndex(dir, filepath.Join(dir, "index.sql"), false, 1))

		for _, fileName := range older {
			assert.FileExists(t, fileName)
		}
	})
	t.Run("ExistingFile", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "index.sql")
		require.NoError(t, os.WriteFile(fileName, []byte("keep"), fs.ModeFile))

		err := backupIndex("", fileName, false, 0)

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Contains(t, err.Error(), "failed to create database backup")
	})
}

func TestBackupCommand(t *testing.T) {
	t.Run("DatabasePath", func(t *testing.T) {
		dir := t.TempDir()

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "--database-path", dir})

		require.NoError(t, err)
		assertDumpCreated(t, dir)
	})
	t.Run("EmptyDatabasePath", func(t *testing.T) {
		defaultPath := get.Config().BackupDatabasePath()
		before := dirNames(t, defaultPath)

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "--database-path="})

		require.Error(t, err)
		assert.Equal(t, 2, ExitCode(err))
		assert.Contains(t, err.Error(), "--database-path must not be empty")
		assert.Equal(t, before, dirNames(t, defaultPath))
	})
	t.Run("EmptyIndexPath", func(t *testing.T) {
		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "--index-path="})

		require.Error(t, err)
		assert.Equal(t, 2, ExitCode(err))
		assert.Contains(t, err.Error(), "--database-path must not be empty")
	})
	t.Run("EmptyDatabasePathOnly", func(t *testing.T) {
		defaultPath := get.Config().BackupDatabasePath()
		before := dirNames(t, defaultPath)

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "--database-path="})

		require.Error(t, err)
		assert.Equal(t, 2, ExitCode(err))
		assert.Contains(t, err.Error(), "--database-path must not be empty")
		assert.Equal(t, before, dirNames(t, defaultPath))
	})
	t.Run("EmptyAlbumsPath", func(t *testing.T) {
		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-a", "--albums-path="})

		require.Error(t, err)
		assert.Equal(t, 2, ExitCode(err))
		assert.Contains(t, err.Error(), "--albums-path must not be empty")
	})
	t.Run("DatabasePathCreated", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "new", "backups")

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "--database-path", dir})

		require.NoError(t, err)
		assertDumpCreated(t, dir)
	})
	t.Run("DatabasePathNotWritable", func(t *testing.T) {
		defaultPath := get.Config().BackupDatabasePath()
		before := dirNames(t, defaultPath)

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "--database-path", notWritablePath(t)})

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Contains(t, err.Error(), "failed to create backup path")
		assert.Equal(t, before, dirNames(t, defaultPath))
	})
	t.Run("DatabasePathNotCheckedForStdout", func(t *testing.T) {
		output, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "--database-path", notWritablePath(t), "-"})

		require.NoError(t, err)
		assert.Contains(t, output, "CREATE TABLE")
	})
	t.Run("AlbumsPath", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "albums")

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-a", "--albums-path", dir})

		require.NoError(t, err)
		assert.DirExists(t, dir)
	})
	t.Run("AlbumsPathNotWritable", func(t *testing.T) {
		defaultPath := get.Config().BackupAlbumsPath()
		before := dirNames(t, defaultPath)

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-a", "--albums-path", notWritablePath(t)})

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Equal(t, before, dirNames(t, defaultPath))
	})
	t.Run("AlbumsPathNotWritableSkipsDatabase", func(t *testing.T) {
		defaultPath := get.Config().BackupDatabasePath()
		before := dirNames(t, defaultPath)

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "-a", "--albums-path", notWritablePath(t)})

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Equal(t, before, dirNames(t, defaultPath))
	})
	t.Run("BackupPathLow", func(t *testing.T) {
		dir := t.TempDir()
		for _, name := range []string{"2026-09-01_120000.sql", "2026-09-02_120000.sql", "2026-09-03_120000.sql", "2026-09-04_120000.sql"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("good "+name), fs.ModeBackupFile))
		}
		prev := config.DisableStorageCheck.Load()
		t.Cleanup(func() { config.DisableStorageCheck.Store(prev); disk.FlushFree() })
		config.DisableStorageCheck.Store(false)
		disk.FlushFree()
		disk.SetFree(dir, 1*disk.MB, 1000*disk.MB)

		_, err := RunWithTestContext(BackupCommand, []string{"backup", "-i", "--database-path", dir})

		require.ErrorIs(t, err, status.ErrInsufficientStorage)
		assert.Contains(t, err.Error(), "insufficient storage (1.0 MB free)")
		var exitErr cli.ExitCoder
		require.ErrorAs(t, err, &exitErr)
		assert.Equal(t, 1, exitErr.ExitCode())
		entries, readErr := os.ReadDir(dir)
		require.NoError(t, readErr)
		assert.Len(t, entries, 4)
	})
}

func TestEnsureBackupPath(t *testing.T) {
	t.Run("Existing", func(t *testing.T) {
		require.NoError(t, ensureBackupPath(t.TempDir()))
	})
	t.Run("Created", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "a", "b")

		require.NoError(t, ensureBackupPath(dir))
		assert.DirExists(t, dir)
	})
	t.Run("NotCreated", func(t *testing.T) {
		err := ensureBackupPath(notWritablePath(t))

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Contains(t, err.Error(), "failed to create backup path")
	})
	t.Run("NotWritable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("skipping test because root can write to read-only directories")
		}

		dir := t.TempDir()
		require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // G302: a test directory without write permission
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // G302: restores the test directory for removal

		err := ensureBackupPath(dir)

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Contains(t, err.Error(), "is not writable")
	})
}

// notWritablePath returns a path below a regular file, which cannot be created.
func notWritablePath(t *testing.T) string {
	t.Helper()

	fileName := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(fileName, []byte("file"), fs.ModeFile))

	return filepath.Join(fileName, "backups")
}

// dirNames returns the sorted relative names of all files and directories below dir, or nil if it does not exist.
func dirNames(t *testing.T, dir string) (names []string) {
	t.Helper()

	err := filepath.WalkDir(dir, func(fileName string, _ iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		} else if rel, relErr := filepath.Rel(dir, fileName); relErr != nil {
			return relErr
		} else if rel != "." {
			names = append(names, rel)
		}

		return nil
	})

	if os.IsNotExist(err) {
		return nil
	}

	require.NoError(t, err)

	return names
}

// assertDumpCreated checks that dir holds exactly one non-empty database dump with a timestamped name.
func assertDumpCreated(t *testing.T, dir string) {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, backup.SqlBackupFileTimePattern))
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.True(t, fs.FileExistsNotEmpty(files[0]), files[0])
}
