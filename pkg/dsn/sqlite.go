package dsn

import "strings"

// SQLiteTestParams are the parameters of SQLite test databases, which keep their journal in memory
// and do not sync to disk, since test databases are disposable.
const SQLiteTestParams = "_busy_timeout=5000&_synchronous=OFF&_journal_mode=MEMORY"

// SQLiteTestDSN returns the DSN of an SQLite test database file with SQLiteTestParams, or the
// name unchanged if it is empty or already has parameters.
func SQLiteTestDSN(name string) string {
	if name == "" || strings.Contains(name, "?") {
		return name
	}

	return name + "?" + SQLiteTestParams
}
