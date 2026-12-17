package backup

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
)

// mariadbTestAdmin returns connection values for the administrative user of the MariaDB test server,
// or skips the test if the tests do not run against one.
func mariadbTestAdmin(t *testing.T) mariadbConn {
	t.Helper()

	if os.Getenv("PHOTOPRISM_TEST_DRIVER") != dsn.DriverMySQL {
		t.Skip("requires the MariaDB test database")
	}

	bin, err := exec.LookPath("mariadb")

	if err != nil {
		t.Skip("mariadb client not found")
	}

	d := dsn.Parse(os.Getenv("PHOTOPRISM_TEST_DSN"))

	return mariadbConn{Bin: bin, Host: d.Host(), Port: strconv.Itoa(d.Port()), User: d.User, Password: d.Password, Name: "mysql"}
}

// mariadbTestQuery runs sql with conn and returns its output without column names.
func mariadbTestQuery(t *testing.T, conn mariadbConn, sql string) string {
	t.Helper()

	out, err := conn.Cmd("-N", "-e", sql).CombinedOutput()
	require.NoError(t, err, string(out))

	return strings.TrimSpace(string(out))
}

func TestMariadbDumpArgs(t *testing.T) {
	assert.Equal(t, []string{"--single-transaction", "--skip-add-locks", "--skip-no-autocommit"}, mariadbDumpArgs())
}

func TestLogNonInnodbTables(t *testing.T) {
	nonInnodbWarned.Lock()
	prev := nonInnodbWarned.key
	nonInnodbWarned.key = ""
	nonInnodbWarned.Unlock()
	t.Cleanup(func() {
		nonInnodbWarned.Lock()
		nonInnodbWarned.key = prev
		nonInnodbWarned.Unlock()
	})

	hook := captureLog(t)
	levels := func() (result []logrus.Level) {
		for _, e := range hook.AllEntries() {
			result = append(result, e.Level)
		}
		return result
	}

	// The same tables are reported as a warning once, then at debug level.
	logNonInnodbTables("photoprism", []string{"a", "u"})
	logNonInnodbTables("photoprism", []string{"a", "u"})
	assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel}, levels())
	assert.Equal(t, "backup: found 2 tables without InnoDB, which the consistent snapshot does not cover (a, u)", hook.LastEntry().Message)

	// Other tables or another database are reported as a warning again.
	logNonInnodbTables("photoprism", []string{"a"})
	logNonInnodbTables("other", []string{"a"})
	assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel, logrus.WarnLevel, logrus.WarnLevel}, levels())

	// Once no table is left, the next finding is a warning again.
	logNonInnodbTables("other", nil)
	logNonInnodbTables("other", []string{"a"})
	assert.Len(t, hook.AllEntries(), 5)
	assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
}

func TestWarnNonInnodbTables(t *testing.T) {
	t.Run("NotConnected", func(t *testing.T) {
		hook := captureLog(t)
		warnNonInnodbTables(nil, "photoprism")
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.DebugLevel, hook.LastEntry().Level)
		assert.Contains(t, hook.LastEntry().Message, "as the database is not connected")
	})
	t.Run("QueryFailed", func(t *testing.T) {
		// A database without information_schema cannot be checked.
		db, err := entity.OpenDb(dsn.DriverSQLite3, ":memory:")
		require.NoError(t, err)
		t.Cleanup(func() { _ = entity.CloseDb(db) })
		hook := captureLog(t)
		warnNonInnodbTables(db, "photoprism")
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Contains(t, hook.LastEntry().Message, "backup: failed to check the storage engine of the database tables")
	})
	t.Run("MariaDB", func(t *testing.T) {
		admin := mariadbTestAdmin(t)
		name := fmt.Sprintf("zz_snapshot_%d", time.Now().UnixNano())
		t.Cleanup(func() { _ = admin.Cmd("-e", "DROP DATABASE IF EXISTS "+name).Run() })
		mariadbTestQuery(t, admin, "CREATE DATABASE "+name+"; CREATE TABLE "+name+".t (id INT) ENGINE=InnoDB; "+
			"CREATE VIEW "+name+".v AS SELECT id FROM "+name+".t")
		db := get.Config().Db()

		nonInnodbWarned.Lock()
		nonInnodbWarned.key = ""
		nonInnodbWarned.Unlock()

		hook := captureLog(t)
		warnNonInnodbTables(db, name)
		assert.Empty(t, hook.AllEntries())

		mariadbTestQuery(t, admin, "CREATE TABLE "+name+".u (id INT) ENGINE=MyISAM; CREATE TABLE "+name+".a (id INT) ENGINE=Aria")
		warnNonInnodbTables(db, name)
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Equal(t, "backup: found 2 tables without InnoDB, which the consistent snapshot does not cover (a, u)",
			hook.LastEntry().Message)

		// A check that does not finish in time is reported and skipped.
		timeout := engineCheckTimeout
		engineCheckTimeout = time.Nanosecond
		t.Cleanup(func() { engineCheckTimeout = timeout })
		warnNonInnodbTables(db, name)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Equal(t, "backup: failed to check the storage engine of the database tables (context deadline exceeded)", hook.LastEntry().Message)
		engineCheckTimeout = timeout

		// The warning names the first tables only.
		for i := 0; i < clean.LogNamesLimit+2; i++ {
			mariadbTestQuery(t, admin, fmt.Sprintf("CREATE TABLE %s.m%02d (id INT) ENGINE=MyISAM", name, i))
		}
		warnNonInnodbTables(db, name)
		assert.Equal(t, "backup: found 14 tables without InnoDB, which the consistent snapshot does not cover "+
			"(a, m00, m01, m02, m03, m04, m05, m06, m07, m08 and 4 more)", hook.LastEntry().Message)
	})
}

// TestMariadbDump_LimitedUser dumps and restores a database as a user with only the privileges PhotoPrism
// needs to run, which do not include LOCK TABLES.
func TestMariadbDump_LimitedUser(t *testing.T) {
	admin := mariadbTestAdmin(t)
	dumpBin, err := exec.LookPath("mariadb-dump")

	if err != nil {
		t.Skip("mariadb-dump client not found")
	}

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	src, dst, user, password := "zz_dump_src_"+suffix, "zz_dump_dst_"+suffix, "zz_dump_"+suffix, "Lim1ted-"+suffix
	grants := "SELECT, INSERT, UPDATE, DELETE, CREATE, DROP, INDEX, ALTER"

	t.Cleanup(func() {
		_ = admin.Cmd("-e", "DROP DATABASE IF EXISTS "+src+"; DROP DATABASE IF EXISTS "+dst+"; DROP USER IF EXISTS '"+user+"'@'%'").Run()
	})
	mariadbTestQuery(t, admin, "CREATE DATABASE "+src+"; CREATE DATABASE "+dst+"; "+
		"CREATE USER '"+user+"'@'%' IDENTIFIED BY '"+password+"'; "+
		"GRANT "+grants+" ON "+src+".* TO '"+user+"'@'%'; GRANT "+grants+" ON "+dst+".* TO '"+user+"'@'%'; "+
		"CREATE TABLE "+src+".t (id INT PRIMARY KEY, v VARCHAR(20)) ENGINE=InnoDB; "+
		"INSERT INTO "+src+".t VALUES (1,'val-a'),(2,'val-b'),(3,'val-c')")

	limited := admin
	limited.User, limited.Password = user, password

	for _, engine := range []string{"", "MyISAM"} {
		t.Run("Engine"+engine, func(t *testing.T) {
			// A table that does not use InnoDB is dumped as well, outside the snapshot.
			if engine != "" {
				mariadbTestQuery(t, admin, "CREATE TABLE "+src+".m (id INT) ENGINE="+engine+"; INSERT INTO "+src+".m VALUES (7)")
			}

			dumper := limited
			dumper.Bin, dumper.Name = dumpBin, src

			var dump bytes.Buffer
			require.NoError(t, runDump(dumper.Cmd(mariadbDumpArgs()...), &dump, password))
			for _, stmt := range []string{"LOCK TABLES", "AUTOCOMMIT=0"} {
				assert.False(t, strings.Contains(strings.ToUpper(dump.String()), stmt), "dump contains %s", stmt)
			}

			// Duplicating the INSERT statement fails that statement only, and the rows of the first remain.
			start := strings.Index(dump.String(), "INSERT INTO `t` VALUES")
			require.GreaterOrEqual(t, start, 0)
			insert := dump.String()[start:]
			insert = insert[:strings.Index(insert, ";\n")+2]
			duplicated := strings.Replace(dump.String(), insert, insert+insert, 1)

			restorer := limited
			restorer.Name = dst

			for _, tc := range []struct {
				dump   string
				failed int
			}{{dump.String(), 0}, {duplicated, 1}} {
				mariadbTestQuery(t, admin, "DROP TABLE IF EXISTS "+dst+".t, "+dst+".m")
				failed, restoreErr := runRestore(restorer.Cmd(mariadbRestoreArgs(restorer.Bin)...), strings.NewReader(tc.dump), password)
				require.NoError(t, restoreErr)
				assert.Equal(t, tc.failed, failed.Count, "%v", failed.Errors)
				assert.Equal(t, "3", mariadbTestQuery(t, admin, "SELECT COUNT(*) FROM "+dst+".t"))
				if engine != "" {
					assert.Equal(t, "7", mariadbTestQuery(t, admin, "SELECT id FROM "+dst+".m"))
				}
			}
		})
	}
}

// TestDatabase_NotConnected checks that a MariaDB backup without a database connection skips the storage
// engine check instead of exiting, and reports the dump error.
func TestDatabase_NotConnected(t *testing.T) {
	if _, err := exec.LookPath("mariadb-dump"); err != nil {
		t.Skip("mariadb-dump client not found")
	}

	c := config.NewMinimalTestConfig(t.TempDir())
	c.Options().DatabaseDriver = dsn.DriverMySQL
	c.Options().DatabaseDSN = ""
	c.Options().DatabaseServer = "127.0.0.1:1"
	require.Nil(t, c.DbIfConnected())

	orig := get.Config()
	get.SetConfig(c)
	t.Cleanup(func() { get.SetConfig(orig) })

	hook := captureLog(t)
	backupPath := t.TempDir()

	require.Error(t, Database(backupPath, filepath.Join(backupPath, "backup.sql"), false, true, 0))
	assert.Contains(t, logMessages(hook), "backup: skipped checking the storage engine of the database tables, as the database is not connected")
	assert.NoFileExists(t, filepath.Join(backupPath, "backup.sql"))
}
