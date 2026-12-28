package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// openAuditEventDb returns a new SQLite database with empty audit event tables.
func openAuditEventDb(t *testing.T) *gorm.DB {
	t.Helper()

	db := openTestDb(t)

	require.NoError(t, db.AutoMigrate(&AuditEvent{}, &AuditEventTarget{}, &AuditEventHead{}))

	return db
}

func TestAuditEventHead_TableName(t *testing.T) {
	assert.Equal(t, "audit_events_head", AuditEventHead{}.TableName())
	assert.Contains(t, Entities, AuditEventHead{}.TableName())
	assert.NotContains(t, TransferLogTables, AuditEventHead{}.TableName())
}

func TestCreateAuditEventHead(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		db := openAuditEventDb(t)

		require.NoError(t, CreateAuditEventHead(db))

		var head AuditEventHead

		require.NoError(t, db.Take(&head).Error)
		assert.Equal(t, AuditEventHead{ID: AuditEventHeadID}, head)
	})
	t.Run("KeepsHead", func(t *testing.T) {
		db := openAuditEventDb(t)
		want := AuditEventHead{ID: AuditEventHeadID, EventID: 7, RowHash: "hash", KeyID: "key", Writes: 3}

		require.NoError(t, db.Create(&want).Error)
		require.NoError(t, CreateAuditEventHead(db))

		var heads []AuditEventHead

		require.NoError(t, db.Find(&heads).Error)
		assert.Equal(t, []AuditEventHead{want}, heads)
	})
	t.Run("EventsWithoutHead", func(t *testing.T) {
		db := openAuditEventDb(t)

		require.NoError(t, db.Create(&AuditEvent{ID: 7, EventTime: Now()}).Error)
		require.NoError(t, CreateAuditEventHead(db))

		var count int64

		require.NoError(t, db.Model(&AuditEventHead{}).Count(&count).Error)
		assert.Zero(t, count)
	})
	t.Run("NoTable", func(t *testing.T) {
		assert.Error(t, CreateAuditEventHead(openTestDb(t)))
	})
	t.Run("NoDatabase", func(t *testing.T) {
		assert.Error(t, CreateAuditEventHead(nil))
	})
	t.Run("Repeated", func(t *testing.T) {
		db := UnscopedDb()

		var before, after AuditEventHead

		require.NoError(t, db.Take(&before).Error)
		require.NoError(t, db.Model(&AuditEventHead{}).Where("id = ?", AuditEventHeadID).UpdateColumn("row_hash", "test").Error)
		t.Cleanup(func() { require.NoError(t, db.Save(&before).Error) })

		require.NoError(t, CreateAuditEventHead(db))
		require.NoError(t, db.Take(&after).Error)
		assert.Equal(t, "test", after.RowHash)
	})
	t.Run("DefaultFixtures", func(t *testing.T) {
		var head AuditEventHead

		require.NoError(t, UnscopedDb().Take(&head).Error)
		assert.EqualValues(t, AuditEventHeadID, head.ID)
	})
}
