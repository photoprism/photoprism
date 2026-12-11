package commands

import (
	"flag"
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

		require.NoError(t, backupIndex(get.Config(), "", fileName, false, 0))
		assert.True(t, fs.FileExistsNotEmpty(fileName))
	})
	t.Run("Path", func(t *testing.T) {
		dir := t.TempDir()

		require.NoError(t, backupIndex(get.Config(), dir, "", false, 0))
		assertDumpCreated(t, dir)
	})
	t.Run("FileNameKeepsBackups", func(t *testing.T) {
		dir := t.TempDir()
		older := []string{filepath.Join(dir, "2020-01-01.sql"), filepath.Join(dir, "2020-01-02.sql")}

		for _, fileName := range older {
			require.NoError(t, os.WriteFile(fileName, []byte("keep"), fs.ModeFile))
		}

		require.NoError(t, backupIndex(get.Config(), dir, filepath.Join(dir, "index.sql"), false, 1))

		for _, fileName := range older {
			assert.FileExists(t, fileName)
		}
	})
	t.Run("ExistingFile", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "index.sql")
		require.NoError(t, os.WriteFile(fileName, []byte("keep"), fs.ModeFile))

		err := backupIndex(get.Config(), "", fileName, false, 0)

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

// assertDumpCreated checks that dir holds exactly one non-empty database dump with a timestamped name.
func assertDumpCreated(t *testing.T, dir string) {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, backup.SqlBackupFileTimePattern))
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.True(t, fs.FileExistsNotEmpty(files[0]), files[0])
}
