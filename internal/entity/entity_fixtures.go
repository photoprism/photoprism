package entity

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity/migrate"
	"github.com/photoprism/photoprism/pkg/clean"
)

// CreateDefaultFixtures inserts default fixtures for test and production.
func CreateDefaultFixtures() {
	CreateDefaultUsers()
	CreateUnknownPlace()
	CreateUnknownLocation()
	CreateUnknownCountry()
	CreateUnknownCamera()
	CreateUnknownLens()

	// Default fixtures have fixed IDs.
	if err := SyncSequences(Db()); err != nil {
		log.Warnf("migrate: %s", clean.Error(err))
	}
}

// hasDefaultFixtureTables checks if the tables that CreateDefaultFixtures reads and writes exist.
func hasDefaultFixtureTables(db *gorm.DB) bool {
	for _, name := range []string{User{}.TableName(), Place{}.TableName(), Cell{}.TableName(),
		Country{}.TableName(), Camera{}.TableName(), Lens{}.TableName()} {
		if found, err := DbHasTable(db, name); err != nil || !found {
			return false
		}
	}

	return true
}

// ResetTestFixtures recreates database tables and test fixtures.
func ResetTestFixtures() {
	start := time.Now()

	// Make sure that the migrations and versions tables are already there, as once prevents these from being handled correctly in tests.
	if !Db().Migrator().HasTable(&migrate.Migration{}) {
		Log("migrate", "create migrations table", Db().AutoMigrate(&migrate.Migration{}))
	}
	if !Db().Migrator().HasTable(&migrate.Version{}) {
		Log("migrate", "create versions table", Db().AutoMigrate(&migrate.Version{}))
	}

	if err := Entities.Migrate(Db(), migrate.Opt(true, false, nil)); err != nil {
		log.Errorf("migrate: %s [%s]", clean.Error(err), time.Since(start))
	}

	if err := Entities.WaitForMigration(Db()); err != nil {
		log.Errorf("migrate: %s [%s]", clean.Error(err), time.Since(start))
	}

	Entities.Truncate(Db())

	FlushCaches() // Have to flush the cache here or it can prevent the default fixtures from being recreated by FirstOrCreatexxxxx.

	CreateDefaultFixtures()

	CreateTestFixtures()

	if err := SyncSequences(Db()); err != nil {
		log.Errorf("migrate: %s [%s]", clean.Error(err), time.Since(start))
	}

	FlushCaches()

	File{}.RegenerateIndex()

	log.Debugf("migrate: recreated test fixtures [%s]", time.Since(start))
}

// cleanupTestClient removes test client records within a t.Cleanup
func cleanupTestClient(t *testing.T, client *Client) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, client.Delete())
		require.NoError(t, UnscopedDb().Delete(client).Error)
	})
}

// cleanupTestKeywordFixtures removes new records created by tests, must not be used within a t.Cleanup func
func cleanupTestKeywordFixtures(t *testing.T) {
	t.Helper()
	var kwId int
	require.NoError(t, Db().Model(&Keyword{}).Select("max(id)").Scan(&kwId).Error)

	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Where("keyword_id > ?", kwId).Delete(&PhotoKeyword{}).Error)
		require.NoError(t, UnscopedDb().Where("id > ?", kwId).Delete(&Keyword{}).Error)
		FlushKeywordCache()
	})
}

// cleanupTestLabelFixtures removes new records created by tests, must not be used within a t.Cleanup func
func cleanupTestLabelFixtures(t *testing.T) {
	t.Helper()
	var lbId int
	require.NoError(t, Db().Model(&Label{}).Select("max(id)").Scan(&lbId).Error)

	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Where("label_id > ?", lbId).Delete(&PhotoLabel{}).Error)
		require.NoError(t, UnscopedDb().Where("label_id > ?", lbId).Delete(&Category{}).Error)
		require.NoError(t, UnscopedDb().Where("id > ?", lbId).Delete(&Label{}).Error)
		FlushLabelCache()
	})
}

// cleanupTestSaveLens saves a lens and flushes the cache within a t.Cleanup func
func cleanupTestSaveLens(t *testing.T, l *Lens) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Save(l).Error)
		FlushLensCache()
	})
}

// cleanupTestPhotoCounts resets PhotoCount to the value in the fixtures, must not be used within a t.Cleanup func
func cleanupTestPhotoCounts(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		WaitForAsyncJobs()
		for _, fl := range LabelFixtures {
			require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = ?", fl.ID).Updates(Values{"photo_count": fl.PhotoCount}).Error)
		}
		for _, fp := range PlaceFixtures {
			require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", fp.ID).Updates(Values{"photo_count": fp.PhotoCount}).Error)
		}
		for _, fs := range SubjectFixtures {
			require.NoError(t, UnscopedDb().Model(&Subject{}).Where("subj_uid = ?", fs.SubjUID).Updates(Values{"photo_count": fs.PhotoCount, "file_count": fs.FileCount}).Error)
		}
		require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = 1").Updates(Values{"photo_count": -1}).Error)
		require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", "zz").Updates(Values{"photo_count": -1}).Error)
	})
}
