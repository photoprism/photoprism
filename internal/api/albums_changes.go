package api

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// albumChangesAllowed reports whether the session may add pictures to albums or remove them from albums, which
// requires a user account, and permission and scope to create or upload to albums.
func albumChangesAllowed(s *entity.Session) bool {
	perms := acl.Permissions{acl.ActionCreate, acl.ActionUpload}

	return s != nil && s.GetUser().IsRegistered() && s.GrantsAny(acl.ResourceAlbums, perms) && s.ValidateScope(acl.ResourceAlbums, perms)
}

// auditAlbumChangesSkipped logs that the album changes requested with an action were skipped.
func auditAlbumChangesSkipped(c *gin.Context, s *entity.Session, action string) {
	event.AuditWarn([]string{ClientIP(c), "session %s", "%s", "change albums", status.Denied}, s.RefID, action)
}
