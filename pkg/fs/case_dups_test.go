package fs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCaseDuplicates(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := t.TempDir()
		for _, name := range []string{"IMG_1.DNG", "IMG_1.dng", "img_1.Dng", "IMG_1.xmp", "IMG_2.jpg"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name), ModeFile))
		}
		require.NoError(t, os.Mkdir(filepath.Join(dir, "img_2.JPG"), ModeDir))
		dups, err := CaseDuplicates(dir)
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"IMG_1.dng": true, "img_1.Dng": true}, dups)
	})
	t.Run("None", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.jpg"), []byte("a"), ModeFile))
		dups, err := CaseDuplicates(dir)
		require.NoError(t, err)
		assert.Empty(t, dups)
	})
	t.Run("Missing", func(t *testing.T) {
		_, err := CaseDuplicates(filepath.Join(t.TempDir(), "missing"))
		assert.Error(t, err)
	})
}
