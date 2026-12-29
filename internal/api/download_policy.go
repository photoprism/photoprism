package api

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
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

// attachmentDenied reports whether the role of the session's account, or else of its client, includes the download
// permission for none of the resources. Without a session, the token decides, and for a cluster JWT session its scope,
// as in Auth.
func attachmentDenied(sess *entity.Session, resources acl.Resources) bool {
	if sess == nil || sess.GrantType == authn.GrantJwtBearer.String() {
		return false
	}

	role := sess.GetUserRole()

	if sess.NoUser() && sess.IsClient() {
		role = sess.GetClientRole()
	}

	for i := range resources {
		if acl.Rules.Allow(resources[i], role, acl.ActionDownload) {
			return false
		}
	}

	return true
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
	return downloadLimitExceeded(c, limiter.Download, 1)
}

// ArchiveLimitExceeded reports whether the client network is over the download rate limit for creating an
// archive, which takes limiter.ArchiveTokens tokens, and refuses the request like DownloadLimitExceeded.
func ArchiveLimitExceeded(c *gin.Context) bool {
	l := limiter.Download
	return downloadLimitExceeded(c, l, limiter.ArchiveTokens(l))
}

// downloadLimitExceeded takes n tokens from the download limit l and refuses the request with 429 if they are not left.
func downloadLimitExceeded(c *gin.Context, l *limiter.Limit, n int) bool {
	if clientIp := ClientIP(c); !l.AllowN(clientIp, n) {
		// Name where the browser says the request comes from, e.g. another site.
		if site := header.FetchSiteValue(c.Request); site != "" {
			event.RateLimitExceeded(clientIp, "download limit", site)
		} else {
			event.RateLimitExceeded(clientIp, "download limit")
		}

		limiter.AbortRetryJSON(c, l, n)
		return true
	}

	return false
}
