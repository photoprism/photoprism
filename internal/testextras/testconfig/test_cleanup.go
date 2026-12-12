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
		require.NoError(t, os.MkdirAll(op, 0o777))
		sp := c.SidecarPath()
		require.NoError(t, os.RemoveAll(sp))
		require.NoError(t, os.MkdirAll(sp, 0o777))
		cp := c.CachePath()
		require.NoError(t, os.RemoveAll(cp))
		require.NoError(t, os.MkdirAll(cp, 0o777))
	})
}
