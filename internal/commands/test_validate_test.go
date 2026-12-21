package commands

import (
	"os"
	"testing"

	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
)

func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		testconfig.TestValidateFilesAndOptions(t)
		requireTestDb(t)
		testentity.TestValidateFixtures(t)
	}
}
