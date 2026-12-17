package dsn

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSQLiteTestDSN(t *testing.T) {
	t.Run("FileName", func(t *testing.T) {
		assert.Equal(t, ".api.db?"+SQLiteTestParams, SQLiteTestDSN(".api.db"))
		assert.Equal(t, SQLiteTestDB+"?_busy_timeout=5000&_synchronous=OFF&_journal_mode=MEMORY", SQLiteTestDSN(SQLiteTestDB))
	})
	t.Run("Path", func(t *testing.T) {
		assert.Equal(t, "/tmp/test/index.db?"+SQLiteTestParams, SQLiteTestDSN("/tmp/test/index.db"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", SQLiteTestDSN(""))
	})
	t.Run("WithParams", func(t *testing.T) {
		assert.Equal(t, "index.db?_busy_timeout=5000", SQLiteTestDSN("index.db?_busy_timeout=5000"))
		assert.Equal(t, SQLiteMemoryShared, SQLiteTestDSN(SQLiteMemoryShared))
	})
	t.Run("KeepsBusyTimeout", func(t *testing.T) {
		assert.Contains(t, SQLiteTestParams, Params[DriverSQLite3])
	})
}
