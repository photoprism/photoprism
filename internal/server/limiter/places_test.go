package limiter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPlaces(t *testing.T) {
	t.Run("Burst", func(t *testing.T) {
		clientIp := "192.0.2.78"

		for i := 0; i < DefaultPlacesLimit; i++ {
			assert.True(t, Places.Allow(clientIp), i)
		}

		assert.False(t, Places.Allow(clientIp))
		assert.True(t, Places.Reject(clientIp))
		assert.False(t, Auth.Reject(clientIp))
		assert.False(t, Authorize.Reject(clientIp))
		assert.True(t, Places.Allow("192.0.2.79"))
	})
	t.Run("TypingRate", func(t *testing.T) {
		// The location dialog searches after a pause of 300 ms: ten searches 400 ms apart, as for a slow
		// typist, then two seconds to pick a result, for ten minutes.
		l := NewLimit(Places.rateLimit, Places.burstSize).IP("192.0.2.80")
		now := time.Now()

		for i := 0; i < 1000; i++ {
			assert.True(t, l.AllowN(now, 1), i)
			now = now.Add(400 * time.Millisecond)

			if i%10 == 9 {
				now = now.Add(2 * time.Second)
			}
		}
	})
	t.Run("LocationDialog", func(t *testing.T) {
		// One location after another for ten minutes: six searches 400 ms apart, a reverse lookup for the
		// picked result one second later, two map clicks a second apart, then three seconds to save.
		l := NewLimit(Places.rateLimit, Places.burstSize).IP("192.0.2.81")
		now := time.Now()

		for end := now.Add(10 * time.Minute); now.Before(end); {
			for i := 0; i < 6; i++ {
				assert.True(t, l.AllowN(now, 1))
				now = now.Add(400 * time.Millisecond)
			}

			for i := 0; i < 3; i++ {
				now = now.Add(time.Second)
				assert.True(t, l.AllowN(now, 1))
			}

			now = now.Add(3 * time.Second)
		}
	})
}
