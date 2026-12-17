package photoprism

import (
	"github.com/photoprism/photoprism/pkg/fs"
)

// MaxPreviewOutputBytes is the most image data a converter may write to stdout, whatever the originals limit. A
// JPEG at the default resolution limit of 150 MP takes at most about 441 MB, 2.94 bytes per pixel as measured for
// random noise at quality 100 with 4:4:4 sampling, and the embedded previews of RAW files are far smaller.
const MaxPreviewOutputBytes int64 = 512 * fs.MB

// previewOutputLimit returns the most image data a converter may write to stdout: the originals limit in bytes,
// or MaxPreviewOutputBytes if that is lower or the originals limit is disabled.
func previewOutputLimit(originalsLimitBytes int64) int64 {
	if originalsLimitBytes <= 0 {
		return MaxPreviewOutputBytes
	}

	return min(originalsLimitBytes, MaxPreviewOutputBytes)
}
