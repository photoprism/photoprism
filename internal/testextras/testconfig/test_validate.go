package testconfig

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	gcmp "github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
)

// listFilesAndFoldersRecursive lists all files and folders.
func listFilesAndFoldersRecursive(root string) (files []string, err error) {
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		files = append(files, fmt.Sprintf("%s\t%s", path, d.Type().String()))
		return nil
	})
	return
}

// TestValidateFilesAndOptions checks that there are not extra files left behind in ImportPath, OriginalPath and SidecarPath.
// If extra files are found in these folders, then the names of ALL files in the specific folder will be logged as Warnings.
func TestValidateFilesAndOptions(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		// Count the number of files so we can check if some have been created/removed.
		// ToDo: refactor this so it will not fail to detect cases where a file is created and another file is deleted.
		c := config.TestConfig()
		o := c.Options()
		optExpect := *o
		s := c.Settings()
		setExpect := *s
		importFiles, err := listFilesAndFoldersRecursive(c.ImportPath())
		require.NoError(t, err, "listing ImportPath")
		originalFiles, err := listFilesAndFoldersRecursive(c.OriginalsPath())
		require.NoError(t, err, "listing OriginalsPath")
		sidecarFiles, err := listFilesAndFoldersRecursive(c.SidecarPath())
		require.NoError(t, err, "listing SidecarPath")

		t.Cleanup(func() {
			t.Helper()
			o := c.Options()
			optActual := *o
			s := c.Settings()
			setActual := *s

			failed := false
			// Validate the files on the file system
			importFilesAfter, err := listFilesAndFoldersRecursive(c.ImportPath())
			require.NoError(t, err, "listing ImportPath")
			if diff := gcmp.Diff(importFiles, importFilesAfter); diff != "" {
				failed = true
				t.Logf("Import: Difference is %s", diff)
			}
			originalFilesAfter, err := listFilesAndFoldersRecursive(c.OriginalsPath())
			require.NoError(t, err, "listing OriginalsPath")
			if diff := gcmp.Diff(originalFiles, originalFilesAfter); diff != "" {
				failed = true
				t.Logf("Original: Difference is %s", diff)
			}
			sidecarFilesAfter, err := listFilesAndFoldersRecursive(c.SidecarPath())
			require.NoError(t, err, "listing SidecarPath")
			if diff := gcmp.Diff(sidecarFiles, sidecarFilesAfter); diff != "" {
				failed = true
				t.Logf("Sidecar: Difference is %s", diff)
			}

			optIU := cmpopts.IgnoreUnexported(config.Options{})
			if diff := gcmp.Diff(optExpect, optActual, optIU); diff != "" {
				failed = true
				t.Logf("Config.Options: Difference is %s", diff)
			}

			optIU = cmpopts.IgnoreUnexported(customize.Settings{})
			if diff := gcmp.Diff(setExpect, setActual, optIU); diff != "" {
				failed = true
				t.Logf("Config.Settings: Difference is %s", diff)
			}

			if failed {
				t.Fatal()
			}
		})
	}
}
