package limiter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
		// 250 ms, and a selection archive (create and fetch) every ten seconds, for ten minutes.
		l := NewLimit(Download.rateLimit, Download.burstSize).IP("192.0.2.92")
		now := time.Now()

		for end := now.Add(10 * time.Minute); now.Before(end); now = now.Add(time.Second) {
			assert.True(t, l.AllowN(now, 20))

			for i := 0; i < 4; i++ {
				assert.True(t, l.AllowN(now.Add(time.Duration(i)*250*time.Millisecond), 1))
			}
		}

		for i := 0; i < 60; i++ {
			assert.True(t, l.AllowN(now, 2))
			now = now.Add(10 * time.Second)
		}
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
