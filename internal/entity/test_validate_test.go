package entity

import (
	"os"
	"testing"
)

func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		TestValidateFixtures(t)
	}
}
