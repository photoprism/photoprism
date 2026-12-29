package audit

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/dsn"
)

// testProvider provides a database connection that is already open.
type testProvider struct {
	db *gorm.DB
}

// Db returns the connection.
func (p testProvider) Db() *gorm.DB { return p.db }

// openTransferTarget opens a database of the driver, and skips the test if its server cannot be reached.
func openTransferTarget(t *testing.T, driver string) *gorm.DB {
	t.Helper()

	var target, addr string

	switch driver {
	case dsn.DriverMySQL:
		if target = os.Getenv("PHOTOPRISM_TEST_DSN_MARIADB"); target == "" {
			target = "root:photoprism@tcp(mariadb:4001)/testdb_transfer?charset=utf8mb4,utf8&collation=utf8mb4_unicode_ci&parseTime=true"
		}

		conf, err := mysql.ParseDSN(target)

		require.NoError(t, err)
		addr = conf.Addr
	case dsn.DriverPostgres:
		if target = os.Getenv("PHOTOPRISM_TEST_DSN_POSTGRES"); target == "" {
			target = "postgres://photoprism:photoprism@postgres.:4002/testdb_transfer?sslmode=disable&TimeZone=UTC" //nolint:gosec // development environment
		}

		u, err := url.Parse(target)

		require.NoError(t, err)
		addr = u.Host
	default:
		target = filepath.Join(t.TempDir(), "target.db")
	}

	if addr != "" {
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second) //nolint:gosec // address of a test database

		if err != nil {
			t.Skipf("%s service not reachable at %s, start it with docker compose to run this test", driver, addr)
		}

		_ = conn.Close()
	}

	db, err := entity.OpenDb(driver, entity.TestDbDSN(driver, target))

	require.NoError(t, err)
	t.Cleanup(func() { _ = entity.CloseDb(db) })

	return db
}

// TestTransfer checks that the entries can be checked after they were copied to another database.
func TestTransfer(t *testing.T) {
	source := entity.Db()
	tables := entity.Tables{}

	for _, model := range []any{&entity.AuditEvent{}, &entity.AuditEventTarget{}, &entity.AuditEventHead{}} {
		stmt := &gorm.Statement{DB: source}

		require.NoError(t, stmt.Parse(model))
		tables[stmt.Table] = model
	}

	for _, driver := range []string{dsn.DriverSQLite3, dsn.DriverMySQL, dsn.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			startChain(t, 20)

			e := testEntry(" Zürich 東京 🏔️ \\x41 'quoted' ")
			e.Targets = append(e.Targets, activity.Target{UID: "zip"}, activity.Target{UID: "caption", Changes: changes.Changes{
				"Caption": {Old: "\\x41\n\x00", New: "🏔️ <b>"}, "Lat": {Old: 0, New: 53.5461},
			}})

			activity.Record(e)

			target := openTransferTarget(t, driver)

			for _, model := range tables {
				require.NoError(t, target.Migrator().DropTable(model))
				require.NoError(t, target.AutoMigrate(model))
			}

			_, err := tables.Transfer(source, target, entity.TransferOptions{})

			require.NoError(t, err)

			previous := entity.Db()
			entity.SetDbProvider(testProvider{target})
			t.Cleanup(func() { entity.SetDbProvider(testProvider{previous}) })

			assert.Equal(t, Result{Checked: 21}, verifyChain(t))
			activity.Record(testEntry("next"))
			assert.Equal(t, Result{Checked: 22}, verifyChain(t))
			entity.SetDbProvider(testProvider{previous})
		})
	}
}
