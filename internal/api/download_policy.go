package api

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

// downloadRefused reports whether the download settings refuse the session the download of an original file.
// Public mode, a request authorized by its header, and sessions that may export pictures are exempt.
func downloadRefused(c *gin.Context, sess *entity.Session) bool {
	conf := get.Config()

	if s := conf.Settings(); s.Features.Download && !s.Download.Disabled {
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
	} else if !sess.Grants(acl.ResourcePhotos, acl.AccessAll) || !sess.Grants(acl.ResourcePhotos, acl.ActionDownload) {
		return false
	}

	return sess.NoScope() || acl.ScopeAttr(sess.Scope()).Contains(acl.ResourcePhotos.String())
}
