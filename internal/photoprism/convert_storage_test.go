package photoprism

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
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
	testconfig.CleanupTestRemoveOriginalsSidecar(t)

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
	testconfig.CleanupTestRemoveOriginalsSidecar(t)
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

// TestConvert_ToAvc_NoSpaceText verifies that transcoder output reporting a full disk ends the run only when a
// free-space check confirms it, and that a hardware encoder then falls back to neither a retry nor software.
func TestConvert_ToAvc_NoSpaceText(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	cfg := config.TestConfig()
	convert := NewConvert(cfg)

	mf, err := NewMediaFile(filepath.Join(cfg.SamplesPath(), "gopher-video.mp4"))
	require.NoError(t, err)

	outputName := filepath.Join(cfg.SidecarPath(), cfg.SamplesPath(), "gopher-video.mp4.avc")
	_ = os.Remove(outputName)
	t.Cleanup(func() { _ = os.Remove(outputName) })

	countName := filepath.Join(t.TempDir(), "runs")
	bin := cfg.Options().FFmpegBin
	t.Cleanup(func() { cfg.Options().FFmpegBin = bin })
	cfg.Options().FFmpegBin = writeScript(t, "ffmpeg", "echo run >> '"+countName+"'\n"+
		"echo '  title           : metadata only' >&2\n"+
		"for last; do :; done; echo \"Error opening output file $last.\" >&2\n"+
		"echo '[out#0/mp4 @ 0x5] Error writing trailer: No space left on device' >&2\n"+
		"echo '[libx264 @ 0x6] frame I:3     Avg QP:20.00  size: 12345' >&2\n"+
		"echo '[libx264 @ 0x6] ref B L1: 90.0% 10.0%' >&2\n"+
		"echo '[libx264 @ 0x6] kb/s:150.77' >&2\n"+
		"echo '[aac @ 0x7] Qavg: 1234.567' >&2; exit 1")

	runs := func(t *testing.T) int {
		t.Helper()
		data, readErr := os.ReadFile(countName) //nolint:gosec // test temp file
		require.NoError(t, readErr)
		require.NoError(t, os.Remove(countName))
		return strings.Count(string(data), "run")
	}

	storageCheck := config.DisableStorageCheck.Load()
	t.Cleanup(func() { config.DisableStorageCheck.Store(storageCheck) })
	config.DisableStorageCheck.Store(false)
	disk.FlushFree()
	t.Cleanup(disk.FlushFree)

	t.Run("FreeSpace", func(t *testing.T) {
		minBytes := disk.NoSpaceMinFreeBytes
		t.Cleanup(func() { disk.NoSpaceMinFreeBytes = minBytes })
		disk.NoSpaceMinFreeBytes = 0
		_, err = convert.ToAvc(mf, encode.SoftwareAvc, false, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "No space left on device")
		assert.NotContains(t, err.Error(), "metadata only")
		assert.NotContains(t, err.Error(), cfg.SidecarPath())
		assert.Contains(t, err.Error(), "Error opening output file .gopher-video.mp4.avc")
		assert.False(t, errors.Is(err, status.ErrInsufficientStorage), "got %v", err)
		assert.Equal(t, 1, runs(t))
	})
	t.Run("FullDisk", func(t *testing.T) {
		minBytes, pct := disk.NoSpaceMinFreeBytes, disk.StorageLowPct
		t.Cleanup(func() { disk.NoSpaceMinFreeBytes, disk.StorageLowPct = minBytes, pct })
		disk.NoSpaceMinFreeBytes, disk.StorageLowPct = math.MaxUint64, -1
		_, err = convert.ToAvc(mf, encode.NvidiaAvc, false, false)
		assert.True(t, errors.Is(err, status.ErrInsufficientStorage), "got %v", err)
		assert.Equal(t, 1, runs(t))
	})
	t.Run("MetadataOnly", func(t *testing.T) {
		// Text in the input's metadata is not the transcoder's diagnostic.
		minBytes, pct := disk.NoSpaceMinFreeBytes, disk.StorageLowPct
		t.Cleanup(func() { disk.NoSpaceMinFreeBytes, disk.StorageLowPct = minBytes, pct })
		disk.NoSpaceMinFreeBytes, disk.StorageLowPct = math.MaxUint64, -1
		cfg.Options().FFmpegBin = writeScript(t, "ffmpeg", "echo '    title           : No space left on device' >&2\n"+
			"echo 'Unknown encoder libx264' >&2; exit 1")
		_, err = convert.ToAvc(mf, encode.SoftwareAvc, false, false)
		require.Error(t, err)
		assert.False(t, errors.Is(err, status.ErrInsufficientStorage), "got %v", err)
		assert.NotContains(t, err.Error(), "No space left on device")
	})
}
