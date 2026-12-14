package migrate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDialectMysql(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode: migrates a schema on a database server")
	}

	dumpName, err := filepath.Abs("./testdata/migrate_mysql.sql")
	if err != nil {
		t.Fatal(err)
	}

	//nolint:gosec // G204: dumpName comes from a fixed local fixture path in testdata.
	if err = exec.Command("mariadb", "-u", "migrate", "-pmigrate", "migrate",
		"-e", "source "+dumpName).Run(); err != nil {
		t.Fatal(err)
	}

	log = logrus.StandardLogger()
	log.SetLevel(logrus.TraceLevel)

	port := os.Getenv("MARIADB_PORT")
	if port == "" {
		port = "4001"
	}

	db, err := openTestDb(
		"mysql",
		fmt.Sprintf("migrate:migrate@tcp(mariadb:%s)/migrate?charset=utf8mb4,utf8&collation=utf8mb4_unicode_ci&parseTime=true", port),
	)

	if err != nil || db == nil {
		if err != nil {
			t.Fatal(err)
		}

		return
	}

	defer closeTestDb(db)

	opt := Opt(true, true, nil)

	// Run pre-migrations.
	if err = Run(db, opt.Pre()); err != nil {
		t.Error(err)
	}

	if db.Migrator().HasTable(&Migration{}) && !db.Migrator().HasColumn(&Migration{}, "stage") {
		t.Log("migration: rerunning AutoMigrate as it was blocked by Once.")
		require.NoError(t, db.AutoMigrate(&Migration{}))
		// rerun pre-migrations, as the Migration table was blocked by Once.
		if err = Run(db, opt.Pre()); err != nil {
			t.Error(err)
		}
	}

	// Run migrations.
	if err = Run(db, opt); err != nil {
		t.Error(err)
	}

	stmt := db.Table("photos").Where("photo_caption = '' OR photo_caption IS NULL")

	count := int64(0)

	// Fetch count from database.
	if err = stmt.Count(&count).Error; err != nil {
		t.Error(err)
	} else {
		assert.EqualValues(t, 0, count)
	}
}
