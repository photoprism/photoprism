package config

import (
	"bytes"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/semver"

	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/service/cluster"
)

// resetDatabaseOptions clears all DB-related option fields so tests start from defaults even if
// storage/testdata/config/options.yml contains legacy values such as DatabaseDsn.
func resetDatabaseOptions(c *Config) {
	c.options.DatabaseDriver = ""
	c.options.DatabaseDSN = ""
	c.options.Deprecated.DatabaseDsn = ""
	c.options.DatabaseServer = ""
	c.options.DatabaseName = ""
	c.options.DatabaseUser = ""
	c.options.DatabasePassword = ""
}

func TestConfig_DatabaseDriver(t *testing.T) {
	t.Run("DefaultsToSQLite", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)

		assert.Equal(t, dsn.DriverSQLite3, c.DatabaseDriver())
	})
	t.Run("NormalizesDeprecatedDSN", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)

		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.Deprecated.DatabaseDsn = "user:pass@tcp(localhost:3306)/photoprism"

		assert.Equal(t, dsn.DriverMySQL, c.DatabaseDriver())
		assert.Equal(t, "user:pass@tcp(localhost:3306)/photoprism", c.options.DatabaseDSN)
		assert.Empty(t, c.options.Deprecated.DatabaseDsn)
	})
}

func TestConfig_DatabaseDriverName(t *testing.T) {
	t.Run("DefaultsToSQLite", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		assert.Equal(t, "SQLite", c.DatabaseDriverName())
	})
	t.Run("Whitespace", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = "   "
		assert.Equal(t, "SQLite", c.DatabaseDriverName())
	})
	t.Run("Auto", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = " AUTO "
		assert.Equal(t, "SQLite", c.DatabaseDriverName())
	})
	t.Run("MySQLReportsAsMariaDB", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverMySQL
		assert.Equal(t, "MariaDB", c.DatabaseDriverName())
	})
	t.Run("MariaDBAliasReportsAsMariaDB", func(t *testing.T) {
		// "mariadb" collapses onto DriverMySQL in ParseDriver; format stays "MariaDB".
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverMariaDB
		assert.Equal(t, "MariaDB", c.DatabaseDriverName())
	})
	t.Run("PostgresReportsAsPostgreSQL", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverPostgres
		assert.Equal(t, "PostgreSQL", c.DatabaseDriverName())
	})
	t.Run("DeprecatedTiDBReportsAsSQLite", func(t *testing.T) {
		// DatabaseDriver() warns and rewrites "tidb" to SQLite3 before this runs.
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = "tidb"
		assert.Equal(t, "SQLite", c.DatabaseDriverName())
	})
	t.Run("UnknownDriverReportsAsSQLite", func(t *testing.T) {
		// DatabaseDriver() coerces unknown drivers to SQLite3 before this runs.
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = "oracle"
		assert.Equal(t, "SQLite", c.DatabaseDriverName())
	})
}

func TestConfig_DatabaseVersion(t *testing.T) {
	c := TestConfig()

	assert.NotEmpty(t, c.DatabaseVersion())
	assert.True(t, c.IsDatabaseVersion("v3.45"))
}

func TestConfig_DatabaseSsl(t *testing.T) {
	c := TestConfig()

	// MariaDB enables zero-configuration SSL as of v11.4, other databases don't.
	if c.DatabaseDriver() == dsn.DriverMySQL && c.IsDatabaseVersion("v11.4") {
		assert.True(t, c.DatabaseSsl())
	} else {
		assert.False(t, c.DatabaseSsl())
	}
}

func TestConfig_normalizeDatabaseDSN(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.options.Deprecated.DatabaseDsn = "foo:b@r@tcp(honeypot:1234)/baz?charset=utf8mb4,utf8&parseTime=true"
	c.options.DatabaseDriver = dsn.DriverMySQL

	assert.Equal(t, "honeypot:1234", c.DatabaseServer())
	assert.Equal(t, "honeypot", c.DatabaseHost())
	assert.Equal(t, 1234, c.DatabasePort())
	assert.Equal(t, "baz", c.DatabaseName())
	assert.Equal(t, "foo", c.DatabaseUser())
	assert.Equal(t, "b@r", c.DatabasePassword())
}

func TestConfig_ParseDatabaseDSN(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.options.DatabaseDSN = "foo:b@r@tcp(honeypot:1234)/baz?charset=utf8mb4,utf8&parseTime=true"
	c.options.DatabaseDriver = dsn.DriverSQLite3

	assert.Equal(t, "", c.DatabaseServer())
	assert.Equal(t, "", c.DatabaseHost())
	assert.Equal(t, 0, c.DatabasePort())
	assert.Equal(t, "foo:b@r@tcp(honeypot:1234)/baz?charset=utf8mb4,utf8&parseTime=true", c.DatabaseName())
	assert.Equal(t, "", c.DatabaseUser())
	assert.Equal(t, "", c.DatabasePassword())

	c.options.DatabaseDriver = dsn.DriverMySQL

	assert.Equal(t, "honeypot:1234", c.DatabaseServer())
	assert.Equal(t, "honeypot", c.DatabaseHost())
	assert.Equal(t, 1234, c.DatabasePort())
	assert.Equal(t, "baz", c.DatabaseName())
	assert.Equal(t, "foo", c.DatabaseUser())
	assert.Equal(t, "b@r", c.DatabasePassword())

	c.options.DatabaseDriver = dsn.DriverSQLite3

	assert.Equal(t, "", c.DatabaseServer())
	assert.Equal(t, "", c.DatabaseHost())
	assert.Equal(t, 0, c.DatabasePort())
	assert.Equal(t, "foo:b@r@tcp(honeypot:1234)/baz?charset=utf8mb4,utf8&parseTime=true", c.DatabaseName())
	assert.Equal(t, "", c.DatabaseUser())
	assert.Equal(t, "", c.DatabasePassword())

	t.Run("ManualServerConfig", func(t *testing.T) {
		target := NewConfig(CliTestContext())
		resetDatabaseOptions(target)

		target.options.DatabaseDriver = dsn.DriverMySQL
		target.options.DatabaseServer = "db.internal:3306"
		target.options.DatabaseName = "photoprism"
		target.options.DatabaseUser = "app"
		target.options.DatabasePassword = "secret"
		target.options.DatabaseDSN = "foo:b@r@tcp(otherhost:3307)/other?charset=utf8mb4,utf8&parseTime=true"

		target.ParseDatabaseDSN()

		assert.Equal(t, "otherhost:3307", target.options.DatabaseServer)
		assert.Equal(t, "otherhost", target.DatabaseHost())
		assert.Equal(t, "other", target.options.DatabaseName)
		assert.Equal(t, "foo", target.options.DatabaseUser)
		assert.Equal(t, "b@r", target.options.DatabasePassword)
	})
	t.Run("SQLiteSkipWhenServerPreset", func(t *testing.T) {
		cfg := NewConfig(CliTestContext())
		resetDatabaseOptions(cfg)

		cfg.options.DatabaseDriver = dsn.DriverSQLite3
		cfg.options.DatabaseDSN = "file:/data/app.db?_busy_timeout=5000"
		cfg.options.DatabaseServer = "/tmp/mysql.sock"
		cfg.options.DatabaseName = "existing-name"
		cfg.options.DatabaseUser = "existing-user"
		cfg.options.DatabasePassword = "existing-pass"

		cfg.ParseDatabaseDSN()

		assert.Equal(t, "/tmp/mysql.sock", cfg.options.DatabaseServer)
		assert.Equal(t, "existing-name", cfg.options.DatabaseName)
		assert.Equal(t, "existing-user", cfg.options.DatabaseUser)
		assert.Equal(t, "existing-pass", cfg.options.DatabasePassword)
	})
}

func TestConfig_DatabaseServer(t *testing.T) {
	c := NewConfig(CliTestContext())
	resetDatabaseOptions(c)
	assert.Equal(t, "", c.DatabaseServer())
	c.options.DatabaseServer = "test"
	assert.Equal(t, "", c.DatabaseServer())
}

func TestConfig_DatabaseHost(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		assert.Equal(t, "", c.DatabaseHost())
	})
	t.Run("PostgresDefaultsToLocalhost", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverPostgres
		assert.Equal(t, "localhost", c.DatabaseHost())
	})
	t.Run("PostgresUsesConfiguredHost", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverPostgres
		c.options.DatabaseServer = "postgres.internal:5433"
		assert.Equal(t, "postgres.internal", c.DatabaseHost())
	})
}

func TestConfig_DatabasePort(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		assert.Equal(t, 0, c.DatabasePort())
	})
	t.Run("PostgresDefaultsTo5432", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverPostgres
		assert.Equal(t, 5432, c.DatabasePort())
	})
	t.Run("PostgresUsesConfiguredPort", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverPostgres
		c.options.DatabaseServer = "postgres.internal:5433"
		assert.Equal(t, 5433, c.DatabasePort())
	})
}

func TestConfig_DatabasePortString(t *testing.T) {
	c := NewConfig(CliTestContext())
	resetDatabaseOptions(c)
	assert.Equal(t, "", c.DatabasePortString())
}

func TestConfig_DatabaseName(t *testing.T) {
	c := NewConfig(CliTestContext())
	resetDatabaseOptions(c)
	assert.Equal(t, ProjectRoot+"/storage/testdata/index.db?_busy_timeout=5000", c.DatabaseName())
}

func TestConfig_DatabaseUser(t *testing.T) {
	c := NewConfig(CliTestContext())
	resetDatabaseOptions(c)
	assert.Equal(t, "", c.DatabaseUser())
}

func TestConfig_DatabasePassword(t *testing.T) {
	c := NewConfig(CliTestContext())
	resetDatabaseOptions(c)
	assert.Equal(t, "", c.DatabasePassword())

	// Test setting the password via secret file.
	_ = os.Setenv(FlagFileVar("DATABASE_PASSWORD"), "testdata/secret_database")
	assert.Equal(t, "", c.DatabasePassword())
	c.Options().DatabaseDriver = dsn.DriverMySQL
	assert.Equal(t, "StoryOfAmélie", c.DatabasePassword())
	c.Options().DatabaseDriver = dsn.DriverSQLite3
	_ = os.Setenv(FlagFileVar("DATABASE_PASSWORD"), "")

	assert.Equal(t, "", c.DatabasePassword())
}

func TestDatabaseProvisionPrefix(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)
		assert.Equal(t, cluster.DefaultDatabaseProvisionPrefix, conf.DatabaseProvisionPrefix())
	})
	t.Run("SanitizeAndTrim", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)
		conf.options.DatabaseProvisionPrefix = "  My Custom-Prefix!!  "

		got := conf.DatabaseProvisionPrefix()

		assert.Equal(t, "my_custom_prefix", got)
		assert.LessOrEqual(t, len(got), cluster.DatabaseProvisionPrefixMaxLen)
		assert.Equal(t, got, conf.options.DatabaseProvisionPrefix)
	})
}

func TestShouldAutoRotateDatabase(t *testing.T) {
	t.Run("PortalAlwaysFalse", func(t *testing.T) {
		conf := NewMinimalTestConfig(t.TempDir())
		resetDatabaseOptions(conf)
		conf.Options().Edition = Portal
		conf.Options().NodeRole = cluster.RolePortal
		conf.Options().DatabaseDriver = dsn.DriverMySQL
		assert.False(t, conf.ShouldAutoRotateDatabase())
	})
	t.Run("NonMySQLDriverFalse", func(t *testing.T) {
		conf := NewMinimalTestConfig(t.TempDir())
		resetDatabaseOptions(conf)
		conf.Options().DatabaseDriver = dsn.DriverSQLite3
		assert.False(t, conf.ShouldAutoRotateDatabase())
	})
	t.Run("MySQLMissingFieldsTrue", func(t *testing.T) {
		conf := NewMinimalTestConfig(t.TempDir())
		// Clear the options first, as credentials are otherwise parsed from the
		// DSN that the test environment may provide.
		resetDatabaseOptions(conf)
		conf.Options().DatabaseDriver = dsn.DriverMySQL
		conf.Options().DatabaseName = "photoprism"
		conf.Options().DatabaseUser = ""
		conf.Options().DatabasePassword = ""
		assert.True(t, conf.ShouldAutoRotateDatabase())
	})
}

func TestConfig_DatabaseDSN(t *testing.T) {
	c := NewConfig(CliTestContext())
	resetDatabaseOptions(c)
	driver := c.DatabaseDriver()
	assert.Equal(t, dsn.DriverSQLite3, driver)
	c.options.DatabaseDSN = ""
	c.options.DatabaseDriver = "MariaDB"
	assert.Equal(t, "photoprism:@tcp(localhost)/photoprism?charset=utf8mb4,utf8&collation=utf8mb4_unicode_ci&parseTime=true&timeout=15s", c.DatabaseDSN())
	c.options.DatabaseDriver = "tidb"
	assert.Equal(t, ProjectRoot+"/storage/testdata/index.db?_busy_timeout=5000", c.DatabaseDSN())
	c.options.DatabaseDriver = "Postgres"
	assert.Equal(t, "postgres://photoprism:@localhost:5432/photoprism?TimeZone=UTC&connect_timeout=15&sslmode=disable", c.DatabaseDSN())
	c.options.DatabaseDriver = "SQLite"
	assert.Equal(t, ProjectRoot+"/storage/testdata/index.db?_busy_timeout=5000", c.DatabaseDSN())
	c.options.DatabaseDriver = ""
	assert.Equal(t, ProjectRoot+"/storage/testdata/index.db?_busy_timeout=5000", c.DatabaseDSN())

	t.Run("CustomServer", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverMySQL
		conf.options.DatabaseServer = "proxy.internal:6032"
		conf.options.DatabaseName = "instancedb"
		conf.options.DatabaseUser = "instance"
		conf.options.DatabasePassword = "secret"
		conf.options.DatabaseTimeout = 42

		want := "instance:secret@tcp(proxy.internal:6032)/instancedb?charset=utf8mb4,utf8&collation=utf8mb4_unicode_ci&parseTime=true&timeout=42s"
		if got := conf.DatabaseDSN(); got != want {
			t.Fatalf("DatabaseDSN() = %q, want %q", got, want)
		}
	})
	t.Run("UnixSocket", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverMySQL
		conf.options.DatabaseServer = "/var/run/mysql.sock"
		conf.options.DatabaseName = "instancedb"
		conf.options.DatabaseUser = "instance"
		conf.options.DatabasePassword = "secret"
		conf.options.DatabaseTimeout = 21

		want := "instance:secret@unix(/var/run/mysql.sock)/instancedb?charset=utf8mb4,utf8&collation=utf8mb4_unicode_ci&parseTime=true&timeout=21s"
		if got := conf.DatabaseDSN(); got != want {
			t.Fatalf("DatabaseDSN() = %q, want %q", got, want)
		}
	})
	t.Run("PostgresDefaults", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverPostgres
		conf.options.DatabaseName = "instancedb"
		conf.options.DatabaseUser = "instance"
		conf.options.DatabasePassword = "secret"
		conf.options.DatabaseTimeout = 12

		want := "postgres://instance:secret@localhost:5432/instancedb?TimeZone=UTC&connect_timeout=12&sslmode=disable" //nolint:gosec // G101: test fixture, not a credential.
		if got := conf.DatabaseDSN(); got != want {
			t.Fatalf("DatabaseDSN() = %q, want %q", got, want)
		}

		assert.Equal(t, "localhost", conf.DatabaseHost())
		assert.Equal(t, 5432, conf.DatabasePort())
	})
	t.Run("PostgresCustomServer", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverPostgres
		conf.options.DatabaseServer = "postgres.internal:5433"
		conf.options.DatabaseName = "instancedb"
		conf.options.DatabaseUser = "instance"
		conf.options.DatabasePassword = "secret"
		conf.options.DatabaseTimeout = 9

		want := "postgres://instance:secret@postgres.internal:5433/instancedb?TimeZone=UTC&connect_timeout=9&sslmode=disable" //nolint:gosec // G101: test fixture, not a credential.
		if got := conf.DatabaseDSN(); got != want {
			t.Fatalf("DatabaseDSN() = %q, want %q", got, want)
		}

		assert.Equal(t, "postgres.internal", conf.DatabaseHost())
		assert.Equal(t, 5433, conf.DatabasePort())
	})
	t.Run("PostgresIPv6Server", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverPostgres
		conf.options.DatabaseServer = "[::1]:5432"
		conf.options.DatabaseName = "instancedb"
		conf.options.DatabaseUser = "instance"
		conf.options.DatabasePassword = "secret"
		conf.options.DatabaseTimeout = 9

		want := "postgres://instance:secret@[::1]:5432/instancedb?TimeZone=UTC&connect_timeout=9&sslmode=disable"
		if got := conf.DatabaseDSN(); got != want {
			t.Fatalf("DatabaseDSN() = %q, want %q", got, want)
		}
	})
	t.Run("PostgresUnixSocket", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverPostgres
		conf.options.DatabaseServer = "/var/run/postgresql"
		conf.options.DatabaseName = "instancedb"
		conf.options.DatabaseUser = "instance"
		conf.options.DatabasePassword = "p w@d"
		conf.options.DatabaseTimeout = 9

		want := "postgres://instance:p%20w%40d@/instancedb?TimeZone=UTC&connect_timeout=9&host=%2Fvar%2Frun%2Fpostgresql&port=5432&sslmode=disable"
		if got := conf.DatabaseDSN(); got != want {
			t.Fatalf("DatabaseDSN() = %q, want %q", got, want)
		}
	})
	t.Run("PostgresUnixSocketPort", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverPostgres
		conf.options.DatabaseServer = "/var/run/postgresql:5433"
		conf.options.DatabaseName = "instancedb"
		conf.options.DatabaseUser = "instance"
		conf.options.DatabasePassword = "secret"
		conf.options.DatabaseTimeout = 9

		want := "postgres://instance:secret@/instancedb?TimeZone=UTC&connect_timeout=9&host=%2Fvar%2Frun%2Fpostgresql&port=5433&sslmode=disable"
		if got := conf.DatabaseDSN(); got != want {
			t.Fatalf("DatabaseDSN() = %q, want %q", got, want)
		}
	})
}

func TestConfig_DatabaseDSNFlags(t *testing.T) {
	t.Run("NoDatabaseDSN", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		assert.True(t, conf.NoDatabaseDSN())
		assert.False(t, conf.HasDatabaseDSN())
	})
	t.Run("DeprecatedDatabaseDsn", func(t *testing.T) {
		conf := NewConfig(CliTestContext())
		resetDatabaseOptions(conf)

		conf.options.DatabaseDriver = dsn.DriverMySQL
		conf.options.Deprecated.DatabaseDsn = "user:pass@tcp(db.internal:3306)/photoprism"

		assert.False(t, conf.NoDatabaseDSN())
		assert.True(t, conf.HasDatabaseDSN())
		assert.Equal(t, "user:pass@tcp(db.internal:3306)/photoprism?charset=utf8mb4,utf8&collation=utf8mb4_unicode_ci&parseTime=true&timeout=15s", conf.DatabaseDSN())
		assert.Empty(t, conf.options.Deprecated.DatabaseDsn)
	})
}

func TestConfig_ReportDatabaseDSN(t *testing.T) {
	conf := NewConfig(CliTestContext())
	resetDatabaseOptions(conf)

	assert.Equal(t, dsn.DriverSQLite3, conf.DatabaseDriver())
	assert.True(t, conf.ReportDatabaseDSN())

	conf.options.DatabaseDriver = dsn.DriverMySQL
	conf.options.DatabaseDSN = ""
	assert.False(t, conf.ReportDatabaseDSN())

	conf.options.DatabaseDSN = "user:pass@tcp(db.internal:3306)/photoprism"
	assert.True(t, conf.ReportDatabaseDSN())
}

// TestConfig_DatabaseDSN_TestParams checks that only the SQLite DSNs of test configs skip syncing to disk.
func TestConfig_DatabaseDSN_TestParams(t *testing.T) {
	t.Run("DefaultSQLite", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		assert.Equal(t, ProjectRoot+"/storage/testdata/index.db?_busy_timeout=5000", c.DatabaseDSN())
	})
	t.Run("UserSQLite", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		for _, userDsn := range []string{"/photoprism/storage/index.db", "file:/photoprism/storage/index.db?_busy_timeout=1000"} {
			c.options.DatabaseDSN = userDsn
			assert.Equal(t, userDsn, c.DatabaseDSN())
		}
	})
	t.Run("MariaDB", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverMySQL
		assert.NotContains(t, c.DatabaseDSN(), "_synchronous")
		c.options.DatabaseDSN = "user:pass@tcp(db.internal:3306)/photoprism"
		assert.NotContains(t, c.DatabaseDSN(), "_synchronous")
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		resetDatabaseOptions(c)
		c.options.DatabaseDriver = dsn.DriverPostgres
		assert.NotContains(t, c.DatabaseDSN(), "_synchronous")
	})
	t.Run("TestConfig", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_TEST_DRIVER", "sqlite")
		t.Setenv("PHOTOPRISM_TEST_DSN", "")
		c := NewIsolatedTestConfig("dsnparams", t.TempDir(), false)
		assert.Equal(t, ".dsnparams.db?"+dsn.SQLiteTestParams, c.DatabaseDSN())
		assert.Equal(t, ".dsnparams.db", c.DatabaseFile())
	})
	t.Run("TestConfigOpened", func(t *testing.T) {
		c := TestConfig()
		if c.DatabaseDriver() != dsn.DriverSQLite3 {
			t.Skip("the test parameters only apply to SQLite")
		}
		var mode string
		var synchronous int
		require.NoError(t, c.Db().Raw("PRAGMA journal_mode").Row().Scan(&mode))
		require.NoError(t, c.Db().Raw("PRAGMA synchronous").Row().Scan(&synchronous))
		assert.Equal(t, "memory", mode)
		assert.Equal(t, 0, synchronous)
	})
	t.Run("FixtureCache", func(t *testing.T) {
		c := NewMinimalTestConfigWithDb("dsncache", t.TempDir())
		t.Cleanup(func() {
			assert.NoError(t, c.CloseDb())
			TestConfig().RegisterDb()
			_ = os.Remove(c.DatabaseFile())
		})
		if c.DatabaseDriver() != dsn.DriverSQLite3 {
			t.Skip("the fixture cache only applies to SQLite")
		}
		assert.NotEmpty(t, testDbCache)
		assert.FileExists(t, c.DatabaseFile())

		// A second config is restored from the cache under its file name.
		restored := NewMinimalTestConfigWithDb("dsncachetwo", t.TempDir())
		t.Cleanup(func() {
			assert.NoError(t, restored.CloseDb())
			TestConfig().RegisterDb()
			_ = os.Remove(restored.DatabaseFile())
		})
		assert.NoFileExists(t, restored.DatabaseDSN())
		var photos int64
		require.NoError(t, restored.Db().Model(&entity.Photo{}).Count(&photos).Error)
		assert.Positive(t, photos)
	})
	t.Run("TestConfigWithPath", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "index.db")
		t.Setenv("PHOTOPRISM_TEST_DRIVER", "sqlite")
		t.Setenv("PHOTOPRISM_TEST_DSN", fileName)
		c := NewIsolatedTestConfig("dsnpath", t.TempDir(), false)
		assert.Equal(t, fileName+"?"+dsn.SQLiteTestParams, c.DatabaseDSN())
		assert.Equal(t, fileName, c.DatabaseFile())
	})
}

func TestConfig_DatabaseFile(t *testing.T) {
	c := NewConfig(CliTestContext())
	// Ensure SQLite defaults
	resetDatabaseOptions(c)
	driver := c.DatabaseDriver()
	assert.Equal(t, dsn.DriverSQLite3, driver)
	c.options.DatabaseDSN = ""
	assert.Equal(t, ProjectRoot+"/storage/testdata/index.db", c.DatabaseFile())
	assert.Equal(t, ProjectRoot+"/storage/testdata/index.db?_busy_timeout=5000", c.DatabaseDSN())
}

func TestConfig_DatabaseTimeout(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, 15, c.DatabaseTimeout())
	c.options.DatabaseTimeout = 1
	assert.Equal(t, 1, c.DatabaseTimeout())
	c.options.DatabaseTimeout = -1
	assert.Equal(t, 15, c.DatabaseTimeout())
	c.options.DatabaseTimeout = 120
	assert.Equal(t, 60, c.DatabaseTimeout())
	c.options.DatabaseTimeout = 0
	assert.Equal(t, 15, c.DatabaseTimeout())
	c.options.DatabaseTimeout = 15
	assert.Equal(t, 15, c.DatabaseTimeout())
}

func TestConfig_DatabaseConns(t *testing.T) {
	c := NewConfig(CliTestContext())
	c.options.DatabaseConns = 28
	assert.Equal(t, 28, c.DatabaseConns())

	c.options.DatabaseConns = 3000
	assert.Equal(t, 1024, c.DatabaseConns())

	t.Run("CpuQuota", func(t *testing.T) {
		pinMaxProcs(t, 4)
		c.options.DatabaseConns = 0
		c.options.DatabaseConnsIdle = 0
		assert.Equal(t, 24, c.DatabaseConns())
		assert.Equal(t, 12, c.DatabaseConnsIdle())
	})
}

func TestConfig_DatabaseConnsIdle(t *testing.T) {
	c := NewConfig(CliTestContext())
	c.options.DatabaseConnsIdle = 14
	c.options.DatabaseConns = 28
	assert.Equal(t, 14, c.DatabaseConnsIdle())

	c.options.DatabaseConnsIdle = -55
	assert.Greater(t, c.DatabaseConnsIdle(), 8)

	c.options.DatabaseConnsIdle = 35
	assert.Equal(t, 28, c.DatabaseConnsIdle())
}

func TestImportSQL(t *testing.T) {
	c := NewMinimalTestConfigWithDb("config", t.TempDir())

	// Setup and capture SQL Logging output
	buffer := bytes.Buffer{}
	log.SetOutput(&buffer)

	c.ImportSQL("./testdata/importtest.sql")

	// Reset logger
	log.SetOutput(os.Stdout)

	assert.NotContains(t, buffer.String(), "level=error")
	assert.True(t, c.db.Migrator().HasTable("importtest"))

	log.SetOutput(&buffer)
	c.ImportSQL("./testdata/importtest.sql")
	// Reset logger
	log.SetOutput(os.Stdout)
	assert.Contains(t, buffer.String(), "level=error")
	require.NoError(t, c.db.Migrator().DropTable("importtest"))
}

func TestConfig_checkDb(t *testing.T) {
	c := NewConfig(CliTestContext())

	t.Setenv("PHOTOPRISM_DATABASE_SKIP_VERSION_CHECK", "true")
	assert.NoError(t, c.checkDb(nil))
	t.Setenv("PHOTOPRISM_DATABASE_SKIP_VERSION_CHECK", "")
	assert.Error(t, c.checkDb(nil))
}

func TestPostgresVersion(t *testing.T) {
	assert.Equal(t, "v18.6", postgresVersion(180006))
	assert.Equal(t, "v16.0", postgresVersion(160000))
	assert.Equal(t, "v10.23", postgresVersion(100023))
	assert.Equal(t, "v9.6", postgresVersion(90624))
	assert.Equal(t, "", postgresVersion(0))
	assert.Equal(t, "", postgresVersion(-1))
	assert.False(t, semver.Compare(postgresVersion(150014), PostgresMinVersion) >= 0)
	assert.True(t, semver.Compare(postgresVersion(160000), PostgresMinVersion) >= 0)
}

func TestConfig_DbIfConnected(t *testing.T) {
	t.Run("NilConfig", func(t *testing.T) {
		assert.Nil(t, (*Config)(nil).DbIfConnected())
	})
	t.Run("NotConnected", func(t *testing.T) {
		assert.Nil(t, NewConfig(CliTestContext()).DbIfConnected())
	})
	t.Run("Connected", func(t *testing.T) {
		db, err := entity.OpenDb(dsn.DriverSQLite3, ":memory:")
		require.NoError(t, err)
		t.Cleanup(func() { _ = entity.CloseDb(db) })
		c := NewConfig(CliTestContext())
		c.db = db
		assert.Same(t, db, c.DbIfConnected())
	})
}

func TestConfig_PostgresSchemaUnsupported(t *testing.T) {
	t.Run("Refused", func(t *testing.T) {
		if TestConfig().DatabaseDriver() != dsn.DriverPostgres {
			t.Skip("requires the PostgreSQL test database")
		}

		server, err := sql.Open("pgx", TestConfig().DatabaseDSN())
		require.NoError(t, err)
		t.Cleanup(func() { _ = server.Close() })

		name := "testdb_config_schema_" + strings.ToLower(rnd.Base36(8))
		_, err = server.Exec(fmt.Sprintf("CREATE DATABASE %s", name)) //nolint:gosec // generated test database name
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = server.Exec(fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name)) })

		u, err := url.Parse(TestConfig().DatabaseDSN())
		require.NoError(t, err)
		u.Path, u.RawPath = "/"+name, ""

		c := NewConfig(CliTestContext())
		c.options.DatabaseDriver = dsn.DriverPostgres
		c.options.DatabaseDSN = u.String()
		t.Cleanup(func() {
			if c.db != nil {
				_ = entity.CloseDb(c.db)
			}
		})

		// A schema created after connecting, e.g. by a restore, is refused before migrations.
		require.NoError(t, c.connectDb())
		require.NoError(t, c.Db().Exec("CREATE TABLE photos (id SERIAL, photo_uid bytea)").Error)
		assert.ErrorIs(t, c.MigrateDb(false, nil), entity.ErrPostgresSchemaUnsupported)
		assert.False(t, c.Db().Migrator().HasTable("versions"))
		require.NoError(t, entity.CloseDb(c.db))
		c.db = nil

		// A new connection is refused, and its connections are closed.
		c = NewConfig(CliTestContext())
		c.options.DatabaseDriver = dsn.DriverPostgres
		c.options.DatabaseDSN = u.String()
		assert.ErrorIs(t, c.connectDb(), entity.ErrPostgresSchemaUnsupported)
		assert.Nil(t, c.DbIfConnected())

		assert.Eventually(t, func() bool {
			var conns int
			return server.QueryRow("SELECT COUNT(*) FROM pg_stat_activity WHERE datname = $1", name).Scan(&conns) == nil && conns == 0
		}, 5*time.Second, 50*time.Millisecond)
	})
}

func TestConfig_WithDatabase(t *testing.T) {
	c := NewConfig(CliTestContext())
	resetDatabaseOptions(c)
	c.options.DatabaseDriver = dsn.DriverMySQL
	c.options.DatabaseServer = "mariadb:4001"
	c.options.DatabaseName = "source"
	c.options.DatabaseUser = "source"
	c.options.DatabasePassword = "source"

	t.Run("Defaults", func(t *testing.T) {
		target := c.WithDatabase(DatabaseOptions{Driver: dsn.DriverPostgres})

		assert.Equal(t, dsn.DriverPostgres, target.DatabaseDriver())
		assert.Equal(t, "photoprism", target.DatabaseName())
		assert.Equal(t, "photoprism", target.DatabaseUser())
		assert.Equal(t, localhost, target.DatabaseServer())
		assert.Nil(t, target.DbIfConnected())
		assert.Equal(t, c.Version(), target.Version())
		assert.Equal(t, c.Edition(), target.Edition())
	})
	t.Run("Specified", func(t *testing.T) {
		target := c.WithDatabase(DatabaseOptions{Driver: dsn.DriverMySQL, Server: "db:3306", Name: "target", User: "user", Password: "secret"})

		assert.Equal(t, "user:secret@tcp(db:3306)/target", strings.SplitN(target.DatabaseDSN(), "?", 2)[0])
	})
	t.Run("NoPasswordFile", func(t *testing.T) {
		fileName := t.TempDir() + "/password"
		require.NoError(t, os.WriteFile(fileName, []byte("source-file"), 0o600))
		t.Setenv(FlagFileVar("DATABASE_PASSWORD"), fileName)
		source := NewConfig(CliTestContext())
		resetDatabaseOptions(source)
		source.options.DatabaseDriver = dsn.DriverMySQL

		assert.Equal(t, "source-file", source.DatabasePassword())
		assert.Equal(t, "", source.WithDatabase(DatabaseOptions{Driver: dsn.DriverPostgres}).DatabasePassword())
		assert.Equal(t, "target", source.WithDatabase(DatabaseOptions{Driver: dsn.DriverPostgres, Password: "target"}).DatabasePassword())
	})
	t.Run("SourceUnchanged", func(t *testing.T) {
		_ = c.WithDatabase(DatabaseOptions{Driver: dsn.DriverSQLite3, DSN: "target.db"})

		assert.Equal(t, dsn.DriverMySQL, c.DatabaseDriver())
		assert.Equal(t, "source", c.DatabaseName())
	})
}

func TestConfig_ConnectDb(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) {
		require.True(t, entity.HasDbProvider())
		before := entity.Db()
		c := NewConfig(CliTestContext()).WithDatabase(DatabaseOptions{Driver: dsn.DriverSQLite3, DSN: t.TempDir() + "/target.db"})

		require.NoError(t, c.ConnectDb())
		t.Cleanup(func() { _ = entity.CloseDb(c.DbIfConnected()) })

		assert.NotNil(t, c.DbIfConnected())
		assert.Same(t, before, entity.Db())
		assert.NotSame(t, c.Db(), entity.Db())
	})
	t.Run("AlreadyConnected", func(t *testing.T) {
		c := NewConfig(CliTestContext()).WithDatabase(DatabaseOptions{Driver: dsn.DriverSQLite3, DSN: t.TempDir() + "/target.db"})
		require.NoError(t, c.ConnectDb())
		t.Cleanup(func() { _ = entity.CloseDb(c.DbIfConnected()) })
		db := c.Db()

		require.NoError(t, c.ConnectDb())
		assert.Same(t, db, c.Db())
	})
}

func TestConfig_MigrateDbSchema(t *testing.T) {
	c := NewConfig(CliTestContext()).WithDatabase(DatabaseOptions{Driver: dsn.DriverSQLite3, DSN: t.TempDir() + "/target.db"})
	require.NoError(t, c.ConnectDb())
	t.Cleanup(func() { _ = entity.CloseDb(c.DbIfConnected()) })

	require.NoError(t, c.MigrateDbSchema())
	// Running it again on a migrated schema succeeds.
	require.NoError(t, c.MigrateDbSchema())

	assert.True(t, c.Db().Migrator().HasTable(&entity.Photo{}))

	var versions int64
	require.NoError(t, c.Db().Table("versions").Where("version = ? AND edition = ?", c.Version(), c.versionEdition()).Count(&versions).Error)
	assert.Equal(t, int64(1), versions)

	// No migration fails on a new schema.
	var failed int64
	require.NoError(t, c.Db().Table("migrations").Where("error <> ''").Count(&failed).Error)
	assert.Zero(t, failed)

	// No default records are created.
	var users int64
	require.NoError(t, c.Db().Model(&entity.User{}).Count(&users).Error)
	assert.Zero(t, users)
}
