package photoprism

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestCleanUp_Cache(t *testing.T) {
	// The cache folders of this config are its own, so only the files the test writes are walked.
	cfg := config.NewMinimalTestConfigWithDb("cleanup-cache", t.TempDir())
	t.Cleanup(func() {
		_ = cfg.CloseDb()
		Config().RegisterDb()
	})

	// writeCached writes the cached video of a live photo and its transcode, and returns their names.
	writeCached := func(hash string) []string {
		base := filepath.Join(cfg.MediaFileCachePath(hash), hash+fs.ExtMp4)
		names := []string{base, base + fs.ExtAvc}
		for _, name := range names {
			require.NoError(t, fs.WriteString(name, "video"))
		}
		return names
	}

	indexed := writeCached(entity.FileFixtures.Get("exampleFileName.jpg").FileHash)
	orphaned := writeCached(rnd.Base36(40))

	deleted, err := NewCleanUp(cfg).Cache(CleanUpOptions{})
	require.NoError(t, err)
	assert.Equal(t, len(orphaned), deleted)

	t.Run("Indexed", func(t *testing.T) {
		for _, name := range indexed {
			assert.FileExists(t, name)
		}
	})
	t.Run("Orphaned", func(t *testing.T) {
		for _, name := range orphaned {
			_, statErr := os.Stat(name)
			assert.True(t, os.IsNotExist(statErr), name)
		}
	})
}
