package api

import (
	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// userEmailChangeAllowed checks if the session may change account email addresses: only in an update that may change
// admin-level fields (byAdmin), and for the cluster service principal, a session without an account that manages
// all accounts, or an account session granted to manage user accounts, or to update them for a super admin.
func userEmailChangeAllowed(s *entity.Session, isClusterJWT, byAdmin bool) bool {
	switch {
	case s == nil || !byAdmin:
		return false
	case isClusterJWT:
		return true
	case s.NoUser():
		return s.GrantsAll(acl.ResourceUsers, acl.ManageAllPermissions)
	case s.GetUser().IsSuperAdmin():
		return s.GrantsAny(acl.ResourceUsers, acl.Permissions{acl.ActionManage, acl.ActionUpdate})
	default:
		return s.GrantsAny(acl.ResourceUsers, acl.Permissions{acl.ActionManage, acl.ActionManageOwn})
	}
}

// AuditSharedEmail adds an audit log entry if other accounts hold the email address of the account:
// a warning for a new account or an address verified there, and an info entry otherwise.
func AuditSharedEmail(c *gin.Context, s *entity.Session, m *entity.User, created bool) {
	if s == nil || m == nil {
		return
	}

	count, verified := m.ReportSharedEmail()

	if count == 0 {
		return
	}

	holders := english.Plural(count, "other account", "other accounts")

	switch {
	case verified:
		event.AuditWarn([]string{ClientIP(c), "session %s", "user", "%s", "email is also verified for %s"}, s.RefID, clean.LogQuote(m.UserName), holders)
	case created:
		event.AuditWarn([]string{ClientIP(c), "session %s", "user", "%s", "email is also assigned to %s"}, s.RefID, clean.LogQuote(m.UserName), holders)
	default:
		event.AuditInfo([]string{ClientIP(c), "session %s", "user", "%s", "email is also assigned to %s"}, s.RefID, clean.LogQuote(m.UserName), holders)
	}
}
