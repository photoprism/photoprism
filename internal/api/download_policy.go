package api

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
)

// downloadRefused reports whether the download settings refuse the session the download of an original file.
// Public mode, a request authorized by its header, and sessions that may export pictures are exempt.
func downloadRefused(c *gin.Context, sess *entity.Session) bool {
	conf := get.Config()

	if conf.Settings().DownloadEnabled() {
		return false
	} else if conf.Public() || headerAuthorizedDownload(c) {
		return false
	}

	return !exportEligible(sess)
}

// exportEligible reports whether the session may export pictures, deciding the Export setting and the scope as the
// client config does and the role on the session, which includes the client role. A token without a session is not.
func exportEligible(sess *entity.Session) bool {
	if sess == nil || !get.Config().Settings().Features.Export {
		return false
	} else if !sess.GrantsAll(acl.ResourcePhotos, acl.ExportPermissions) {
		return false
	}

	return acl.ScopePermitsExport(sess.Scope())
}

// DownloadLimitExceeded reports whether the client network is over the download rate limit and, if so,
// refuses the request with 429 and a Retry-After header. Each call takes one token from limiter.Download.
func DownloadLimitExceeded(c *gin.Context) bool {
	if clientIp := ClientIP(c); !limiter.Download.Allow(clientIp) {
		event.RateLimitExceeded(clientIp, "download limit")
		limiter.AbortRetryJSON(c, limiter.Download, 1)
		return true
	}

	return false
}
