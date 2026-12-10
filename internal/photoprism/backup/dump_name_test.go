package backup

import (
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDumpFileName(t *testing.T) {
	t.Run("UTC", func(t *testing.T) {
		assert.Equal(t, "2026-12-09_120005.sql", DumpFileName(time.Date(2026, 12, 9, 12, 0, 5, 999, time.UTC)))
	})
	t.Run("OtherZone", func(t *testing.T) {
		zone := time.FixedZone("UTC+1", 3600)
		assert.Equal(t, "2026-12-08_230000.sql", DumpFileName(time.Date(2026, 12, 9, 0, 0, 0, 0, zone)))
	})
	t.Run("MatchesPattern", func(t *testing.T) {
		name := DumpFileName(time.Now())
		matched, err := filepath.Match(SqlBackupFileTimePattern, name)
		require.NoError(t, err)
		assert.True(t, matched, name)
		assert.True(t, isDumpName(name), name)
	})
	t.Run("SortsAfterDatedName", func(t *testing.T) {
		names := []string{"2026-12-10.sql", DumpFileName(time.Date(2026, 12, 9, 18, 0, 0, 0, time.UTC)), "2026-12-09.sql", DumpFileName(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))}
		sort.Strings(names)
		assert.Equal(t, []string{"2026-12-09.sql", "2026-12-09_120000.sql", "2026-12-09_180000.sql", "2026-12-10.sql"}, names)
	})
}

func TestGlobDumps(t *testing.T) {
	t.Run("BothForms", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_180000.sql", "2026-12-08.sql", "2026-12-09_120000.sql", ".2026-12-09_120000.sql.abcd1234.tmp.sql", "manual.sql", "2026-12-09_1200.sql")

		files, err := globDumps(dir)

		require.NoError(t, err)
		assert.Equal(t, []string{filepath.Join(dir, "2026-12-08.sql"), filepath.Join(dir, "2026-12-09_120000.sql"), filepath.Join(dir, "2026-12-09_180000.sql")}, files)
	})
	t.Run("SortedAcrossForms", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-10_120000.sql", "2026-12-09.sql", "2026-12-08_120000.sql")

		files, err := globDumps(dir)

		require.NoError(t, err)
		assert.Equal(t, []string{filepath.Join(dir, "2026-12-08_120000.sql"), filepath.Join(dir, "2026-12-09.sql"), filepath.Join(dir, "2026-12-10_120000.sql")}, files)
	})
	t.Run("Empty", func(t *testing.T) {
		files, err := globDumps(t.TempDir())

		require.NoError(t, err)
		assert.Empty(t, files)
	})
}
