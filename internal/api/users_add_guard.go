package api

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// AbortUserRestore answers 403 and returns true if the session may not restore the deleted account with the form
// values: unless it acts as a super admin or the Portal's cluster JWT, a restore keeps the stored credentials.
func AbortUserRestore(c *gin.Context, s *entity.Session, m *entity.User, frm form.User) bool {
	if m == nil || AuthorizeSuperAdmin(s) || !m.RestoreChangesCredentials(frm) {
		return false
	} else if s == nil {
		AbortForbidden(c)
		return true
	}

	event.AuditErr([]string{ClientIP(c), "session %s", "user", "%s", "restore with other credentials", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
	AbortForbidden(c)

	return true
}
