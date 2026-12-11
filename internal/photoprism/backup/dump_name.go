package backup

import (
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// sqlBackupFilePatterns lists the patterns of database backup filenames, the dated form first, plain and compressed.
var sqlBackupFilePatterns = []string{
	SqlBackupFileNamePattern,
	SqlBackupFileTimePattern,
	SqlBackupFileNamePattern + SqlBackupGzExt,
	SqlBackupFileTimePattern + SqlBackupGzExt,
}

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

// globDumps returns the database dumps in dir with both filename forms, sorted by name, so a dated dump comes
// before the timestamped dumps of the same day. A dump that exists plain and compressed is listed once, as plain.
func globDumps(dir string) (files []string, err error) {
	var found []string

	for _, pattern := range sqlBackupFilePatterns {
		matches, globErr := globIn(dir, pattern)

		if globErr != nil {
			return nil, globErr
		}

		found = append(found, matches...)
	}

	// A compressed name sorts right after its plain name, since it only adds the extension.
	sort.Strings(found)

	for _, name := range found {
		if n := len(files); n > 0 && files[n-1] == dumpStem(name) {
			continue
		}

		files = append(files, name)
	}

	return files, nil
}

// dumpStem returns the name of a dump without the compression extension, e.g. 2026-12-09_120000.sql.
func dumpStem(fileName string) string {
	return strings.TrimSuffix(fileName, SqlBackupGzExt)
}

// dumpDate returns the UTC date of a dump name as YYYY-MM-DD, if the name is a dump with a valid date.
func dumpDate(baseName string) (string, bool) {
	if !isDumpName(baseName) {
		return "", false
	}

	date := baseName[:len(time.DateOnly)]

	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", false
	}

	return date, true
}

// expiredDumps returns the dumps in files, sorted by name as globDumps returns them, that rotation removes:
// it keeps the retain newest dumps, the newest dump of each of the retain most recent dates with dumps, and
// all dumps of the latest date. A positive retain is required; a name that is not a valid date is never removed.
func expiredDumps(files []string, retain int) []string {
	if len(files) <= 1 || retain <= 0 {
		return nil
	}

	// Names start with their date, so scanning backwards finds the newest dump of each date first.
	latest := ""
	newest := make(map[string]string, min(retain, len(files)))

	for i := len(files) - 1; i >= 0; i-- {
		date, ok := dumpDate(filepath.Base(files[i]))

		if !ok {
			continue
		} else if latest == "" {
			latest = date
		}

		if _, found := newest[date]; !found {
			if len(newest) == retain {
				break
			}

			newest[date] = files[i]
		}
	}

	var expired []string

	// The retain newest dumps are kept by count, so only the names before them can expire.
	for _, fileName := range files[:max(len(files)-retain, 0)] {
		date, ok := dumpDate(filepath.Base(fileName))

		if !ok || date == latest || newest[date] == fileName {
			continue
		}

		expired = append(expired, fileName)
	}

	return expired
}
