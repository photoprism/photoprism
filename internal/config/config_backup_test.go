package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestConfig_BackupPath(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Contains(t, c.BackupPath(""), "/storage/testdata/backup")
}

func TestConfig_BackupBasePath(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Contains(t, c.BackupBasePath(), "/storage/testdata/backup")
	path := c.options.BackupPath
	c.options.BackupPath = "./"
	assert.Contains(t, c.BackupBasePath(), "/photoprism/internal/config")
	c.options.BackupPath = path
}

func TestConfig_BackupSchedule(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Contains(t, c.BackupSchedule(), " * * *")
	schedule := c.options.BackupSchedule
	c.options.BackupSchedule = ""
	assert.Equal(t, "", c.BackupSchedule())
	c.options.BackupSchedule = "invalid"
	assert.Equal(t, "", c.BackupSchedule())
	c.options.BackupSchedule = schedule
}

func TestConfig_BackupRetain(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, 7, DefaultBackupRetain)
	assert.Equal(t, DefaultBackupRetain, c.BackupRetain())
	retain := c.options.BackupRetain
	c.options.BackupRetain = -3
	assert.Equal(t, -1, c.BackupRetain())
	c.options.BackupRetain = 0
	assert.Equal(t, DefaultBackupRetain, c.BackupRetain())
	c.options.BackupRetain = retain
}

// backupRetainFromCli returns the BackupRetain option that a copy of the global flag sets for args.
func backupRetainFromCli(t *testing.T, args ...string) int {
	t.Helper()

	var o Options

	app := cli.NewApp()

	for _, f := range Flags {
		if intFlag, ok := f.Flag.(*cli.IntFlag); ok && intFlag.Name == "backup-retain" {
			flagCopy := *intFlag
			app.Flags = append(app.Flags, &flagCopy)
		}
	}

	require.Len(t, app.Flags, 1)
	app.Action = func(ctx *cli.Context) error { return ApplyCliContext(&o, ctx) }
	require.NoError(t, app.Run(append([]string{"photoprism"}, args...)))

	return o.BackupRetain
}

func TestBackupRetainFlag(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		unsetEnv(t, "PHOTOPRISM_BACKUP_RETAIN")
		assert.Equal(t, DefaultBackupRetain, backupRetainFromCli(t))
	})
	t.Run("Number", func(t *testing.T) {
		unsetEnv(t, "PHOTOPRISM_BACKUP_RETAIN")
		assert.Equal(t, 7, backupRetainFromCli(t, "--backup-retain", "7"))
	})
	t.Run("KeepAll", func(t *testing.T) {
		unsetEnv(t, "PHOTOPRISM_BACKUP_RETAIN")
		assert.Equal(t, -1, backupRetainFromCli(t, "--backup-retain", "-1"))
	})
	t.Run("Environment", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_BACKUP_RETAIN", "5")
		assert.Equal(t, 5, backupRetainFromCli(t))
	})
}

func TestOptions_LoadBackupRetain(t *testing.T) {
	cases := map[string]int{
		"BackupRetain: 3":  3,
		"BackupRetain: 14": 14,
		"BackupRetain: -1": -1,
		"BackupRetain: 0":  0,
	}

	for content, want := range cases {
		fileName := filepath.Join(t.TempDir(), "options.yml")
		require.NoError(t, os.WriteFile(fileName, []byte(content+"\n"), fs.ModeFile))

		var o Options
		require.NoError(t, o.Load(fileName), content)
		assert.Equal(t, want, o.BackupRetain, content)
	}
}

func TestConfig_BackupDatabase(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.True(t, c.BackupDatabase())
	c.options.DisableBackups = true
	assert.False(t, c.BackupDatabase())
	c.options.DisableBackups = false
	c.options.BackupDatabase = false
	assert.False(t, c.BackupDatabase())
	c.options.BackupDatabase = true
	assert.True(t, c.BackupDatabase())
}

func TestConfig_BackupDatabasePath(t *testing.T) {
	c := NewConfig(CliTestContext())
	// Ensure DB defaults (SQLite) so path resolves to sqlite backup path
	c.options.DatabaseDriver = ""
	c.options.DatabaseDSN = ""
	assert.Contains(t, c.BackupDatabasePath(), "/storage/testdata/backup/sqlite")
}

func TestConfig_BackupAlbums(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.True(t, c.BackupAlbums())
	c.options.DisableBackups = true
	assert.False(t, c.BackupAlbums())
	c.options.DisableBackups = false
	c.options.BackupAlbums = false
	assert.False(t, c.BackupAlbums())
	c.options.BackupAlbums = true
	assert.True(t, c.BackupAlbums())
}

func TestConfig_BackupAlbumsPath(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Contains(t, c.BackupAlbumsPath(), "/albums")
}

func TestConfig_DisableBackups(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.False(t, c.DisableBackups())
	c.options.DisableBackups = true
	assert.True(t, c.DisableBackups())
	c.options.DisableBackups = false
	assert.False(t, c.DisableBackups())
}
