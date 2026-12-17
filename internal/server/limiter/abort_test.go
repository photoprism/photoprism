package limiter

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/pkg/http/header"
)

// abortTestContext returns a test context and its response recorder.
func abortTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/", nil)
	return c, w
}

func TestAbort(t *testing.T) {
	c, w := abortTestContext()
	Abort(c)
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Empty(t, w.Header().Get(header.RetryAfter))
}

func TestAbortJSON(t *testing.T) {
	c, w := abortTestContext()
	AbortJSON(c)
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Empty(t, w.Header().Get(header.RetryAfter))
}

func TestAbortRetryJSON(t *testing.T) {
	t.Run("Download", func(t *testing.T) {
		l := NewLimit(rate.Every(DefaultDownloadInterval), DefaultDownloadLimit)
		assert.True(t, l.AllowN("192.0.2.60", DefaultDownloadLimit))
		c, w := abortTestContext()
		AbortRetryJSON(c, l, 1)
		assert.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "1", w.Header().Get(header.RetryAfter))
	})
	t.Run("SlowRefill", func(t *testing.T) {
		l := NewLimit(rate.Every(10*time.Second), 3)
		assert.True(t, l.AllowN("192.0.2.61", 3))
		c, w := abortTestContext()
		AbortRetryJSON(c, l, 2)
		assert.Equal(t, "20", w.Header().Get(header.RetryAfter))
	})
	t.Run("NoRefill", func(t *testing.T) {
		l := NewLimit(0, 3)
		assert.True(t, l.AllowN("192.0.2.65", 3))
		c, w := abortTestContext()
		AbortRetryJSON(c, l, 1)
		assert.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Empty(t, w.Header().Get(header.RetryAfter))
	})
}

func TestRetryAfterSeconds(t *testing.T) {
	assert.Equal(t, 1, retryAfterSeconds(0))
	assert.Equal(t, 1, retryAfterSeconds(5*time.Millisecond))
	assert.Equal(t, 2, retryAfterSeconds(1001*time.Millisecond))
	assert.Equal(t, 60, retryAfterSeconds(time.Minute))
}
