package api

import (
	"os"
	"testing"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
)

func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		config.TestValidateFiles(t)
		testentity.TestValidateFixtures(t)
	}
}
