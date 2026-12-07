package commands

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

// TestImportCommand_UploadWorkers checks that imports from the command line do not wait for upload slots.
func TestImportCommand_UploadWorkers(t *testing.T) {
	limit := max(get.Config().UploadWorkers(), 1)
	for range limit {
		release, err := mutex.AcquireUploadWorker(context.Background(), limit)
		require.NoError(t, err)
		t.Cleanup(release)
	}
	require.Equal(t, limit, mutex.UploadWorkersBusy(limit))
	done := make(chan error, 1)
	go func() {
		_, err := RunWithTestContext(ImportCommand, []string{"import", t.TempDir()})
		done <- err
	}()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(60 * time.Second):
		require.FailNow(t, "import must not wait for upload slots")
	}
}
