package disk

import (
	"errors"
	"fmt"
	"math"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/log/status"
)

// confirmFloor sets the confirmation floor until the test ends: full makes every file system count as full, and
// otherwise none does.
func confirmFloor(t *testing.T, full bool) {
	t.Helper()
	minBytes := NoSpaceMinFreeBytes
	t.Cleanup(func() { NoSpaceMinFreeBytes = minBytes })

	if full {
		NoSpaceMinFreeBytes = math.MaxUint64
	} else {
		NoSpaceMinFreeBytes = 0
	}
}

func TestIsNoSpace(t *testing.T) {
	textErr := errors.New("vips2png: unable to write to target: No space left on device")

	t.Run("Nil", func(t *testing.T) {
		assert.False(t, IsNoSpace(nil, t.TempDir()))
	})
	t.Run("Errno", func(t *testing.T) {
		confirmFloor(t, false)
		assert.True(t, IsNoSpace(syscall.ENOSPC, t.TempDir()))
		assert.True(t, IsNoSpace(syscall.ENOSPC, ""))
	})
	t.Run("Quota", func(t *testing.T) {
		confirmFloor(t, false)
		assert.True(t, IsNoSpace(fmt.Errorf("write failed (%w)", syscall.EDQUOT), t.TempDir()))
	})
	t.Run("WrappedErrno", func(t *testing.T) {
		assert.True(t, IsNoSpace(fmt.Errorf("convert: failed (%w)", syscall.ENOSPC), t.TempDir()))
	})
	t.Run("TextWithFreeSpace", func(t *testing.T) {
		// The text alone does not show a full disk while the file systems have free space.
		confirmFloor(t, false)
		assert.False(t, IsNoSpace(textErr, t.TempDir()))
	})
	t.Run("TextWithLowSpace", func(t *testing.T) {
		confirmFloor(t, true)
		assert.True(t, IsNoSpace(textErr, t.TempDir()))
	})
	t.Run("ThresholdDisabled", func(t *testing.T) {
		// The confirmation does not depend on the StorageLow threshold, which is disabled by default.
		pct := StorageLowPct
		t.Cleanup(func() { StorageLowPct = pct })
		StorageLowPct = -1
		confirmFloor(t, true)
		assert.True(t, IsNoSpace(textErr, t.TempDir()))
	})
	t.Run("Unrelated", func(t *testing.T) {
		confirmFloor(t, true)
		assert.False(t, IsNoSpace(errors.New("permission denied"), t.TempDir()))
	})
}

func TestConfirmFull(t *testing.T) {
	t.Run("FreeSpace", func(t *testing.T) {
		confirmFloor(t, false)
		assert.False(t, confirmFull(t.TempDir()))
	})
	t.Run("LowSpace", func(t *testing.T) {
		confirmFloor(t, true)
		assert.True(t, confirmFull(t.TempDir()))
	})
	t.Run("TempFolder", func(t *testing.T) {
		// Without a target folder, the temporary folder is still checked.
		confirmFloor(t, true)
		assert.True(t, confirmFull(""))
	})
	t.Run("Fresh", func(t *testing.T) {
		// A cached probe that reports a full disk is not trusted: with a floor of one byte, only the cached
		// value counts as full.
		confirmFloor(t, false)
		NoSpaceMinFreeBytes = 1
		dir := t.TempDir()
		SetFree(dir, 0, 1<<40)
		assert.False(t, confirmFull(dir))
	})
	t.Run("Unreadable", func(t *testing.T) {
		confirmFloor(t, false)
		assert.False(t, confirmFull("/nonexistent/folder"))
	})
}

func TestBelowFloor(t *testing.T) {
	t.Run("Defaults", func(t *testing.T) {
		assert.True(t, belowFloor(50*MB, 1000*MB))
		assert.False(t, belowFloor(500*MB, 100000*MB))
		// A large volume with a small share free is not full.
		assert.False(t, belowFloor(150000*MB, 16000000*MB))
	})
	t.Run("UnknownTotal", func(t *testing.T) {
		assert.False(t, belowFloor(500*MB, 0))
		assert.False(t, belowFloor(0, 0))
	})
}

func TestAsInsufficientStorage(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		assert.Nil(t, AsInsufficientStorage(nil, t.TempDir()))
	})
	t.Run("NoSpaceMapsToSentinel", func(t *testing.T) {
		// Seed the cache so we can confirm the flush.
		SetFree("/tmp/disk-nospace-test", 1<<30, 1<<40)
		err := AsInsufficientStorage(syscall.ENOSPC, t.TempDir())
		assert.ErrorIs(t, err, status.ErrInsufficientStorage)

		freeMu.RLock()
		_, cached := freeCache["/tmp/disk-nospace-test"]
		freeMu.RUnlock()
		assert.False(t, cached, "free-space cache should be flushed after an out-of-space error")
	})
	t.Run("TextWithFreeSpace", func(t *testing.T) {
		confirmFloor(t, false)
		orig := errors.New("convert: exit status 1: no space left on device")
		assert.Equal(t, orig, AsInsufficientStorage(orig, t.TempDir()))
	})
	t.Run("TextWithLowSpace", func(t *testing.T) {
		confirmFloor(t, true)
		err := AsInsufficientStorage(errors.New("convert: exit status 1: no space left on device"), t.TempDir())
		assert.ErrorIs(t, err, status.ErrInsufficientStorage)
	})
	t.Run("Unrelated", func(t *testing.T) {
		orig := errors.New("permission denied")
		assert.Equal(t, orig, AsInsufficientStorage(orig, t.TempDir()))
	})
}
