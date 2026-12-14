package testconfig

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
)

// CleanupTestRemoveOriginalsSidecar recreates the empty OriginalsPath, SidecarPath and CachePath
func CleanupTestRemoveOriginalsSidecar(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		c := config.TestConfig()
		op := c.OriginalsPath()
		require.NoError(t, os.RemoveAll(op))
		sp := c.SidecarPath()
		require.NoError(t, os.RemoveAll(sp))
		cp := c.CachePath()
		require.NoError(t, os.RemoveAll(cp))
		require.NoError(t, c.CreateDirectories())
	})
}
