package migrate

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/pkg/dsn"
)

// countryCodeMigration is the ID of the migration that changes country codes to lower case.
const countryCodeMigration = "20261231-000001"

// countryCodeColumns lists the migrated tables with their country column.
var countryCodeColumns = map[string]string{
	"photos":             "photo_country",
	"albums":             "album_country",
	"folders":            "folder_country",
	"auth_users_details": "user_country",
}

// testCountryCodes runs the migration for the dialect on temporary tables, which hide those of the test database.
func testCountryCodes(t *testing.T, db *gorm.DB, dialect string) {
	t.Helper()

	sqlDb, err := db.DB()
	require.NoError(t, err)
	sqlDb.SetMaxOpenConns(1)

	var migration *Migration

	for _, m := range Dialects[dialect] {
		if m.ID == countryCodeMigration {
			migration = &m
		}
	}

	require.NotNil(t, migration)
	exec := func(t *testing.T, stmt string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(stmt, args...).Error)
	}

	// drop removes temporary tables only, as others with the same name may exist in the test database.
	drop := func(t *testing.T, table string) {
		t.Helper()

		if dialect == dsn.DriverMySQL {
			exec(t, "DROP TEMPORARY TABLE IF EXISTS "+table)
		} else {
			exec(t, "DROP TABLE IF EXISTS temp."+table)
		}
	}

	// Other codes remain unchanged.
	migrated := []string{"by", "by", "zz", "de", "US"}

	type country struct{ ID, CountrySlug, CountryName, CountryNotes string }

	const updated = "2026-01-02 03:04:05"

	// create adds the tables with a row for each code, and the specified rows in countries.
	create := func(t *testing.T, countries ...string) {
		t.Helper()

		for table, column := range countryCodeColumns {
			exec(t, fmt.Sprintf("CREATE TEMPORARY TABLE %s (id INTEGER PRIMARY KEY, %s VARBINARY(2), updated_at DATETIME)", table, column))
			t.Cleanup(func() { drop(t, table) })

			for i, code := range []string{"BY", "by", "zz", "de", "US"} {
				exec(t, fmt.Sprintf("INSERT INTO %s VALUES (?, ?, ?)", table), i, code, updated)
			}
		}

		exec(t, "CREATE TEMPORARY TABLE countries (id VARBINARY(2) PRIMARY KEY, country_slug VARBINARY(160) UNIQUE, country_name VARCHAR(160), country_notes VARCHAR(1024))")
		t.Cleanup(func() { drop(t, "countries") })

		for _, code := range append([]string{"zz", "de"}, countries...) {
			name := map[string]string{"zz": "Unknown Country", "de": "Germany", "BY": "Unknown", "by": "Belarus"}[code]
			exec(t, "INSERT INTO countries VALUES (?, ?, ?, ?)", code, strings.ToLower(name), name, "Notes "+code)
		}
	}

	// check verifies the codes, the update times, and the rows of the countries.
	check := func(t *testing.T, notes string) {
		t.Helper()

		for table, column := range countryCodeColumns {
			var codes, times []string
			require.NoError(t, db.Raw(fmt.Sprintf("SELECT %s FROM %s ORDER BY id", column, table)).Scan(&codes).Error)
			assert.Equal(t, migrated, codes, table)
			require.NoError(t, db.Raw(fmt.Sprintf("SELECT DISTINCT CONCAT('', updated_at) FROM %s", table)).Scan(&times).Error)
			require.Len(t, times, 1, table)
			assert.Contains(t, times[0], "2026-01-02")
		}

		expected := []country{{"de", "germany", "Germany", "Notes de"}, {"zz", "unknown country", "Unknown Country", "Notes zz"}}

		if notes != "" {
			expected = append([]country{{"by", "belarus", "Belarus", notes}}, expected...)
		}

		var rows []country
		require.NoError(t, db.Raw("SELECT * FROM countries ORDER BY id").Scan(&rows).Error)
		assert.Equal(t, expected, rows)
	}

	for _, tt := range []struct {
		name      string
		countries []string
		notes     string
	}{
		{"Renamed", []string{"BY"}, "Notes BY"},
		{"Both", []string{"BY", "by"}, "Notes by"},
		{"LowerCase", []string{"by"}, "Notes by"},
		{"None", nil, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			create(t, tt.countries...)
			require.NoError(t, migration.Execute(db))
			check(t, tt.notes)
			require.NoError(t, migration.Execute(db))
			check(t, tt.notes)
		})
	}
	t.Run("MissingTable", func(t *testing.T) {
		// The test database does not contain a table with this name either.
		create(t, "BY")
		drop(t, "auth_users_details")
		require.NoError(t, migration.Execute(db))

		var codes []string
		require.NoError(t, db.Raw("SELECT photo_country FROM photos ORDER BY id").Scan(&codes).Error)
		assert.Equal(t, migrated, codes)
		require.NoError(t, db.Raw("SELECT id FROM countries WHERE id NOT IN ('zz', 'de')").Scan(&codes).Error)
		assert.Equal(t, []string{"by"}, codes)
	})
}

func TestCountryCodesSQLite3(t *testing.T) {
	db, err := openTestDb("sqlite3", filepath.Join(t.TempDir(), "countries.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = closeTestDb(db) })
	testCountryCodes(t, db, dsn.DriverSQLite3)
}

func TestCountryCodesMysql(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode: migrates tables on a database server")
	}

	db, err := openTestDb("mysql", testMysqlDSN())
	require.NoError(t, err)
	t.Cleanup(func() { _ = closeTestDb(db) })
	testCountryCodes(t, db, dsn.DriverMySQL)
}
