package workers

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sqlcount"
	"github.com/photoprism/photoprism/internal/mutex"
)

// countedMetaStatements runs fn with a counted connection to the config's database and returns its statements.
func countedMetaStatements(t *testing.T, conf *config.Config, fn func()) []string {
	t.Helper()

	p, err := sqlcount.OpenGorm(conf.DatabaseDriver(), conf.DatabaseDSN(), func(pool gorm.ConnPool) (*gorm.DB, error) {
		return entity.OpenDbConn(conf.DatabaseDriver(), conf.DatabaseDSN(), pool)
	})
	require.NoError(t, err)

	entity.SetDbProvider(p)

	defer func() {
		entity.SetDbProvider(conf)
		_ = p.Close()
	}()

	p.Counter.Start()
	fn()

	return p.Counter.Stop()
}

// writeStatements returns the statements that are not queries.
func writeStatements(statements []string) (result []string) {
	for _, s := range statements {
		if !strings.HasPrefix(strings.TrimSpace(strings.ToUpper(s)), "SELECT") {
			result = append(result, s)
		}
	}

	return result
}

// fileTimes returns the modification times of the files and folders in the directory by name.
func fileTimes(t *testing.T, dir string) map[string]time.Time {
	t.Helper()

	result := make(map[string]time.Time)

	require.NoError(t, filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, infoErr := d.Info()

		if infoErr != nil {
			return infoErr
		}

		result[name] = info.ModTime()

		return nil
	}))

	return result
}

// runMetaScheduled runs the worker with the same settings as the server.
func runMetaScheduled(t *testing.T, conf *config.Config) {
	t.Helper()
	require.NoError(t, NewMeta(conf).Start(time.Minute, entity.MetadataUpdateInterval, false))
}

// TestMeta_Start_Idle checks that runs without anything to do issue a single query and write nothing.
func TestMeta_Start_Idle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	dataPath := t.TempDir()
	conf := config.NewMinimalTestConfigWithDb("workers-meta-idle", dataPath)
	conf.Options().SidecarYaml = true
	conf.Options().DisableBackups = false

	for range 2 {
		agePhotos(t)
		runMetaScheduled(t, conf)
	}

	// Photos saved just now would be skipped.
	agePhotos(t)

	files := fileTimes(t, dataPath)

	for range 3 {
		statements := countedMetaStatements(t, conf, func() { runMetaScheduled(t, conf) })
		assert.Len(t, statements, 1)
		assert.Empty(t, writeStatements(statements))
	}

	assert.Equal(t, files, fileTimes(t, dataPath))
	assert.False(t, mutex.MetaWorker.LastRun().IsZero())
}
