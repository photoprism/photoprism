package api

import (
	"net/http"

	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// UpdateUserPassword changes the password of the specified user.
//
//	@Summary	change a user's password
//	@Id			UpdateUserPassword
//	@Tags		Users, Authentication
//	@Accept		json
//	@Produce	json
//	@Param		uid						path		string				true	"user uid"
//	@Param		request					body		form.ChangePassword	true	"old and new password"
//	@Success	200						{object}	i18n.Response
//	@Failure	400,401,403,404,413,429	{object}	i18n.Response
//	@Router		/api/v1/users/{uid}/password [put]
func UpdateUserPassword(router *gin.RouterGroup) {
	router.PUT("/users/:uid/password", func(c *gin.Context) {
		conf := get.Config()

		// Password changes require authentication and enabled settings.
		if conf.Public() || conf.DisableSettings() {
			Abort(c, http.StatusForbidden, i18n.ErrPublic)
			return
		}

		// Get session.
		s := Auth(c, acl.ResourcePassword, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		// Get client IP address.
		clientIp := ClientIP(c)

		// Check request rate limit.
		r := limiter.Login.Request(clientIp)

		if r.Reject() {
			event.RateLimitExceeded(clientIp, "password")
			limiter.AbortJSON(c)
			return
		}

		// Check whether the session has an account and may manage all user accounts.
		isAdmin := s.HasUser() && s.GrantsAll(acl.ResourceUsers, acl.ManageAllPermissions)
		isSuperAdmin := isAdmin && s.GetUser().IsSuperAdmin()
		uid := clean.UID(c.Param("uid"))

		var u *entity.User

		// Non-admin users may only change their own password.
		if !isAdmin && s.GetUser().UserUID != uid {
			AbortForbidden(c)
			return
		} else if s.GetUser().UserUID == uid {
			u = s.GetUser()
			isAdmin = false
			isSuperAdmin = false
		} else if u = entity.FindUserByUID(uid); u == nil {
			Abort(c, http.StatusNotFound, i18n.ErrUserNotFound)
			return
		}

		f := form.ChangePassword{}

		// Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxAuthRequestBytes)

		if err := c.BindJSON(&f); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrInvalidPassword)
				return
			}

			AbortWithDetails(c, http.StatusBadRequest, i18n.ErrInvalidPassword, err)
			return
		}

		// Check password and abort if invalid.
		if isSuperAdmin && f.OldPassword == "" {
			// Ignore if a super admin performs the change for another account.
		} else if u.InvalidPassword(f.OldPassword) {
			event.SessionWarn(event.SessionEvent{ClientIP: clientIp, RefID: s.RefID, UserName: u.Username(),
				Action: event.SessionConfirmPassword, Outcome: authn.ErrInvalidPassword.Error(), Record: confirmRecord(c, s, u, http.StatusBadRequest)})
			Abort(c, http.StatusBadRequest, i18n.ErrInvalidPassword)
			return
		}

		// Return the reserved request rate limit tokens after successful authentication.
		r.Success()

		// Validate the new password before other sessions are revoked.
		if err := entity.ValidatePasswordLength(f.NewPassword); err != nil {
			AbortWithDetails(c, http.StatusBadRequest, i18n.ErrInvalidPassword, err)
			return
		}

		account := activity.TrackAccount(ActivityActor(c, s), u)
		defer func() { account.Record(c.Writer.Status()) }()

		// Revoke other login sessions, but not app passwords or client access tokens, before the tokens
		// are regenerated, so they do not receive the new preview token.
		event.AuditInfo([]string{ClientIP(c), "session %s", "users", "%s", "revoked %s"}, s.RefID, clean.LogQuote(u.UserName),
			english.Plural(u.RevokeDerivedSessions([]string{s.ID}), "session", "sessions"))

		// Set new password.
		if err := u.SetPassword(f.NewPassword); err != nil {
			Error(c, http.StatusBadRequest, err, i18n.ErrInvalidPassword)
			return
		}

		// Revoke sessions that were signed in while the password was changed.
		if n := u.RevokeDerivedSessions([]string{s.ID}); n > 0 {
			event.AuditInfo([]string{ClientIP(c), "session %s", "users", "%s", "revoked %s"}, s.RefID, clean.LogQuote(u.UserName),
				english.Plural(n, "session", "sessions"))
		}

		// Update tokens if user matches with session.
		if s.GetUser().UserUID == u.GetUID() {
			s.SetPreviewToken(u.PreviewToken)
		}

		// Log event.
		event.AuditInfo([]string{ClientIP(c), "session %s", "users", "%s", "password", "changed"}, s.RefID, clean.LogQuote(u.UserName))

		AddTokenHeaders(c, s)
		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgPasswordChanged))
	})
}
