package api

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// AbortUserDelete answers 403 and returns true if the session may not delete the account: no session deletes the
// account it belongs to, and only a super admin or the Portal's cluster JWT deletes a super admin.
func AbortUserDelete(c *gin.Context, s *entity.Session, m *entity.User) bool {
	if m == nil {
		return false
	} else if s == nil {
		AbortForbidden(c)
		return true
	}

	switch {
	case m.UserUID != "" && s.GetUser().UserUID == m.UserUID:
		event.AuditErr([]string{ClientIP(c), "session %s", "user", "%s", "delete own account", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
	case m.SuperAdmin && !AuthorizeSuperAdmin(s):
		event.AuditErr([]string{ClientIP(c), "session %s", "user", "%s", "delete super admin", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
	default:
		return false
	}

	AbortForbidden(c)

	return true
}
