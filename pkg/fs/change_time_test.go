package fs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangeTime(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		_, ok := ChangeTime(nil)
		assert.False(t, ok)
	})
	t.Run("ChangedByChtimes", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("skipping test on other platforms: change times are checked on Linux")
		}
		fileName := filepath.Join(t.TempDir(), "file.txt")
		require.NoError(t, os.WriteFile(fileName, []byte("data"), ModeFile))
		before, err := os.Stat(fileName)
		require.NoError(t, err)
		changed, ok := ChangeTime(before)
		require.True(t, ok)
		assert.False(t, changed.IsZero())
		time.Sleep(10 * time.Millisecond)
		// Restoring the modification time still changes the change time.
		require.NoError(t, os.Chtimes(fileName, before.ModTime(), before.ModTime()))
		after, err := os.Stat(fileName)
		require.NoError(t, err)
		assert.Equal(t, before.ModTime(), after.ModTime())
		afterChanged, ok := ChangeTime(after)
		require.True(t, ok)
		assert.True(t, afterChanged.After(changed))
	})
}
