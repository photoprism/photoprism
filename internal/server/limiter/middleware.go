package limiter

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// Middleware registers the IP rate limiter middleware.
func Middleware(limiter *Limit) gin.HandlerFunc {
	return func(c *gin.Context) {
		if clientIp := header.ClientIP(c); !limiter.IP(clientIp).Allow() {
			event.RateLimitExceeded(clientIp, "request")
			c.AbortWithStatus(http.StatusTooManyRequests)
			return
		}
	}
}
