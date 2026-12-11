package backup

import (
	"fmt"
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
	t.Run("CompressedOnce", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08.sql.gz", "2026-12-08_120000.sql.gz", "2026-12-09_120000.sql", "2026-12-09_120000.sql.gz", "2026-12-09_180000.sql", ".2026-12-09_120000.sql.gz.abcd1234.tmp.gz")

		files, err := globDumps(dir)

		require.NoError(t, err)
		assert.Equal(t, []string{
			filepath.Join(dir, "2026-12-08.sql.gz"),
			filepath.Join(dir, "2026-12-08_120000.sql.gz"),
			filepath.Join(dir, "2026-12-09_120000.sql"),
			filepath.Join(dir, "2026-12-09_180000.sql"),
		}, files)
	})
	t.Run("Empty", func(t *testing.T) {
		files, err := globDumps(t.TempDir())

		require.NoError(t, err)
		assert.Empty(t, files)
	})
}

func TestDumpDate(t *testing.T) {
	t.Run("Timestamped", func(t *testing.T) {
		date, ok := dumpDate("2026-12-09_120005.sql")
		require.True(t, ok)
		assert.Equal(t, "2026-12-09", date)
	})
	t.Run("DateOnly", func(t *testing.T) {
		date, ok := dumpDate("2026-12-09.sql")
		require.True(t, ok)
		assert.Equal(t, "2026-12-09", date)
	})
	t.Run("Compressed", func(t *testing.T) {
		date, ok := dumpDate("2026-12-09_120005.sql.gz")
		require.True(t, ok)
		assert.Equal(t, "2026-12-09", date)
	})
	t.Run("InvalidDate", func(t *testing.T) {
		for _, name := range []string{"2026-13-39.sql", "2026-00-00_120000.sql", "2026-02-30.sql"} {
			_, ok := dumpDate(name)
			assert.False(t, ok, name)
		}
	})
	t.Run("NotADump", func(t *testing.T) {
		for _, name := range []string{"", "2026-12-09", "2026-12-09.sql.bz2", "manual.sql", ".2026-12-09.sql.abcd1234.tmp.sql", "2026-12-09_1200.sql"} {
			_, ok := dumpDate(name)
			assert.False(t, ok, name)
		}
	})
}

// hourlyDumps returns the names of dumps taken every hour of the specified dates, sorted.
func hourlyDumps(dates ...string) []string {
	var names []string

	for _, date := range dates {
		for hour := 0; hour < 24; hour++ {
			names = append(names, fmt.Sprintf("/b/%s_%02d0000.sql", date, hour))
		}
	}

	return names
}

func TestExpiredDumps(t *testing.T) {
	files := []string{
		"/b/2026-12-01.sql",
		"/b/2026-12-01_120000.sql",
		"/b/2026-12-02_120000.sql",
		"/b/2026-12-10.sql",
		"/b/2026-12-10_080000.sql",
		"/b/2026-12-10_200000.sql",
		"/b/2026-12-30_110000.sql",
		"/b/2026-12-30_115000.sql",
	}

	t.Run("OlderDaysKeepTheirNewest", func(t *testing.T) {
		assert.Equal(t, []string{files[0], files[1], files[3], files[4]}, expiredDumps(files, 3))
	})
	t.Run("DaysWithGaps", func(t *testing.T) {
		gaps := []string{"/b/2026-12-01_120000.sql", "/b/2026-12-02_120000.sql", "/b/2026-12-10_120000.sql", "/b/2026-12-30_120000.sql"}
		assert.Equal(t, gaps[:2], expiredDumps(gaps, 2))
	})
	t.Run("LatestDayKeepsAll", func(t *testing.T) {
		assert.Equal(t, files[:6], expiredDumps(files, 1))
	})
	t.Run("LongPause", func(t *testing.T) {
		assert.Nil(t, expiredDumps(files, 10))
		assert.Nil(t, expiredDumps([]string{"/b/2025-01-01_120000.sql", "/b/2025-06-01_120000.sql", "/b/2026-12-11_120000.sql"}, 3))
	})
	t.Run("CustomerTwoDumpsPerDay", func(t *testing.T) {
		var dumps []string
		for day := 1; day <= 10; day++ {
			dumps = append(dumps, fmt.Sprintf("/b/2026-12-%02d_120000.sql", day), fmt.Sprintf("/b/2026-12-%02d_180000.sql", day))
		}
		// The 14 newest dumps keep both dumps of the last 7 days; older days keep their newest dump.
		assert.Equal(t, []string{"/b/2026-12-01_120000.sql", "/b/2026-12-02_120000.sql", "/b/2026-12-03_120000.sql"}, expiredDumps(dumps, 14))
	})
	t.Run("CountKeepsNewest", func(t *testing.T) {
		dumps := []string{"/b/2026-12-09_030000.sql", "/b/2026-12-09_150000.sql", "/b/2026-12-09_210000.sql", "/b/2026-12-10_030000.sql"}
		// The 3 newest dumps span two days, so the earlier dumps of the older day stay too.
		assert.Equal(t, dumps[:1], expiredDumps(dumps, 3))
	})
	t.Run("HourlySchedule", func(t *testing.T) {
		hourly := hourlyDumps("2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11")
		expired := expiredDumps(hourly, 3)
		require.Len(t, expired, len(hourly)-24-2)
		assert.NotContains(t, expired, "/b/2026-12-10_230000.sql")
		assert.NotContains(t, expired, "/b/2026-12-09_230000.sql")
		assert.Contains(t, expired, "/b/2026-12-10_220000.sql")
		assert.Contains(t, expired, "/b/2026-12-08_230000.sql")

		for _, name := range hourly[len(hourly)-24:] {
			assert.NotContains(t, expired, name)
		}
	})
	t.Run("ManualExtrasToday", func(t *testing.T) {
		dumps := []string{"/b/2026-12-09_030000.sql", "/b/2026-12-10_030000.sql", "/b/2026-12-11_030000.sql", "/b/2026-12-11_091500.sql", "/b/2026-12-11_101500.sql", "/b/2026-12-11_111500.sql"}
		assert.Nil(t, expiredDumps(dumps, 3))
	})
	t.Run("ManualExtrasYesterday", func(t *testing.T) {
		dumps := []string{"/b/2026-12-09_030000.sql", "/b/2026-12-10_030000.sql", "/b/2026-12-10_171500.sql", "/b/2026-12-11_030000.sql"}
		assert.Nil(t, expiredDumps(dumps, 3))
		assert.Equal(t, dumps[:2], expiredDumps(dumps, 2))
	})
	t.Run("KeepsInvalidNames", func(t *testing.T) {
		odd := []string{"/b/2026-00-00.sql", "/b/2026-11-01_120000.sql", "/b/2026-11-02_120000.sql", "/b/2026-13-39.sql"}
		assert.Equal(t, odd[1:2], expiredDumps(odd, 1))
	})
	t.Run("KeepsNewest", func(t *testing.T) {
		assert.Nil(t, expiredDumps(files[7:], 1))
		assert.Nil(t, expiredDumps([]string{"/b/2026-11-01_120000.sql", "/b/2099-99-99.sql"}, 1))
	})
	t.Run("FutureDates", func(t *testing.T) {
		// Each distinct valid date takes one slot, however many names carry it.
		future := []string{"/b/2026-12-10_120000.sql", "/b/2026-12-11_120000.sql", "/b/2099-01-01.sql", "/b/2099-01-01_100000.sql"}
		assert.Equal(t, future[:1], expiredDumps(future, 2))
	})
	t.Run("NoRotation", func(t *testing.T) {
		assert.Nil(t, expiredDumps(files, 0))
		assert.Nil(t, expiredDumps(files, -1))
		assert.Nil(t, expiredDumps(nil, 1))
	})
	t.Run("LargeRetain", func(t *testing.T) {
		assert.Nil(t, expiredDumps(files, int(^uint(0)>>1)))
	})
}

func TestDumpStem(t *testing.T) {
	assert.Equal(t, "/b/2026-12-09_120000.sql", dumpStem("/b/2026-12-09_120000.sql.gz"))
	assert.Equal(t, "/b/2026-12-09_120000.sql", dumpStem("/b/2026-12-09_120000.sql"))
	assert.Equal(t, "2026-12-09.sql", dumpStem("2026-12-09.sql.gz"))
}
