package entity

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// failFirstWrite makes the first insert, update or delete of a table return a deadlock and counts the attempts.
func failFirstWrite(t *testing.T, operation, table string) *int {
	t.Helper()
	attempts, name := new(int), "test:deadlock:"+operation+":"+table
	callback := func(tx *gorm.DB) {
		if tx.Statement.Table != table {
			return
		} else if *attempts++; *attempts == 1 {
			_ = tx.AddError(&mysql.MySQLError{Number: 1213, Message: "deadlock control"})
		}
	}
	switch operation {
	case "create":
		require.NoError(t, Db().Callback().Create().Before("gorm:begin_transaction").Register(name, callback))
		t.Cleanup(func() { _ = Db().Callback().Create().Remove(name) })
	case "update":
		require.NoError(t, Db().Callback().Update().Before("gorm:begin_transaction").Register(name, callback))
		t.Cleanup(func() { _ = Db().Callback().Update().Remove(name) })
	case "delete":
		require.NoError(t, Db().Callback().Delete().Before("gorm:begin_transaction").Register(name, callback))
		t.Cleanup(func() { _ = Db().Callback().Delete().Remove(name) })
	default:
		t.Fatalf("unsupported operation %q", operation)
	}
	return attempts
}

// TestRetryDeadlock checks bounded recovery and preservation of non-retryable errors.
func TestRetryDeadlock(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		attempts := 0
		require.NoError(t, RetryDeadlock("test", func() error { attempts++; return nil }))
		assert.Equal(t, 1, attempts)
	})
	t.Run("Transient", func(t *testing.T) {
		attempts := 0
		require.NoError(t, RetryDeadlock("test", func() error {
			attempts++
			if attempts < 3 {
				return &mysql.MySQLError{Number: 1213, Message: "retry control"}
			}
			return nil
		}))
		assert.Equal(t, 3, attempts)
	})
	t.Run("Exhausted", func(t *testing.T) {
		attempts := 0
		expected := &mysql.MySQLError{Number: 1213, Message: "retry control"}
		err := RetryDeadlock("test", func() error { attempts++; return expected })
		assert.Same(t, expected, err)
		assert.Equal(t, 3, attempts)
	})
	t.Run("OtherError", func(t *testing.T) {
		attempts := 0
		expected := errors.New("write control")
		err := RetryDeadlock("test", func() error { attempts++; return expected })
		assert.Same(t, expected, err)
		assert.Equal(t, 1, attempts)
	})
}

// TestIsDeadlockError checks driver, wrapped, and compatible textual errors.
func TestIsDeadlockError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"Nil", nil, false},
		{"Driver", &mysql.MySQLError{Number: 1213, Message: "retry control"}, true},
		{"Wrapped", fmt.Errorf("wrapped: %w", &mysql.MySQLError{Number: 1213, Message: "retry control"}), true},
		{"Text", errors.New("DEADLOCK found"), true},
		{"PostgresDeadlock", &pgconn.PgError{Code: "40P01", Message: "retry control"}, true},
		{"PostgresSerialization", fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "40001", Message: "retry control"}), true},
		{"PostgresOther", &pgconn.PgError{Code: "23505", Message: "duplicate"}, false},
		{"OtherDriver", &mysql.MySQLError{Number: 1062, Message: "duplicate"}, false},
		{"Other", errors.New("write control"), false},
	} {
		t.Run(tc.name, func(t *testing.T) { assert.Equal(t, tc.retry, isDeadlockError(tc.err)) })
	}
}

// TestRetryLock checks that writes are retried after lock errors only.
func TestRetryLock(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		attempts := 0
		require.NoError(t, RetryLock("test", func() error { attempts++; return nil }))
		assert.Equal(t, 1, attempts)
	})
	t.Run("Transient", func(t *testing.T) {
		attempts := 0
		require.NoError(t, RetryLock("test", func() error {
			attempts++
			if attempts < 2 {
				return sqlite3.Error{Code: sqlite3.ErrBusy}
			}
			return nil
		}))
		assert.Equal(t, 2, attempts)
	})
	t.Run("Exhausted", func(t *testing.T) {
		attempts := 0
		expected := &mysql.MySQLError{Number: 1205, Message: "Lock wait timeout exceeded"}
		err := RetryLock("test", func() error { attempts++; return expected })
		assert.Same(t, expected, err)
		assert.Equal(t, 2, attempts)
	})
	t.Run("OtherError", func(t *testing.T) {
		attempts := 0
		expected := errors.New("write control")
		err := RetryLock("test", func() error { attempts++; return expected })
		assert.Same(t, expected, err)
		assert.Equal(t, 1, attempts)
	})
}

// TestIsLockError checks driver, wrapped, and textual lock errors.
func TestIsLockError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"Nil", nil, false},
		{"Deadlock", &mysql.MySQLError{Number: 1213, Message: "retry control"}, true},
		{"LockWaitTimeout", &mysql.MySQLError{Number: 1205, Message: "retry control"}, true},
		{"Wrapped", fmt.Errorf("wrapped: %w", &mysql.MySQLError{Number: 1205, Message: "retry control"}), true},
		{"PostgresLockNotAvailable", &pgconn.PgError{Code: "55P03", Message: "retry control"}, true},
		{"PostgresDeadlock", &pgconn.PgError{Code: "40P01", Message: "retry control"}, true},
		{"PostgresOther", &pgconn.PgError{Code: "23505", Message: "duplicate"}, false},
		{"SQLiteBusy", sqlite3.Error{Code: sqlite3.ErrBusy}, true},
		{"SQLiteLocked", sqlite3.Error{Code: sqlite3.ErrLocked}, true},
		{"WrappedSQLite", fmt.Errorf("wrapped: %w", sqlite3.Error{Code: sqlite3.ErrBusy}), true},
		{"OtherSQLite", sqlite3.Error{Code: sqlite3.ErrConstraint}, false},
		{"JoinedErrors", fmt.Errorf("%v; %w", errors.New("write control"), sqlite3.Error{Code: sqlite3.ErrBusy}), true},
		{"OtherJoinedErrors", fmt.Errorf("%v; %w", sqlite3.Error{Code: sqlite3.ErrBusy}, errors.New("write control")), false},
		{"DeadlockText", errors.New("DEADLOCK found"), true},
		{"LockText", errors.New("database is locked"), false},
		{"OtherDriver", &mysql.MySQLError{Number: 1062, Message: "duplicate"}, false},
		{"Other", errors.New("write control"), false},
	} {
		t.Run(tc.name, func(t *testing.T) { assert.Equal(t, tc.retry, isLockError(tc.err)) })
	}
}

// TestRetryWrite checks the attempt limit and which errors are retried.
func TestRetryWrite(t *testing.T) {
	retryable := func(err error) bool { return err.Error() == "retry control" }

	t.Run("Success", func(t *testing.T) {
		attempts := 0
		require.NoError(t, retryWrite("test", "control", 4, retryable, func() error { attempts++; return nil }))
		assert.Equal(t, 1, attempts)
	})
	t.Run("Exhausted", func(t *testing.T) {
		attempts := 0
		err := retryWrite("test", "control", 4, retryable, func() error { attempts++; return errors.New("retry control") })
		assert.EqualError(t, err, "retry control")
		assert.Equal(t, 4, attempts)
	})
	t.Run("OtherError", func(t *testing.T) {
		attempts := 0
		err := retryWrite("test", "control", 4, retryable, func() error { attempts++; return errors.New("write control") })
		assert.EqualError(t, err, "write control")
		assert.Equal(t, 1, attempts)
	})
	t.Run("NoAttempts", func(t *testing.T) {
		attempts := 0
		err := retryWrite("test", "control", 0, retryable, func() error { attempts++; return errors.New("retry control") })
		assert.EqualError(t, err, "retry control")
		assert.Equal(t, 1, attempts)
	})
}

// TestIsUnavailableError checks that errors caused by the state of the database are told apart from refused values.
func TestIsUnavailableError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"None", nil, false},
		{"Other", errors.New("write control"), false},
		{"Deadlock", &mysql.MySQLError{Number: 1213}, true},
		{"BadConnection", driver.ErrBadConn, true},
		{"ConnectionDone", fmt.Errorf("wrapped: %w", sql.ErrConnDone), true},
		{"InvalidConnection", mysql.ErrInvalidConn, true},
		{"EOF", io.ErrUnexpectedEOF, true},
		{"Timeout", context.DeadlineExceeded, true},
		{"Network", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, true},
		{"MySQLTooLong", &mysql.MySQLError{Number: 1406}, false},
		{"PostgresShutdown", &pgconn.PgError{Code: "57P01"}, true},
		{"PostgresConnection", &pgconn.PgError{Code: "08006"}, true},
		{"PostgresSystemError", &pgconn.PgError{Code: "58030"}, true},
		{"PostgresDiskFull", &pgconn.PgError{Code: "53100"}, true},
		{"PostgresReadOnly", &pgconn.PgError{Code: "25006"}, true},
		{"PostgresTooLong", &pgconn.PgError{Code: "22001"}, false},
		{"SQLiteFull", sqlite3.Error{Code: sqlite3.ErrFull}, true},
		{"SQLiteReadOnly", sqlite3.Error{Code: sqlite3.ErrReadonly}, true},
		{"SQLiteConstraint", sqlite3.Error{Code: sqlite3.ErrConstraint}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsUnavailableError(tc.err))
		})
	}
	for _, n := range []uint16{1021, 1026, 1030, 1037, 1038, 1040, 1041, 1047, 1053, 1114, 1129, 1180, 1203, 1205, 1226, 1290, 1317, 1836, 1927, 1969, 3024} {
		assert.True(t, IsUnavailableError(&mysql.MySQLError{Number: n}), "%d", n)
	}

	for _, code := range []sqlite3.ErrNo{sqlite3.ErrFull, sqlite3.ErrIoErr, sqlite3.ErrCantOpen, sqlite3.ErrReadonly, sqlite3.ErrNomem, sqlite3.ErrProtocol, sqlite3.ErrBusy, sqlite3.ErrLocked} {
		assert.True(t, IsUnavailableError(sqlite3.Error{Code: code}), "%d", code)
	}

	t.Run("ClosedDatabase", func(t *testing.T) {
		db := openTestDb(t)
		require.NoError(t, CloseDb(db))
		assert.True(t, IsUnavailableError(db.Exec("SELECT 1").Error))
	})
}
