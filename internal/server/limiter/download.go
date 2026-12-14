package limiter

import (
	"time"

	"golang.org/x/time/rate"
)

// Default download rate-limit parameters.
const (
	DefaultDownloadInterval = 5 * time.Millisecond   // average interval between downloads
	DefaultDownloadLimit    = 2000                   // burst limit of downloads
	DownloadArchives        = 20                     // archives a full burst allows at once
	DownloadArchiveInterval = 500 * time.Millisecond // average interval between archives
)

// Download limits single downloads and archive creation per client network (200 per second on average,
// with a burst of 2000 by default).
var Download = NewLimit(rate.Every(DefaultDownloadInterval), DefaultDownloadLimit)

// DownloadArchiveTokens returns the tokens creating an archive takes from limiter.Download (see ArchiveTokens).
func DownloadArchiveTokens() int {
	return ArchiveTokens(Download)
}

// ArchiveTokens returns the tokens creating an archive takes from the download limit l: a share of the burst, so
// a full burst allows at most DownloadArchives archives, or the tokens refilled in DownloadArchiveInterval if more,
// so archives start at most that often on average, but never more than the burst.
func ArchiveTokens(l *Limit) int {
	return min(max(l.BurstShare(DownloadArchives), l.RefillTokens(DownloadArchiveInterval)), max(1, l.burstSize))
}
