package backup

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
)

var (
	// sqliteCreateTable starts a statement in a SQLite dump that creates a table.
	sqliteCreateTable = []byte("CREATE TABLE ")
	// sqliteIfNotExists may follow sqliteCreateTable in a dump.
	sqliteIfNotExists = []byte("IF NOT EXISTS ")
	// sqliteDropTable starts the statement sqliteTableReader inserts before a table is created.
	sqliteDropTable = []byte("DROP TABLE IF EXISTS ")
	// sqliteSentinel follows a SQLite dump, ending any statement it left open, so that an open transaction fails the restore.
	sqliteSentinel = []byte("\n;\nBEGIN;\n")
	// sqliteCommentEnd precedes sqliteSentinel when the dump ends within a block comment.
	sqliteCommentEnd = []byte("*/")
	// errBackupIncomplete is returned for a dump that ended before it was complete.
	errBackupIncomplete = errors.New("backup ended before it was complete")
)

// sqliteTableReader passes a SQLite dump on unchanged, except that each statement creating a table is preceded
// by one dropping that table if it exists, so a restore replaces the tables in the dump and leaves others as
// they are. Statements are found with sqlScanner, so text in quotes or comments that looks like one is passed on,
// and lines the client handles itself (# comments, dot-commands) are not scanned. The dump is followed by sqliteSentinel.
type sqliteTableReader struct {
	r         *bufio.Reader
	scan      sqlScanner
	pending   []byte
	err       error
	partial   bool
	shellLine bool
	lines     int
	sentinel  atomic.Int64 // The line number of sqliteSentinel's BEGIN, or 0 if it was not appended.
}

// newSqliteTableReader returns a sqliteTableReader that reads the dump from r.
func newSqliteTableReader(r *bufio.Reader) *sqliteTableReader {
	return &sqliteTableReader{r: r, scan: sqlScanner{start: true}}
}

// Read reads from the dump, inserting a statement that drops a table before each one that creates it.
func (s *sqliteTableReader) Read(p []byte) (int, error) {
	for len(s.pending) == 0 {
		if s.err != nil {
			return 0, s.err
		}

		// The line stays valid until the next read, which happens only once it has been passed on.
		line, err := s.r.ReadSlice('\n')

		if !s.partial && s.scan.atStart() {
			if name := sqliteCreatedTable(line); name != nil {
				drop := make([]byte, 0, len(sqliteDropTable)+len(name)+2+len(line))
				drop = append(append(append(drop, sqliteDropTable...), name...), ";\n"...)
				line = append(drop, line...)
			} else if len(line) > 0 && (line[0] == '#' || line[0] == '.') {
				s.shellLine = true
			}
		}

		if !s.shellLine {
			s.scan.scan(line)
		}

		s.partial = err == bufio.ErrBufferFull
		s.shellLine = s.shellLine && s.partial
		s.lines += bytes.Count(line, []byte("\n"))

		if err == io.EOF {
			end := append([]byte(nil), line...)

			if s.scan.comment == '*' {
				end = append(end, sqliteCommentEnd...)
			}

			// BEGIN follows the two line breaks of sqliteSentinel that precede it.
			end = append(end, sqliteSentinel...)
			s.sentinel.Store(int64(s.lines + 3))
			line = end
		}

		s.pending = line

		if err != nil && err != bufio.ErrBufferFull {
			s.err = err
		}
	}

	n := copy(p, s.pending)
	s.pending = s.pending[n:]

	return n, nil
}

// endedInTransaction reports whether err is only the error of sqliteSentinel, i.e. the dump left a transaction
// open and nothing else failed; client errors are joined with "; ", so one with another error is not.
func (s *sqliteTableReader) endedInTransaction(err error) bool {
	line := s.sentinel.Load()

	if err == nil || line <= 0 {
		return false
	}

	msg := err.Error()

	return !strings.Contains(msg, "; ") &&
		strings.Contains(msg, fmt.Sprintf("line %d: cannot start a transaction within a transaction", line))
}

// sqliteCreatedTable returns the table name, as written, of a line that starts a statement creating a table, or nil
// if the line does not start one or names an internal sqlite_ table, which cannot be dropped.
func sqliteCreatedTable(line []byte) []byte {
	rest, ok := bytes.CutPrefix(line, sqliteCreateTable)

	if !ok {
		return nil
	}

	rest, _ = bytes.CutPrefix(rest, sqliteIfNotExists)

	var name, last []byte

	for {
		n := sqlIdentifierLen(rest)

		if n == 0 {
			return nil
		}

		last = rest[:n]
		name = append(name, last...)
		rest = rest[n:]

		if len(rest) == 0 || rest[0] != '.' {
			break
		}

		name = append(name, '.')
		rest = rest[1:]
	}

	// Something must follow the name, so a line part that ends within it is not matched.
	if len(rest) == 0 {
		return nil
	}

	if unquoted := bytes.Trim(last, "\"`'[]"); len(unquoted) >= 7 && bytes.EqualFold(unquoted[:7], []byte("sqlite_")) {
		return nil
	}

	return name
}

// sqlIdentifierLen returns the length of the identifier at the start of b, quoted with double quotes, backticks,
// single quotes or square brackets, or unquoted, or 0 if b does not start with a complete one.
func sqlIdentifierLen(b []byte) int {
	if len(b) == 0 {
		return 0
	}

	switch q := b[0]; q {
	case '"', '`', '\'':
		for i := 1; i < len(b); i++ {
			if b[i] != q {
				continue
			} else if i+1 < len(b) && b[i+1] == q {
				i++
				continue
			}

			return i + 1
		}

		return 0
	case '[':
		if i := bytes.IndexByte(b, ']'); i > 0 {
			return i + 1
		}

		return 0
	}

	i := 0

	for i < len(b) && (b[i] == '_' || b[i] == '$' || b[i] >= 0x80 ||
		(b[i] >= '0' && b[i] <= '9') || (b[i] >= 'a' && b[i] <= 'z') || (b[i] >= 'A' && b[i] <= 'Z')) {
		i++
	}

	return i
}

// sqlScanner tracks quotes, comments and statement boundaries in SQL text that is passed to it in parts.
type sqlScanner struct {
	quote   byte // The closing quote of the quoted text being scanned, or 0.
	comment byte // '-' in a line comment, '*' in a block comment, or 0.
	prev    byte // The previous byte outside quotes, to recognize comment delimiters.
	start   bool // No byte other than whitespace or comments follows the last statement.
}

// atStart reports whether the next byte starts a statement.
func (s *sqlScanner) atStart() bool {
	return s.start && s.quote == 0 && s.comment == 0
}

// scan updates the state with the bytes in b.
func (s *sqlScanner) scan(b []byte) {
	for _, c := range b {
		switch {
		case s.quote != 0:
			if c == s.quote {
				s.quote = 0
			}
		case s.comment == '-':
			if c == '\n' {
				s.comment = 0
			}
		case s.comment == '*':
			if s.prev == '*' && c == '/' {
				s.comment, c = 0, 0
			}
		case c == '-' && s.prev == '-':
			s.comment, c = '-', 0
		case c == '*' && s.prev == '/':
			s.comment, c = '*', 0
		case c == '\'' || c == '"' || c == '`':
			s.quote, s.start = c, false
		case c == '[':
			s.quote, s.start = ']', false
		case c == ';':
			s.start = true
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
		case c == '-' || c == '/':
			// Possibly the start of a comment, decided by the next byte.
		default:
			s.start = false
		}

		s.prev = c
	}
}
