package fs

import (
	"os"
	"time"
)

// ChangeTime returns the time the status of a file last changed, which a write or a change of its attributes
// sets and no caller can choose, and false if the file system does not report it.
func ChangeTime(info os.FileInfo) (time.Time, bool) {
	if info == nil {
		return time.Time{}, false
	}

	return changeTime(info)
}
