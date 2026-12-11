package backup

import (
	"bufio"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/dsn"
)

// readSqliteTables returns dump as read through a sqliteTableReader with a buffer of size bytes.
func readSqliteTables(t *testing.T, dump string, size int) string {
	t.Helper()

	out, err := io.ReadAll(newSqliteTableReader(bufio.NewReaderSize(strings.NewReader(dump), size)))
	require.NoError(t, err)

	return string(out)
}

func TestSqliteTableReader(t *testing.T) {
	t.Run("DropsBeforeCreate", func(t *testing.T) {
		dump := "PRAGMA foreign_keys=OFF;\nBEGIN TRANSACTION;\nCREATE TABLE `photos` (`id` integer,PRIMARY KEY (`id`));\n" +
			"INSERT INTO photos VALUES(1);\nCREATE TABLE users (id integer);\nCOMMIT;\n"
		expected := "PRAGMA foreign_keys=OFF;\nBEGIN TRANSACTION;\nDROP TABLE IF EXISTS `photos`;\nCREATE TABLE `photos` (`id` integer,PRIMARY KEY (`id`));\n" +
			"INSERT INTO photos VALUES(1);\nDROP TABLE IF EXISTS users;\nCREATE TABLE users (id integer);\nCOMMIT;\n"

		assert.Equal(t, expected, readSqliteTables(t, dump, 4096))
	})
	t.Run("QuotedNameIfNotExists", func(t *testing.T) {
		dump := "CREATE TABLE IF NOT EXISTS \"q\"\"x\" (a);\n"

		assert.Equal(t, "DROP TABLE IF EXISTS \"q\"\"x\";\n"+dump, readSqliteTables(t, dump, 4096))
	})
	t.Run("MultiLineSchema", func(t *testing.T) {
		dump := "CREATE TABLE t (a, b DEFAULT 'x\nCREATE TABLE y');\nCREATE TABLE u(a);\n"
		expected := "DROP TABLE IF EXISTS t;\nCREATE TABLE t (a, b DEFAULT 'x\nCREATE TABLE y');\nDROP TABLE IF EXISTS u;\nCREATE TABLE u(a);\n"

		assert.Equal(t, expected, readSqliteTables(t, dump, 4096))
	})
	t.Run("StringValue", func(t *testing.T) {
		dump := "INSERT INTO t VALUES(1,'a;\nCREATE TABLE other (a);\n');\n"

		assert.Equal(t, dump, readSqliteTables(t, dump, 4096))
	})
	t.Run("Comments", func(t *testing.T) {
		dump := "CREATE TABLE t (a -- it's a comment\n);\n/* ; ' */\nCREATE TABLE u (a /* ; */);\n"
		expected := "DROP TABLE IF EXISTS t;\nCREATE TABLE t (a -- it's a comment\n);\n/* ; ' */\nDROP TABLE IF EXISTS u;\nCREATE TABLE u (a /* ; */);\n"

		assert.Equal(t, expected, readSqliteTables(t, dump, 4096))
	})
	t.Run("InternalTable", func(t *testing.T) {
		dump := "CREATE TABLE sqlite_stat1(tbl,idx,stat);\nCREATE TABLE IF NOT EXISTS sqlite_sequence(name,seq);\n"

		assert.Equal(t, dump, readSqliteTables(t, dump, 4096))
	})
	t.Run("ContinuedLine", func(t *testing.T) {
		dump := "INSERT INTO t;  CREATE TABLE u(a);\n"

		assert.Equal(t, dump, readSqliteTables(t, dump, 16))
	})
	t.Run("NameAtLineEnd", func(t *testing.T) {
		dump := "CREATE TABLE a\n(x);\nCREATE TABLE b/*c*/(y);\n"
		expected := "DROP TABLE IF EXISTS a;\nCREATE TABLE a\n(x);\nDROP TABLE IF EXISTS b;\nCREATE TABLE b/*c*/(y);\n"

		assert.Equal(t, expected, readSqliteTables(t, dump, 4096))
	})
	t.Run("CRLF", func(t *testing.T) {
		dump := "BEGIN TRANSACTION;\r\nCREATE TABLE t(a);\r\nCOMMIT;\r\n"

		assert.Equal(t, "BEGIN TRANSACTION;\r\nDROP TABLE IF EXISTS t;\nCREATE TABLE t(a);\r\nCOMMIT;\r\n", readSqliteTables(t, dump, 4096))
	})
	t.Run("NoFinalLineBreak", func(t *testing.T) {
		assert.Equal(t, "DROP TABLE IF EXISTS t;\nCREATE TABLE t(a);", readSqliteTables(t, "CREATE TABLE t(a);", 4096))
	})
	t.Run("Unchanged", func(t *testing.T) {
		dump := "PRAGMA foreign_keys=OFF;\nBEGIN TRANSACTION;\nINSERT INTO t VALUES(1,'x');\nCREATE INDEX i ON t(v);\nCOMMIT;\n"

		assert.Equal(t, dump, readSqliteTables(t, dump, 16))
	})
}

func TestSqliteCreatedTable(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{name: "Backticks", line: "CREATE TABLE `photos` (`id` integer);\n", want: "`photos`"},
		{name: "DoubleQuotes", line: "CREATE TABLE \"a\"\"b\"(x);\n", want: "\"a\"\"b\""},
		{name: "Brackets", line: "CREATE TABLE [a b] (x);\n", want: "[a b]"},
		{name: "SingleQuotes", line: "CREATE TABLE 'a''b' (x);\n", want: "'a''b'"},
		{name: "Unquoted", line: "CREATE TABLE users(id);\n", want: "users"},
		{name: "IfNotExists", line: "CREATE TABLE IF NOT EXISTS \"t\" (x);\n", want: "\"t\""},
		{name: "Schema", line: "CREATE TABLE main.\"t\" (x);\n", want: "main.\"t\""},
		{name: "Internal", line: "CREATE TABLE sqlite_stat1(tbl);\n", want: ""},
		{name: "InternalQuoted", line: "CREATE TABLE \"SQLITE_x\"(a);\n", want: ""},
		{name: "Index", line: "CREATE INDEX idx ON t(a);\n", want: ""},
		{name: "Lowercase", line: "create table t(a);\n", want: ""},
		{name: "Unterminated", line: "CREATE TABLE \"t (a);\n", want: ""},
		{name: "LineBreak", line: "CREATE TABLE t\n", want: "t"},
		{name: "Comment", line: "CREATE TABLE t/* c */(a);\n", want: "t"},
		{name: "CutName", line: "CREATE TABLE photo", want: ""},
		{name: "Empty", line: "", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, string(sqliteCreatedTable([]byte(tc.line))))
		})
	}
}

func TestSqlIdentifierLen(t *testing.T) {
	t.Run("Quoted", func(t *testing.T) {
		assert.Equal(t, 6, sqlIdentifierLen([]byte(`"a""b" (`)))
		assert.Equal(t, 3, sqlIdentifierLen([]byte("`a`.")))
		assert.Equal(t, 5, sqlIdentifierLen([]byte("[a b]")))
	})
	t.Run("Unquoted", func(t *testing.T) {
		assert.Equal(t, 6, sqlIdentifierLen([]byte("photos(")))
		assert.Equal(t, 5, sqlIdentifierLen([]byte("f\xc3\xb6o_ ")))
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Equal(t, 0, sqlIdentifierLen(nil))
		assert.Equal(t, 0, sqlIdentifierLen([]byte(`"open`)))
		assert.Equal(t, 0, sqlIdentifierLen([]byte("[open")))
		assert.Equal(t, 0, sqlIdentifierLen([]byte("(a)")))
	})
}

func TestSqlScanner(t *testing.T) {
	scanned := func(parts ...string) sqlScanner {
		s := sqlScanner{start: true}

		for _, part := range parts {
			s.scan([]byte(part))
		}

		return s
	}

	t.Run("AfterStatement", func(t *testing.T) {
		s := scanned("INSERT INTO t VALUES(1);\n")
		assert.True(t, s.atStart())
	})
	t.Run("InStatement", func(t *testing.T) {
		s := scanned("CREATE TABLE t (a,\n")
		assert.False(t, s.atStart())
	})
	t.Run("InString", func(t *testing.T) {
		s := scanned("INSERT INTO t VALUES('a;\n")
		assert.False(t, s.atStart())
	})
	t.Run("DoubledQuote", func(t *testing.T) {
		s := scanned("INSERT INTO t VALUES('it''s');\n")
		assert.True(t, s.atStart())
	})
	t.Run("SplitDoubledQuote", func(t *testing.T) {
		s := scanned("INSERT INTO t VALUES('it'", "'s;", "');\n")
		assert.True(t, s.atStart())
	})
	t.Run("LineComment", func(t *testing.T) {
		s := scanned("-- don't\n")
		assert.True(t, s.atStart())
	})
	t.Run("SplitLineComment", func(t *testing.T) {
		s := scanned("SELECT 1;-", "- it's\n")
		assert.True(t, s.atStart())
	})
	t.Run("OpenBlockComment", func(t *testing.T) {
		s := scanned("SELECT 1; /* ;\n")
		assert.False(t, s.atStart())
	})
	t.Run("ClosedBlockComment", func(t *testing.T) {
		s := scanned("SELECT 1; /* ' */\n")
		assert.True(t, s.atStart())
	})
	t.Run("Brackets", func(t *testing.T) {
		s := scanned("CREATE TABLE [a;\n")
		assert.False(t, s.atStart())
	})
}

func TestSqliteTableReader_Restore(t *testing.T) {
	if get.Config().DatabaseDriver() != dsn.DriverSQLite3 {
		t.Skip("the test database is not a SQLite file")
	}

	bin := get.Config().SqliteBin()

	if ok, _ := clientAccepts(bin, "-safe", "-version"); bin == "" || !ok {
		t.Skip("sqlite3 with safe mode is not available")
	}

	sqlite := func(t *testing.T, dbFile string, sql string) string {
		t.Helper()
		out, err := exec.Command(bin, dbFile, sql).CombinedOutput() //nolint:gosec // G204: test command
		require.NoError(t, err, string(out))
		return string(out)
	}

	restore := func(t *testing.T, dbFile, dump string) {
		t.Helper()
		cmd := sqliteRestoreCmd(bin, dbFile)
		cmd.Stdin = restoreReader(dsn.DriverSQLite3, strings.NewReader(dump))
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		assert.Empty(t, string(out))
	}

	dir := t.TempDir()
	srcFile := filepath.Join(dir, "src.db")
	sqlite(t, srcFile, "CREATE TABLE `photos` (`id` integer PRIMARY KEY AUTOINCREMENT, `title` text);"+
		"CREATE TABLE users (id integer PRIMARY KEY, name text);"+
		"CREATE INDEX idx_photos_title ON photos(title);"+
		"INSERT INTO photos(title) VALUES('a'),('b');INSERT INTO users VALUES(1,'admin');")
	dump := sqlite(t, srcFile, ".dump")

	t.Run("EmptyAndPopulated", func(t *testing.T) {
		emptyFile := filepath.Join(dir, "empty.db")
		restore(t, emptyFile, dump)

		populatedFile := filepath.Join(dir, "populated.db")
		restore(t, populatedFile, dump)
		sqlite(t, populatedFile, "UPDATE users SET name = 'changed'; INSERT INTO photos(title) VALUES('c');"+
			"CREATE TABLE keep (id integer); INSERT INTO keep VALUES(7);")
		restore(t, populatedFile, dump)

		assert.Equal(t, dump, sqlite(t, emptyFile, ".dump"))
		assert.Equal(t, "1|admin\n", sqlite(t, populatedFile, "SELECT * FROM users;"))
		assert.Equal(t, "1|a\n2|b\n", sqlite(t, populatedFile, "SELECT * FROM photos ORDER BY id;"))
		assert.Equal(t, "photos|2\n", sqlite(t, populatedFile, "SELECT * FROM sqlite_sequence;"))
		assert.Equal(t, "7\n", sqlite(t, populatedFile, "SELECT * FROM keep;"))
	})
	t.Run("CutBeforeCommit", func(t *testing.T) {
		dbFile := filepath.Join(dir, "cut.db")
		restore(t, dbFile, dump)
		sqlite(t, dbFile, "UPDATE users SET name = 'kept';")

		cut, _, found := strings.Cut(dump, "COMMIT;")
		require.True(t, found)
		restore(t, dbFile, cut)

		assert.Equal(t, "1|kept\n", sqlite(t, dbFile, "SELECT * FROM users;"))
		assert.Equal(t, "1|a\n2|b\n", sqlite(t, dbFile, "SELECT * FROM photos ORDER BY id;"))
	})
}
