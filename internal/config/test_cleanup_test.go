package config

import (
	"os"
	"testing"

	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/stretchr/testify/require"
)

// CleanupTestRemoveOriginalsSidecar recreates the empty OriginalsPath, SidecarPath and CachePath
func CleanupTestRemoveOriginalsSidecar(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		c := TestConfig()
		op := c.OriginalsPath()
		require.NoError(t, os.RemoveAll(op))
		require.NoError(t, os.MkdirAll(op, fs.ModeDir))
		sp := c.SidecarPath()
		require.NoError(t, os.RemoveAll(sp))
		require.NoError(t, os.MkdirAll(sp, fs.ModeDir))
		cp := c.CachePath()
		require.NoError(t, os.RemoveAll(cp))
		require.NoError(t, os.MkdirAll(cp, fs.ModeDir))
	})
}
