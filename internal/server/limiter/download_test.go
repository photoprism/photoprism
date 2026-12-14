package limiter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"
)

// TestDownload checks the burst, keys and default rate of limiter.Download against typical download patterns.
func TestDownload(t *testing.T) {
	t.Run("Burst", func(t *testing.T) {
		// A fixed time keeps the bucket from refilling while the burst is used up.
		l := NewLimit(Download.rateLimit, Download.burstSize).IP("192.0.2.90")
		now := time.Now()

		for i := 0; i < DefaultDownloadLimit; i++ {
			assert.True(t, l.AllowN(now, 1), i)
		}

		assert.False(t, l.AllowN(now, 1))
		assert.True(t, l.AllowN(now.Add(DefaultDownloadInterval), 1))
	})
	t.Run("Keys", func(t *testing.T) {
		assert.True(t, Download.Allow("192.0.2.91"))
		assert.NotSame(t, Download.IP("192.0.2.91"), Download.IP("192.0.2.95"))
		assert.NotSame(t, Download.IP("192.0.2.91"), Auth.IP("192.0.2.91"))
	})
	t.Run("WebUI", func(t *testing.T) {
		// A picture with 20 files downloaded at once, then the export dialog handing off one file every
		// 250 ms, for ten minutes, then a selection archive every ten seconds.
		l := NewLimit(Download.rateLimit, Download.burstSize).IP("192.0.2.92")
		now := time.Now()

		for end := now.Add(10 * time.Minute); now.Before(end); now = now.Add(time.Second) {
			assert.True(t, l.AllowN(now, 20))

			for i := 0; i < 4; i++ {
				assert.True(t, l.AllowN(now.Add(time.Duration(i)*250*time.Millisecond), 1))
			}
		}

		for i := 0; i < 60; i++ {
			assert.True(t, l.AllowN(now, DownloadArchiveTokens()))
			now = now.Add(10 * time.Second)
		}
	})
	t.Run("Archives", func(t *testing.T) {
		// Five album or selection archives in a row, then single downloads of 20 files at once, every ten seconds.
		l := NewLimit(Download.rateLimit, Download.burstSize).IP("192.0.2.96")
		now := time.Now()

		for end := now.Add(10 * time.Minute); now.Before(end); now = now.Add(10 * time.Second) {
			for i := 0; i < 5; i++ {
				assert.True(t, l.AllowN(now, DownloadArchiveTokens()))
			}

			assert.True(t, l.AllowN(now, 20))
		}
	})
	t.Run("ArchiveBurst", func(t *testing.T) {
		// A full burst allows DownloadArchives archives at once, and the next one after the refill of its tokens.
		l := NewLimit(Download.rateLimit, Download.burstSize).IP("192.0.2.97")
		now := time.Now()

		for i := 0; i < DownloadArchives; i++ {
			assert.True(t, l.AllowN(now, DownloadArchiveTokens()), i)
		}

		assert.False(t, l.AllowN(now, DownloadArchiveTokens()))
		assert.True(t, l.AllowN(now.Add(time.Duration(DownloadArchiveTokens())*DefaultDownloadInterval), DownloadArchiveTokens()))
	})
	t.Run("SyncRate", func(t *testing.T) {
		// A client that downloads one file after another over 1 Gbit/s (about 117 MB/s) for ten minutes:
		// 1.5 MB pictures with a 5 KB sidecar each, which is about 155 downloads per second.
		l := NewLimit(Download.rateLimit, Download.burstSize).IP("192.0.2.93")
		now := time.Now()
		const bytesPerSecond = 117 * 1000 * 1000

		for end := now.Add(10 * time.Minute); now.Before(end); {
			for _, size := range []int{1500 * 1000, 5 * 1000} {
				assert.True(t, l.AllowN(now, 1))
				now = now.Add(time.Duration(size) * time.Second / bytesPerSecond)
			}
		}
	})
	t.Run("OverRate", func(t *testing.T) {
		// A client sending 400 requests per second is refused once the burst is used up, after 10 seconds.
		l := NewLimit(Download.rateLimit, Download.burstSize).IP("192.0.2.94")
		now := time.Now()
		refused := 0

		for i := 0; i < 400*20; i++ {
			if !l.AllowN(now, 1) {
				refused++
			}

			now = now.Add(time.Second / 400)
		}

		assert.InDelta(t, 400*20-DefaultDownloadLimit-200*20, refused, 10)
	})
}

// TestDownloadArchiveTokens checks the share of the burst that creating an archive takes.
func TestDownloadArchiveTokens(t *testing.T) {
	orig := Download
	t.Cleanup(func() { Download = orig })
	t.Run("Default", func(t *testing.T) {
		Download = NewLimit(rate.Every(DefaultDownloadInterval), DefaultDownloadLimit)
		assert.Equal(t, 100, DownloadArchiveTokens())
	})
	t.Run("SmallBurst", func(t *testing.T) {
		Download = NewLimit(rate.Every(time.Second), 10)
		assert.Equal(t, 1, DownloadArchiveTokens())
	})
	t.Run("UnevenBurst", func(t *testing.T) {
		// A share is rounded up, so a full burst never allows more than DownloadArchives archives.
		Download = NewLimit(rate.Every(time.Second), 59)
		assert.Equal(t, 3, DownloadArchiveTokens())
		assert.LessOrEqual(t, 59/DownloadArchiveTokens(), DownloadArchives)
		Download = NewLimit(rate.Every(time.Second), 39)
		assert.LessOrEqual(t, 39/DownloadArchiveTokens(), DownloadArchives)
	})
	t.Run("Disabled", func(t *testing.T) {
		Download = NewLimit(rate.Inf, 0)
		assert.Equal(t, 1, DownloadArchiveTokens())
		assert.True(t, Download.AllowN("192.0.2.98", DownloadArchiveTokens()))
	})
}

// TestArchiveTokens checks that archives are bounded by a share of the burst and by the refill of the limit.
func TestArchiveTokens(t *testing.T) {
	for _, tc := range []struct {
		name     string
		interval time.Duration
		burst    int
		want     int
	}{
		{name: "Default", interval: DefaultDownloadInterval, burst: DefaultDownloadLimit, want: 100},
		{name: "SlowRefill", interval: time.Second, burst: DefaultDownloadLimit, want: 100},
		{name: "FastRefill", interval: time.Millisecond, burst: DefaultDownloadLimit, want: 500},
		{name: "SmallBurst", interval: DefaultDownloadInterval, burst: 100, want: 100},
		{name: "TinyBurst", interval: DefaultDownloadInterval, burst: 20, want: 20},
		{name: "Minimum", interval: DefaultDownloadInterval, burst: 3, want: 3},
		{name: "MinimumSlow", interval: time.Second, burst: 3, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ArchiveTokens(NewLimit(rate.Every(tc.interval), tc.burst)))
		})
	}
	t.Run("Disabled", func(t *testing.T) {
		assert.Equal(t, 1, ArchiveTokens(NewLimit(rate.Inf, 0)))
	})
	t.Run("SustainedRate", func(t *testing.T) {
		// Archives start at most once per DownloadArchiveInterval on average unless the burst is smaller.
		for _, interval := range []time.Duration{time.Millisecond, DefaultDownloadInterval, 50 * time.Millisecond} {
			l := NewLimit(rate.Every(interval), DefaultDownloadLimit)
			assert.GreaterOrEqual(t, time.Duration(ArchiveTokens(l))*interval, DownloadArchiveInterval, interval)
		}
	})
}
