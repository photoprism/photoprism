package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// countFilesAndFoldersRecursive counts all files and folders, including the root.  An empty root folder has a count of 1 (itself).
func countFilesAndFoldersRecursive(root string) (int, error) {
	count := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

// logFilesInFolderRecursive reports all the files and folders found as a warning
func logFilesInFolderRecursive(root string) error {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		log.Warnf("%s %s", path, d.Type().String())
		return nil
	})
	return err
}

// TestValidateFiles checks that there are not extra files left behind in ImportPath, OriginalPath and SidecarPath.
// If extra files are found in these folders, then the names of ALL files in the specific folder will be logged as Warnings.
func TestValidateFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		// Count the number of files so we can check if some have been created/removed.
		// ToDo: refactor this so it will not fail to detect cases where a file is created and another file is deleted.
		c := TestConfig()
		importCount, err := countFilesAndFoldersRecursive(c.ImportPath())
		require.NoError(t, err, "counting ImportPath")
		originalsCount, err := countFilesAndFoldersRecursive(c.OriginalsPath())
		require.NoError(t, err, "counting OriginalsPath")
		sidecarCount, err := countFilesAndFoldersRecursive(c.SidecarPath())
		require.NoError(t, err, "counting SidecarPath")

		t.Cleanup(func() {
			t.Helper()

			failed := false
			// Validate the files on the file system
			c := TestConfig()
			if count, err := countFilesAndFoldersRecursive(c.ImportPath()); err != nil {
				failed = true
				t.Log(err)
			} else {
				if !assert.Equal(t, importCount, count, "files in %s", c.ImportPath()) {
					logFilesInFolderRecursive(c.ImportPath())
				}
			}
			if count, err := countFilesAndFoldersRecursive(c.OriginalsPath()); err != nil {
				failed = true
				t.Log(err)
			} else {
				if !assert.Equal(t, originalsCount, count, "files in %s", c.OriginalsPath()) {
					logFilesInFolderRecursive(c.OriginalsPath())
				}
			}
			if count, err := countFilesAndFoldersRecursive(c.SidecarPath()); err != nil {
				failed = true
				t.Log(err)
			} else {
				if !assert.Equal(t, sidecarCount, count, "files in %s", c.SidecarPath()) {
					logFilesInFolderRecursive(c.SidecarPath())
				}
			}

			if failed {
				t.Fatal()
			}
		})
	}
}
