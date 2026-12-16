//go:build !linux

package disk

import (
	"github.com/photoprism/photoprism/pkg/fs/duf"
)

// Space returns the free and total bytes of the filesystem that holds path, measured on every call.
func Space(path string) (free, total uint64, err error) {
	mount, err := duf.PathInfo(path)

	if err != nil {
		return 0, 0, err
	}

	return mount.Free, mount.Total, nil
}
