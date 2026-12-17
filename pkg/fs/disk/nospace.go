package disk

import (
	"errors"
	"os"
	"strings"
	"syscall"

	"github.com/photoprism/photoprism/pkg/log/status"
)

// NoSpaceMinFreeBytes is the free space below which a file system is confirmed full when an error reports a full
// disk only in its text. It does not depend on the StorageLow threshold, which may be disabled.
var NoSpaceMinFreeBytes = DefaultStorageLowBytes

// IsNoSpace reports whether err shows that a file system is out of space: the error is ENOSPC or EDQUOT, or it
// reports a full disk only in its text, as external converters do without the errno, and a fresh free-space check
// finds dir or the temporary folder below NoSpaceMinFreeBytes (confirmFull).
func IsNoSpace(err error, dir string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return true
	case strings.Contains(strings.ToLower(err.Error()), "no space left on device"):
		return confirmFull(dir)
	default:
		return false
	}
}

// confirmFull reports whether a fresh free-space check finds dir, or the temporary folder converters and libvips
// write to, below the confirmation floor; a folder whose free space cannot be read does not count.
func confirmFull(dir string) bool {
	FlushFree()

	for _, path := range []string{dir, os.TempDir()} {
		if path == "" {
			continue
		} else if free, total, err := Free(path); err == nil && belowFloor(free, total) {
			return true
		}
	}

	return false
}

// belowFloor reports whether free bytes are below NoSpaceMinFreeBytes; a file system that reports no total size
// is never below it, as for StorageLow.
func belowFloor(free, total uint64) bool {
	return total > 0 && free < NoSpaceMinFreeBytes
}

// AsInsufficientStorage maps an error that shows a full file system (IsNoSpace) to status.ErrInsufficientStorage
// and flushes the cached free-space probe so the next check reflects the full disk; nil and other errors are
// returned unchanged.
func AsInsufficientStorage(err error, dir string) error {
	if IsNoSpace(err, dir) {
		FlushFree()
		return status.ErrInsufficientStorage
	}

	return err
}
