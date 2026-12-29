package api

import (
	"net/http"

	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// UserAccessEndedHandler is called after UpdateUser saved an account that could sign in before and cannot now.
var UserAccessEndedHandler func(c *gin.Context, m *entity.User)

// UserAccessRestoredHandler is called after UpdateUser saved an account that could not sign in before and can now.
var UserAccessRestoredHandler func(c *gin.Context, m *entity.User)

// UserRoleChangeAllowed reports whether UpdateUser may give an account a non-empty role; when nil, every role is allowed.
var UserRoleChangeAllowed func(role acl.Role) bool

// UpdateUser updates profile information for the specified user.
//
//	@Summary	update user profile information
//	@Id			UpdateUser
//	@Tags		Users
//	@Accept		json
//	@Produce	json
//	@Param		uid							path		string		true	"user uid"
//	@Param		user						body		form.User	true	"properties to be updated"
//	@Success	200							{object}	entity.User
//	@Failure	400,401,403,404,409,413,429	{object}	i18n.Response
//	@Router		/api/v1/users/{uid} [put]
func UpdateUser(router *gin.RouterGroup) {
	router.PUT("/users/:uid", func(c *gin.Context) {
		conf := get.Config()

		if conf.Public() || conf.DisableSettings() {
			AbortForbidden(c)
			return
		}

		// Require permission to manage or update user accounts.
		s := AuthAny(c, acl.ResourceUsers, acl.Permissions{acl.ActionManage, acl.ActionUpdate, acl.ActionUpdateOwn})

		if s.Abort(c) {
			return
		}

		// A verified Portal cluster JWT (GrantJwtBearer) with users-manage scope is
		// a trusted service principal — the Portal syncing cluster user state — with
		// no end-user identity, so authorize it for user management like an admin
		// instead of applying the per-user owner check below (which a user-less
		// service token can never satisfy).
		isClusterJWT := s.GrantType == authn.GrantJwtBearer.String() && s.ValidateScope(acl.ResourceUsers, acl.Permissions{acl.ActionManage})

		// Check whether the session may manage all user accounts.
		isAdmin := isClusterJWT || s.GrantsAll(acl.ResourceUsers, acl.ManageAllPermissions)
		uid := clean.UID(c.Param("uid"))

		// Client sessions need permission to manage user accounts, and sessions that do not manage all accounts
		// may only update their own.
		if (s.IsClient() && !isClusterJWT && s.DeniesAll(acl.ResourceUsers, acl.Permissions{acl.ActionManage, acl.ActionManageOwn})) || (!isAdmin && s.GetUser().UserUID != uid) {
			event.AuditErr([]string{ClientIP(c), "session %s", "users", clean.Log(uid), "update", status.Denied}, s.RefID)
			AbortForbidden(c)
			return
		}

		// Find user.
		m := entity.FindUserByUID(uid)

		if m == nil {
			Abort(c, http.StatusNotFound, i18n.ErrUserNotFound)
			return
		}

		// System accounts (Unknown id=-1, Visitor id=-2) must not be modified.
		if m.ID < 0 {
			event.AuditErr([]string{ClientIP(c), "session %s", "users", clean.Log(uid), "update", status.Denied}, s.RefID)
			AbortForbidden(c)
			return
		}

		// Initialize form with model values.
		f, err := m.Form()

		if err != nil {
			log.Errorf("user: %s (init form)", clean.Error(err))
			AbortSaveFailed(c)
			return
		}

		// Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxMutationRequestBytes)

		if err = c.BindJSON(&f); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		privilegeLevelChange := isAdmin && m.PrivilegeLevelChange(f)
		couldLogIn := m.CanLogIn()

		// Check if the user account quota has been exceeded.
		if f.UserRole != "" && m.UserRole != f.UserRole && !conf.UsersQuotaReached(acl.ParseRole(m.UserRole)) && conf.UsersQuotaReached(acl.ParseRole(f.UserRole)) {
			event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "update", authn.ErrUsersQuotaExceeded.Error()}, s.RefID, clean.LogQuote(m.UserName))
			AbortQuotaExceeded(c)
			return
		}

		// Get user from session.
		u := s.GetUser()

		// Prevent users from changing their own account role, disabling their
		// own super admin status, or revoking their own web login — any of
		// which could lock an operator out of the admin UI (e.g. a super admin
		// demoting themselves). Other own-profile fields remain editable.
		if u != nil && u.UserUID == m.UserUID {
			switch {
			case f.UserRole != "" && clean.Role(f.UserRole) != clean.Role(m.UserRole):
				event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "update own role", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
				AbortForbidden(c)
				return
			case m.SuperAdmin && !f.SuperAdmin:
				event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "disable own super admin status", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
				AbortForbidden(c)
				return
			case m.CanLogin && !f.CanLogin:
				event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "disable own web login", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
				AbortForbidden(c)
				return
			}
		}

		// Prevent a non-super-admin from demoting a super admin, revoking their super
		// admin status, or disabling their web login, so a lower-privilege admin cannot
		// lock the local operator out. The cluster JWT service principal is exempt.
		if m.SuperAdmin && !isClusterJWT && !u.IsSuperAdmin() {
			switch {
			case f.UserRole != "" && clean.Role(f.UserRole) != clean.Role(m.UserRole):
				event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "demote super admin role", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
				AbortForbidden(c)
				return
			case !f.SuperAdmin:
				event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "disable super admin status", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
				AbortForbidden(c)
				return
			case m.CanLogin && !f.CanLogin:
				event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "disable super admin web login", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
				AbortForbidden(c)
				return
			}
		}

		// Refuse a role the edition does not offer in its current state.
		if allowed := UserRoleChangeAllowed; allowed != nil && f.UserRole != "" && clean.Role(f.UserRole) != clean.Role(m.UserRole) && !allowed(acl.ParseRole(f.UserRole)) {
			event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "change role", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
			AbortFeatureDisabled(c)
			return
		}

		// Only a super admin or the Portal restores a deleted super admin.
		if f.DeletedAt == nil && m.IsDeleted() && abortSuperAdminRestore(c, s, m) {
			return
		}

		previousEmail, wasDeleted := m.UserEmail, m.IsDeleted()

		// Admin-level fields require a session that manages all accounts without an account of its own, or an admin
		// account and a session granted to update accounts. Super-admin-level fields also require a super admin account
		// or the cluster JWT, which u.IsSuperAdmin() cannot reflect.
		byAdmin := userUpdateByAdmin(s, isClusterJWT, isAdmin)

		// Only sessions that may manage user accounts can change email addresses; a refused change is logged and never
		// saved.
		if !userEmailChangeAllowed(s, isClusterJWT, byAdmin) {
			if email := f.Email(); email != "" && !m.HasEmail(email) {
				event.AuditWarn([]string{ClientIP(c), "session %s", "users", "%s", "change email", status.Denied}, s.RefID, clean.LogQuote(m.UserName))
			}

			f.UserEmail = ""
		}

		// The changes are recorded even if an error is returned after some of them were saved.
		account := activity.TrackAccount(ActivityActor(c, s), m)
		defer func() { account.Record(c.Writer.Status()) }()

		// Persist form values.
		if err = m.SaveForm(f, u, byAdmin, isClusterJWT); err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", "users", "%s", "update", status.Error(err)}, s.RefID, clean.LogQuote(m.UserName))
			AbortSaveFailed(c)
			return
		}

		// Nothing below changes the account, so changes that others make meanwhile are not compared.
		account.Record(http.StatusOK)
		account = nil

		// Log event.
		event.AuditInfo([]string{ClientIP(c), "session %s", "users", "%s", "updated"}, s.RefID, clean.LogQuote(m.UserName))

		if restored := wasDeleted && !m.IsDeleted(); restored || m.UserEmail != previousEmail {
			AuditSharedEmail(c, s, m, restored)
		}

		// Revoke other user sessions after a privilege level change,
		// except for app passwords and client access tokens.
		if privilegeLevelChange {
			revoked := m.RevokeDerivedSessions([]string{s.ID})
			event.AuditInfo([]string{ClientIP(c), "session %s", "users", "%s", "revoked %s"}, s.RefID, clean.LogQuote(m.UserName),
				english.Plural(revoked, "session", "sessions"))
		}

		// Notify the handlers, if any, when the account can no longer sign in, or can sign in again.
		if canLogIn := m.CanLogIn(); couldLogIn && !canLogIn {
			if handler := UserAccessEndedHandler; handler != nil {
				handler(c, m)
			}
		} else if !couldLogIn && canLogIn {
			if handler := UserAccessRestoredHandler; handler != nil {
				handler(c, m)
			}
		}

		// Refresh role-dependent usage and client configuration after an admin update.
		if isAdmin && f.UserRole != "" {
			config.FlushUsageCache()
			UpdateClientConfig()
		}

		// Find and return the updated user record.
		m = entity.FindUserByUID(uid)

		if m == nil {
			AbortEntityNotFound(c)
			return
		}

		c.JSON(http.StatusOK, m)
	})
}

// userUpdateByAdmin checks if a user update may change admin-level fields: the cluster service principal, a session
// without an account that manages all accounts, or an admin account with a session granted to manage or update accounts.
func userUpdateByAdmin(s *entity.Session, isClusterJWT, isAdmin bool) bool {
	switch {
	case s == nil:
		return false
	case isClusterJWT:
		return true
	case isAdmin && s.NoUser():
		return true
	default:
		return s.GetUser().IsAdmin() && s.GrantsAny(acl.ResourceUsers, acl.Permissions{acl.ActionManage, acl.ActionUpdate})
	}
}
