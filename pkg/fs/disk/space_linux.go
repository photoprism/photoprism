//go:build linux

package disk

import (
	"golang.org/x/sys/unix"
)

// Space returns the free and total bytes of the filesystem that holds path, measured on every call with a
// single statfs of path, so other mounts are not touched.
func Space(path string) (free, total uint64, err error) {
	var stat unix.Statfs_t

	if err = unix.Statfs(path, &stat); err != nil {
		return 0, 0, err
	}

	// Block counts are in fragment size units, which some filesystems report apart from the block size.
	size := uint64(stat.Frsize) //nolint:gosec // fragment size is positive

	if size == 0 {
		size = uint64(stat.Bsize) //nolint:gosec // block size is positive
	}

	return stat.Bavail * size, stat.Blocks * size, nil
}
