package photoprism

import (
	"errors"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/log/status"
)

func TestConvert_InsufficientStorage(t *testing.T) {
	cfg := config.NewMinimalTestConfig(t.TempDir())
	convert := NewConvert(cfg)
	require.NotNil(t, convert)

	// Reset the storage-check latch, which an earlier test may have tripped by probing a
	// temp path that duf cannot resolve to a mount point.
	config.DisableStorageCheck.Store(false)

	t.Run("Healthy", func(t *testing.T) {
		disk.FlushFree()
		t.Cleanup(disk.FlushFree)
		disk.SetFree(cfg.StoragePath(), 999*disk.MB, 1000*disk.MB)
		cfg.Options().FilesQuota = 0

		assert.False(t, convert.insufficientStorage())
	})
	t.Run("StorageLow", func(t *testing.T) {
		disk.FlushFree()
		t.Cleanup(disk.FlushFree)
		disk.SetFree(cfg.StoragePath(), 1*disk.MB, 1000*disk.MB)
		cfg.Options().FilesQuota = 0

		assert.True(t, convert.insufficientStorage())
	})
}

func TestConvert_cancelInsufficientStorage(t *testing.T) {
	cfg := config.NewMinimalTestConfig(t.TempDir())
	convert := NewConvert(cfg)
	require.NotNil(t, convert)

	t.Run("CancelsRunningWorker", func(t *testing.T) {
		require.NoError(t, mutex.IndexWorker.Start())
		defer mutex.IndexWorker.Stop()
		require.False(t, mutex.IndexWorker.Canceled())

		convert.cancelInsufficientStorage()
		assert.True(t, mutex.IndexWorker.Canceled())
	})
	t.Run("IdempotentWhenAlreadyCanceled", func(t *testing.T) {
		require.NoError(t, mutex.IndexWorker.Start())
		defer mutex.IndexWorker.Stop()
		mutex.IndexWorker.Cancel()
		require.True(t, mutex.IndexWorker.Canceled())

		convert.cancelInsufficientStorage()
		assert.True(t, mutex.IndexWorker.Canceled())
	})
}

func TestConvert_ToImage_InsufficientStorage(t *testing.T) {
	cfg := config.TestConfig()
	convert := NewConvert(cfg)

	// Use a RAW source so ToImage actually attempts a write
	// (preview images and missing files short-circuit before the storage gate).
	mf, err := NewMediaFile(cfg.SamplesPath() + "/canon_eos_6d.dng")
	require.NoError(t, err)

	disk.FlushFree()
	t.Cleanup(disk.FlushFree)
	disk.SetFree(cfg.StoragePath(), 1*disk.MB, 1000*disk.MB)
	config.DisableStorageCheck.Store(false)

	_, err = convert.ToImage(mf, false)

	assert.Error(t, err)
	assert.True(t, errors.Is(err, status.ErrInsufficientStorage), "expected status.ErrInsufficientStorage, got %v", err)
}

func TestConvert_ToAvc_InsufficientStorage(t *testing.T) {
	cfg := config.TestConfig()
	convert := NewConvert(cfg)

	mf, err := NewMediaFile(cfg.SamplesPath() + "/gopher-video.mp4")
	require.NoError(t, err)

	disk.FlushFree()
	t.Cleanup(disk.FlushFree)
	disk.SetFree(cfg.StoragePath(), 1*disk.MB, 1000*disk.MB)
	config.DisableStorageCheck.Store(false)

	_, err = convert.ToAvc(mf, cfg.FFmpegEncoder(), false, false)

	assert.Error(t, err)
	assert.True(t, errors.Is(err, status.ErrInsufficientStorage), "expected status.ErrInsufficientStorage, got %v", err)
}

// TestConvert_ToImage_NoSpaceText verifies that converter output reporting a full disk ends the run only when a
// free-space check of the target folder confirms it.
func TestConvert_ToImage_NoSpaceText(t *testing.T) {
	cfg := config.TestConfig()
	convert := NewConvert(cfg)

	mf, err := NewMediaFile(cfg.SamplesPath() + "/gopher-video.mp4")
	require.NoError(t, err)

	bin := cfg.Options().FFmpegBin
	t.Cleanup(func() { cfg.Options().FFmpegBin = bin })
	cfg.Options().FFmpegBin = writeScript(t, "ffmpeg", "echo 'av_interleaved_write_frame(): No space left on device' >&2; exit 1")

	config.DisableStorageCheck.Store(false)
	disk.FlushFree()
	t.Cleanup(disk.FlushFree)

	t.Run("FreeSpace", func(t *testing.T) {
		minBytes := disk.NoSpaceMinFreeBytes
		t.Cleanup(func() { disk.NoSpaceMinFreeBytes = minBytes })
		disk.NoSpaceMinFreeBytes = 0
		_, err = convert.ToImage(mf, true)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "No space left on device")
		assert.False(t, errors.Is(err, status.ErrInsufficientStorage), "got %v", err)
	})
	t.Run("FullDisk", func(t *testing.T) {
		// The fresh free-space check after the failure finds the file system full, whatever the storage threshold.
		minBytes, pct := disk.NoSpaceMinFreeBytes, disk.StorageLowPct
		t.Cleanup(func() { disk.NoSpaceMinFreeBytes, disk.StorageLowPct = minBytes, pct })
		disk.NoSpaceMinFreeBytes, disk.StorageLowPct = math.MaxUint64, -1
		_, err = convert.ToImage(mf, true)
		assert.True(t, errors.Is(err, status.ErrInsufficientStorage), "got %v", err)
	})
}
