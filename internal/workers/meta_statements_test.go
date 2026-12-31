package workers

import (
	"io/fs"
	"path/filepath"
	"strconv"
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
	"github.com/photoprism/photoprism/pkg/dsn"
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

// dbFileName returns the name of the SQLite database file, or an existing folder for other databases.
func dbFileName(conf *config.Config) string {
	if conf.DatabaseDriver() == dsn.DriverSQLite3 {
		return conf.DatabaseFile()
	}

	return conf.ConfigPath()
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
	dbFile := fileTimes(t, dbFileName(conf))

	for range 3 {
		statements := countedMetaStatements(t, conf, func() { runMetaScheduled(t, conf) })
		assert.Len(t, statements, 1)
		assert.Empty(t, writeStatements(statements))
	}

	assert.Equal(t, files, fileTimes(t, dataPath))
	assert.Equal(t, dbFile, fileTimes(t, dbFileName(conf)))
	assert.False(t, mutex.MetaWorker.LastRun().IsZero())
}

// TestMeta_Start_Pages checks that one run visits all waiting photos once, including one that cannot be checked.
func TestMeta_Start_Pages(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	conf := config.NewMinimalTestConfigWithDb("workers-meta-pages", t.TempDir())
	pageSize := metaPageSize
	metaPageSize = 2
	t.Cleanup(func() { metaPageSize = pageSize })

	label := entity.FirstOrCreateLabel(entity.NewLabel("Pagestext", 0))
	require.NotNil(t, label)

	for _, tt := range []struct{ count, pages int }{{0, 1}, {1, 1}, {2, 2}, {5, 3}, {6, 4}} {
		t.Run(strconv.Itoa(tt.count), func(t *testing.T) {
			require.NoError(t, entity.Db().Model(&entity.Photo{}).Where("1 = 1").UpdateColumn("checked_at", time.Now()).Error)

			var photos []*entity.Photo

			for range tt.count {
				photos = append(photos, newTextPhoto(t))
			}

			// A photo without a valid UID is refused.
			if tt.count > 2 {
				invalid := entity.Values{"photo_uid": "invalid-" + strconv.Itoa(tt.count)}
				require.NoError(t, entity.Db().Model(&entity.Photo{}).Where("id = ?", photos[1].ID).UpdateColumns(invalid).Error)
			}

			agePhotos(t)

			// All photos have the same label, whose categories are loaded once per page.
			for _, photo := range photos {
				require.NoError(t, entity.NewPhotoLabel(photo.ID, label.ID, 10, entity.SrcImage).Create())
			}

			pages, categories := 0, 0

			for _, s := range countedMetaStatements(t, conf, func() { runMetaScheduled(t, conf) }) {
				if strings.Contains(s, "checked_at IS NULL") {
					pages++
				} else if strings.HasPrefix(s, "SELECT * FROM") && strings.Contains(s, "categories") {
					categories++
				}
			}

			assert.Equal(t, tt.pages, pages)
			assert.Equal(t, (tt.count+1)/2, categories)

			for i, photo := range photos {
				stored := entity.Photo{}
				require.NoError(t, entity.UnscopedDb().Take(&stored, "id = ?", photo.ID).Error)
				assert.Equal(t, tt.count > 2 && i == 1, stored.CheckedAt == nil, i)
			}
		})
	}
}
