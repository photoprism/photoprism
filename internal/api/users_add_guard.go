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
// values: unless it acts as a super admin or the Portal's cluster JWT, it restores no super admin and keeps the
// stored credentials.
func AbortUserRestore(c *gin.Context, s *entity.Session, m *entity.User, frm form.User) bool {
	if m == nil || AuthorizeSuperAdmin(s) {
		return false
	} else if s == nil {
		AbortForbidden(c)
		return true
	}

	switch {
	case m.SuperAdmin:
		return abortSuperAdminRestore(c, s, m)
	case m.RestoreChangesCredentials(frm):
		event.AuditErr([]string{ClientIP(c), "session %s", "user", "%s", "restore with other credentials", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
		AbortForbidden(c)
		return true
	}

	return false
}

// abortSuperAdminRestore answers 403 and returns true if the session restores the deleted super admin m without
// acting as a super admin or the Portal's cluster JWT.
func abortSuperAdminRestore(c *gin.Context, s *entity.Session, m *entity.User) bool {
	if m == nil || !m.SuperAdmin || AuthorizeSuperAdmin(s) {
		return false
	} else if s == nil {
		AbortForbidden(c)
		return true
	}

	event.AuditErr([]string{ClientIP(c), "session %s", "user", "%s", "restore super admin", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
	AbortForbidden(c)

	return true
}
