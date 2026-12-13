package search

import (
	"os"
	"testing"

	"github.com/photoprism/photoprism/internal/testextras/testentity"
)

func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		testentity.TestValidateFixtures(t)
	}
}
