package backup

import (
	"path/filepath"
	"sort"
	"time"
)

// sqlBackupFilePatterns lists the patterns of database backup filenames, the dated form first.
var sqlBackupFilePatterns = []string{SqlBackupFileNamePattern, SqlBackupFileTimePattern}

// DumpFileName returns the database backup filename for the specified time in UTC, e.g. 2026-12-09_120000.sql.
func DumpFileName(t time.Time) string {
	return t.UTC().Format(SqlBackupFileTimeLayout) + ".sql"
}

// isDumpName reports whether a base name matches the names of rotated database dumps.
func isDumpName(baseName string) bool {
	for _, pattern := range sqlBackupFilePatterns {
		if matched, _ := filepath.Match(pattern, baseName); matched {
			return true
		}
	}

	return false
}

// globDumps returns the database dumps in dir with both filename forms, sorted by name,
// so a dated dump comes before the timestamped dumps of the same day.
func globDumps(dir string) (files []string, err error) {
	for _, pattern := range sqlBackupFilePatterns {
		found, globErr := globIn(dir, pattern)

		if globErr != nil {
			return nil, globErr
		}

		files = append(files, found...)
	}

	sort.Strings(files)

	return files, nil
}
