package entity

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mattn/go-sqlite3"

	"github.com/photoprism/photoprism/pkg/clean"
)

const (
	deadlockRetryAttempts = 3
	deadlockRetryDelay    = 25 * time.Millisecond
	lockRetryAttempts     = 2
)

// RetryDeadlock retries transactional writes with bounded backoff. Inside a transaction, retry the whole
// transaction instead, as PostgreSQL aborts it after an error.
func RetryDeadlock(action string, fn func() error) error {
	return retryWrite(action, "deadlock", deadlockRetryAttempts, isDeadlockError, fn)
}

// RetryLock retries a write once if it could not acquire a lock, including deadlocks.
// A single retry bounds the time callers wait, as a lock wait timeout can take many seconds.
func RetryLock(action string, fn func() error) error {
	return retryWrite(action, "lock", lockRetryAttempts, isLockError, fn)
}

// retryWrite runs fn until it succeeds, returns an error that is not retryable, or the attempts are used up.
func retryWrite(action, reason string, attempts int, retryable func(error) bool, fn func() error) (err error) {
	attempts = max(attempts, 1)

	for attempt := range attempts {
		err = fn()
		if err == nil || !retryable(err) {
			return err
		}
		if attempt+1 == attempts {
			break
		}
		wait := deadlockRetryDelay * time.Duration(attempt+1)
		log.Warnf("sql: %s %s (attempt %d/%d): %s", action, reason, attempt+1, attempts, clean.Error(err))
		time.Sleep(wait)
	}
	return err
}

// isDeadlockError identifies deadlock errors, which can be retried, including PostgreSQL serialization failures.
func isDeadlockError(err error) bool {
	if err == nil {
		return false
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1213 {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "40P01" || pgErr.Code == "40001") {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "deadlock")
}

// isLockError identifies writes that failed because a lock could not be acquired, based on the driver error:
// a deadlock or lock wait timeout on MariaDB or PostgreSQL, or a busy or locked SQLite database.
func isLockError(err error) bool {
	if err == nil {
		return false
	} else if isDeadlockError(err) {
		return true
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return mysqlErr.Number == 1205
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "55P03"
	}
	var sqliteErr sqlite3.Error
	if errors.As(err, &sqliteErr) {
		return sqliteErr.Code == sqlite3.ErrBusy || sqliteErr.Code == sqlite3.ErrLocked
	}
	return false
}

// IsUnavailableError reports whether a write failed for a reason that does not depend on the written values, so that
// it can succeed later: a lock, a lost or refused connection, a server that is shutting down or only accepts reads,
// or one that is out of disk space or another resource.
func IsUnavailableError(err error) bool {
	if err == nil {
		return false
	} else if isLockError(err) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) ||
		errors.Is(err, mysql.ErrInvalidConn) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}

	var netErr net.Error

	if errors.As(err, &netErr) {
		return true
	}

	var mysqlErr *mysql.MySQLError

	if errors.As(err, &mysqlErr) {
		return mysqlUnavailable[mysqlErr.Number]
	}

	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) {
		// Connection exceptions, insufficient resources, operator intervention, system errors, and read-only mode.
		for _, class := range []string{"08", "53", "57", "58", "25006"} {
			if strings.HasPrefix(pgErr.Code, class) {
				return true
			}
		}

		return false
	}

	var sqliteErr sqlite3.Error

	if errors.As(err, &sqliteErr) {
		switch sqliteErr.Code {
		case sqlite3.ErrFull, sqlite3.ErrIoErr, sqlite3.ErrCantOpen, sqlite3.ErrReadonly, sqlite3.ErrNomem, sqlite3.ErrProtocol:
			return true
		}

		return false
	}

	// The database/sql package has no error value for this.
	return strings.Contains(err.Error(), "sql: database is closed")
}

// mysqlUnavailable contains the MariaDB and MySQL errors for which IsUnavailableError returns true besides locks.
var mysqlUnavailable = map[uint16]bool{
	1021: true, // Disk full.
	1026: true, // Error writing a file.
	1030: true, // Storage engine error, e.g. a full disk.
	1037: true, // Out of memory.
	1038: true, // Out of sort memory.
	1040: true, // Too many connections.
	1041: true, // Out of resources.
	1047: true, // Cluster node is not ready.
	1053: true, // Server shutdown in progress.
	1114: true, // Table is full.
	1129: true, // Host is blocked.
	1180: true, // Error during commit.
	1203: true, // Too many connections of the user.
	1226: true, // Resource limit of the user is exceeded.
	1290: true, // Not possible with the current server option, e.g. --read-only.
	1317: true, // Query interrupted.
	1836: true, // Read-only mode.
	1927: true, // Connection was killed.
	1969: true, // Statement timeout on MariaDB.
	3024: true, // Statement timeout on MySQL.
}
