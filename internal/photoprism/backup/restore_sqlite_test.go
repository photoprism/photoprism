package backup

import (
	"bufio"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/dsn"
)

// readSqliteTables returns dump as read through a sqliteTableReader with a buffer of size bytes, without the
// sentinel, which it checks is appended.
func readSqliteTables(t *testing.T, dump string, size int) string {
	t.Helper()

	out, err := io.ReadAll(newSqliteTableReader(bufio.NewReaderSize(strings.NewReader(dump), size)))
	require.NoError(t, err)

	result, found := strings.CutSuffix(string(out), string(sqliteSentinel))
	require.True(t, found, "sentinel missing")

	return result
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

func TestSqliteTableReader_Sentinel(t *testing.T) {
	read := func(dump string) (*sqliteTableReader, string, error) {
		r := newSqliteTableReader(bufio.NewReaderSize(strings.NewReader(dump), 16))
		out, err := io.ReadAll(r)
		return r, string(out), err
	}

	t.Run("LineNumber", func(t *testing.T) {
		for dump, line := range map[string]int64{
			"":                                3,
			"SELECT 1;":                       3,
			"SELECT 1;\n":                     4,
			"SELECT 1;\r\nSELECT 2;\r\n":      5,
			"CREATE TABLE t(a);\nSELECT 1;\n": 6,
			strings.Repeat("x", 40) + "\n;\n": 5,
			"SELECT 1; /* open":               3,
		} {
			r, out, err := read(dump)
			require.NoError(t, err, "%q", dump)
			assert.Equal(t, line, r.sentinel.Load(), "%q", dump)
			assert.Equal(t, "BEGIN;", strings.Split(out, "\n")[line-1], "%q", dump)
		}
	})
	t.Run("EndsInLineComment", func(t *testing.T) {
		_, out, err := read("COMMIT;\n-- end")
		require.NoError(t, err)
		assert.Equal(t, "COMMIT;\n-- end"+string(sqliteSentinel), out)
	})
	t.Run("EndsWithinStatement", func(t *testing.T) {
		for _, dump := range []string{
			"BEGIN TRANSACTION;\nINSERT INTO t VALUES(1",
			"BEGIN TRANSACTION;\nINSERT INTO t VALUES('a;\n",
			"CREATE TABLE [a",
			"COMMIT",
		} {
			_, out, err := read(dump)
			require.NoError(t, err, "%q", dump)
			assert.Equal(t, dump+string(sqliteSentinel), out, "%q", dump)
		}
	})
	t.Run("EndsWithinBlockComment", func(t *testing.T) {
		_, out, err := read("BEGIN TRANSACTION;\n/* ;")
		require.NoError(t, err)
		assert.Equal(t, "BEGIN TRANSACTION;\n/* ;*/"+string(sqliteSentinel), out)
	})
	t.Run("ShellLines", func(t *testing.T) {
		for _, line := range []string{"# it's a comment", ".print it's", "#" + strings.Repeat("'", 40)} {
			dump := line + "\nCREATE TABLE t(a);\n"
			_, out, err := read(dump)
			require.NoError(t, err)
			assert.Equal(t, line+"\nDROP TABLE IF EXISTS t;\nCREATE TABLE t(a);\n"+string(sqliteSentinel), out, "%q", line)
		}
	})
	t.Run("DotInStatement", func(t *testing.T) {
		_, out, err := read("INSERT INTO t VALUES(1,\n.5, 'it''s');\nCREATE TABLE u(a);\n")
		require.NoError(t, err)
		assert.Contains(t, out, "\nDROP TABLE IF EXISTS u;\nCREATE TABLE u(a);\n")
	})
	t.Run("ReadError", func(t *testing.T) {
		r := newSqliteTableReader(bufio.NewReaderSize(io.MultiReader(strings.NewReader("SELECT 1;\n"), iotest.ErrReader(io.ErrUnexpectedEOF)), 16))
		out, err := io.ReadAll(r)
		assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
		assert.Equal(t, "SELECT 1;\n", string(out))
		assert.Zero(t, r.sentinel.Load())
	})
}

func TestSqliteTableReader_EndedInTransaction(t *testing.T) {
	r := newSqliteTableReader(bufio.NewReader(strings.NewReader("SELECT 1;\n")))
	_, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, int64(4), r.sentinel.Load())

	t.Run("Sentinel", func(t *testing.T) {
		assert.True(t, r.endedInTransaction(errors.New("Error near line 4: cannot start a transaction within a transaction")))
		assert.True(t, r.endedInTransaction(errors.New("Error: near line 4: cannot start a transaction within a transaction")))
	})
	t.Run("OtherLine", func(t *testing.T) {
		assert.False(t, r.endedInTransaction(errors.New("Error near line 3: cannot start a transaction within a transaction")))
		assert.False(t, r.endedInTransaction(errors.New("Error near line 44: cannot start a transaction within a transaction")))
	})
	t.Run("OtherError", func(t *testing.T) {
		assert.False(t, r.endedInTransaction(errors.New("Error near line 4: no such table: t")))
		assert.False(t, r.endedInTransaction(nil))
	})
	t.Run("WithOtherError", func(t *testing.T) {
		assert.False(t, r.endedInTransaction(errors.New("Error near line 1: database is locked; Error near line 4: cannot start a transaction within a transaction")))
	})
	t.Run("NoSentinel", func(t *testing.T) {
		empty := newSqliteTableReader(bufio.NewReader(strings.NewReader("")))
		assert.False(t, empty.endedInTransaction(errors.New("Error near line 0: cannot start a transaction within a transaction")))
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

	restore := func(t *testing.T, dbFile, dump string) error {
		t.Helper()
		return preparedRestore{cmd: sqliteRestoreCmd(bin, dbFile), driver: dsn.DriverSQLite3}.run(strings.NewReader(dump))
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
		require.NoError(t, restore(t, emptyFile, dump))
		assert.NoFileExists(t, emptyFile+"-journal")

		populatedFile := filepath.Join(dir, "populated.db")
		require.NoError(t, restore(t, populatedFile, dump))
		sqlite(t, populatedFile, "UPDATE users SET name = 'changed'; INSERT INTO photos(title) VALUES('c');"+
			"CREATE TABLE keep (id integer); INSERT INTO keep VALUES(7);")
		require.NoError(t, restore(t, populatedFile, dump))

		assert.Equal(t, dump, sqlite(t, emptyFile, ".dump"))
		assert.Equal(t, "1|admin\n", sqlite(t, populatedFile, "SELECT * FROM users;"))
		assert.Equal(t, "1|a\n2|b\n", sqlite(t, populatedFile, "SELECT * FROM photos ORDER BY id;"))
		assert.Equal(t, "photos|2\n", sqlite(t, populatedFile, "SELECT * FROM sqlite_sequence;"))
		assert.Equal(t, "7\n", sqlite(t, populatedFile, "SELECT * FROM keep;"))
	})
	t.Run("Cut", func(t *testing.T) {
		dbFile := filepath.Join(dir, "cut.db")
		require.NoError(t, restore(t, dbFile, dump))
		sqlite(t, dbFile, "UPDATE users SET name = 'kept';")

		beforeCommit, _, found := strings.Cut(dump, "COMMIT;")
		require.True(t, found)
		withinStatement, _, found := strings.Cut(dump, "'admin'")
		require.True(t, found)

		// A cut between statements fails at the sentinel, one within a statement with the client's error.
		withinComment := beforeCommit + "/* cut"

		for _, cut := range []string{beforeCommit, strings.TrimSuffix(beforeCommit, "\n"), withinStatement, withinComment} {
			err := restore(t, dbFile, cut)

			if cut == withinStatement {
				require.Error(t, err)
				assert.NotErrorIs(t, err, errBackupIncomplete)
			} else {
				require.ErrorIs(t, err, errBackupIncomplete, "%q", cut[len(cut)-20:])
			}

			assert.Equal(t, "1|kept\n", sqlite(t, dbFile, "SELECT * FROM users;"))
			assert.Equal(t, "1|a\n2|b\n", sqlite(t, dbFile, "SELECT * FROM photos ORDER BY id;"))
		}
	})
	t.Run("CutCrLf", func(t *testing.T) {
		dbFile := filepath.Join(dir, "cut-crlf.db")
		require.NoError(t, restore(t, dbFile, dump))

		crlf := strings.ReplaceAll(dump, "\n", "\r\n")
		cut, _, found := strings.Cut(crlf, "COMMIT;")
		require.True(t, found)

		require.ErrorIs(t, restore(t, dbFile, cut), errBackupIncomplete)
		require.NoError(t, restore(t, dbFile, crlf))
	})
	t.Run("CompleteWithTrailingLines", func(t *testing.T) {
		dbFile := filepath.Join(dir, "trailing.db")
		require.NoError(t, restore(t, dbFile, dump))
		complete, _, found := strings.Cut(dump, "COMMIT;")
		require.True(t, found)

		for _, end := range []string{"COMMIT;\n# end", "COMMIT;\n.print done\n", "COMMIT\nGO\n", "COMMIT;\n/* end", "COMMIT"} {
			sqlite(t, dbFile, "UPDATE users SET name = 'changed';")
			require.NoError(t, restore(t, dbFile, complete+end), "%q", end)
			assert.Equal(t, "1|admin\n", sqlite(t, dbFile, "SELECT * FROM users;"), "%q", end)
		}
	})
	t.Run("CompleteWithoutCommit", func(t *testing.T) {
		dbFile := filepath.Join(dir, "autocommit.db")

		require.NoError(t, restore(t, dbFile, "CREATE TABLE a (id integer);\nINSERT INTO a VALUES(1);"))
		assert.Equal(t, "1\n", sqlite(t, dbFile, "SELECT * FROM a;"))
		assert.Equal(t, "ok\n", sqlite(t, dbFile, "PRAGMA quick_check;"))
		assert.NoFileExists(t, dbFile+"-journal")
	})
}
