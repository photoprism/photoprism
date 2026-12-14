package limiter

import (
	"time"

	"golang.org/x/time/rate"
)

// Default download rate-limit parameters.
const (
	DefaultDownloadInterval = 5 * time.Millisecond // average interval between downloads
	DefaultDownloadLimit    = 2000                 // burst limit of downloads
	DownloadArchives        = 20                   // archives a full burst allows at once
)

// Download limits original and archive downloads per client network (200 per second on average, with a burst
// of 2000 by default).
var Download = NewLimit(rate.Every(DefaultDownloadInterval), DefaultDownloadLimit)

// DownloadArchiveTokens returns the tokens creating an archive takes from limiter.Download, so that a full burst
// allows at most DownloadArchives archives.
func DownloadArchiveTokens() int {
	return Download.BurstShare(DownloadArchives)
}
