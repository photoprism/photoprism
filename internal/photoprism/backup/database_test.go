package backup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestDatabase(t *testing.T) {
	testconfig.CleanupTestResetNamedOptions(t, get.Config(), "DatabaseName", "DatabaseServer", "DatabaseUser", "DatabasePassword")
	t.Run("Force", func(t *testing.T) {
		backupPath, err := filepath.Abs("./testdata/sqlite")

		if err != nil {
			t.Fatal(err)
		}

		if err = os.MkdirAll(backupPath, fs.ModeDir); err != nil {
			t.Fatal(err)
		}

		err = Database(backupPath, "", false, true, 2)

		assert.NoError(t, err)

		if err = os.RemoveAll(backupPath); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ForceStdOut", func(t *testing.T) {
		backupPath, err := filepath.Abs("./testdata/sqlite")

		if err != nil {
			t.Fatal(err)
		}

		if err = os.MkdirAll(backupPath, fs.ModeDir); err != nil {
			t.Fatal(err)
		}

		err = Database(backupPath, "", true, true, 2)

		assert.NoError(t, err)

		if err = os.RemoveAll(backupPath); err != nil {
			t.Fatal(err)
		}
	})
}
