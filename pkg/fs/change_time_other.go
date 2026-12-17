//go:build !linux && !openbsd && !darwin && !freebsd && !netbsd && !dragonfly

package fs

import (
	"os"
	"time"
)

// changeTime reports that the change time is not available on this platform.
func changeTime(os.FileInfo) (time.Time, bool) {
	return time.Time{}, false
}
