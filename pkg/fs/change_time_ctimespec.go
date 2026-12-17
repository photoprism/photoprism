//go:build darwin || freebsd || netbsd

package fs

import (
	"os"
	"syscall"
	"time"
)

// changeTime returns the change time from the Ctimespec field of the file status.
func changeTime(info os.FileInfo) (time.Time, bool) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(int64(st.Ctimespec.Sec), int64(st.Ctimespec.Nsec)), true //nolint:unconvert // field types differ by platform
	}

	return time.Time{}, false
}
