package limiter

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/pkg/http/header"
)

// Abort cancels the request with error 429 (too many requests).
func Abort(c *gin.Context) {
	c.AbortWithStatus(http.StatusTooManyRequests)
}

// AbortJSON cancels the request with error 429 (too many requests).
func AbortJSON(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded", "code": http.StatusTooManyRequests})
}

// AbortRetryJSON cancels the request with error 429 (too many requests) and a Retry-After header with the seconds
// the limit takes to refill n tokens. Authentication limits use AbortJSON, which does not say when to retry.
func AbortRetryJSON(c *gin.Context, l *Limit, n int) {
	if d := l.RetryAfter(n); d > 0 {
		c.Header(header.RetryAfter, strconv.Itoa(retryAfterSeconds(d)))
	}

	AbortJSON(c)
}

// retryAfterSeconds returns the duration in whole seconds, rounded up and at least 1.
func retryAfterSeconds(d time.Duration) int {
	return max(1, int(math.Ceil(d.Seconds())))
}
