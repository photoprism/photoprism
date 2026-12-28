package header

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// Endpoint returns the method and route pattern of the request, e.g. "PUT /api/v1/photos/:uid". It never contains
// values from the URL, such as tokens.
func Endpoint(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}

	return strings.TrimSpace(c.Request.Method + " " + c.FullPath())
}

// RemoteIP returns the address of the peer that sent the request, which is a proxy if there is one.
func RemoteIP(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}

	return IP(c.RemoteIP(), "")
}

// UnverifiedForwardedFor returns the X-Forwarded-For values of the request if they did not determine the client
// address, because the peer is not a trusted proxy. Any client can send them, so they must not be relied on.
func UnverifiedForwardedFor(c *gin.Context) string {
	if c == nil || c.Request == nil || forwardedForPlatform.Load() || ClientIP(c) != RemoteIP(c) {
		return ""
	}

	return strings.Join(c.Request.Header.Values(XForwardedFor), ", ")
}
