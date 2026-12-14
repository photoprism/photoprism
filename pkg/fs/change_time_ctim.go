//go:build linux || openbsd || dragonfly

package fs

import (
	"os"
	"syscall"
	"time"
)

// changeTime returns the change time from the Ctim field of the file status.
func changeTime(info os.FileInfo) (time.Time, bool) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(int64(st.Ctim.Sec), int64(st.Ctim.Nsec)), true //nolint:unconvert // field types differ by platform
	}

	return time.Time{}, false
}
