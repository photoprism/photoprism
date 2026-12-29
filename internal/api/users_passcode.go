package api

import (
	"errors"
	"net/http"
	"strings"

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
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// CreateUserPasscode sets up a new two-factor authentication passcode for a user.
//
//	@Summary	create a new 2FA passcode for a user
//	@Id			CreateUserPasscode
//	@Tags		Users
//	@Accept		json
//	@Produce	json
//	@Param		uid					path		string			true	"user uid"
//	@Param		request				body		form.Passcode	true	"passcode setup (password required)"
//	@Success	201					{object}	entity.Passcode
//	@Failure	400,401,403,413,429	{object}	i18n.Response
//	@Router		/api/v1/users/{uid}/passcode [post]
func CreateUserPasscode(router *gin.RouterGroup) {
	router.POST("/users/:uid/passcode", func(c *gin.Context) {
		// Check authentication and authorization.
		s, user, frm, authErr := checkUserPasscodeAuth(c, acl.ActionCreate)

		if authErr != nil {
			return
		}

		// Get client IP address for logs and rate limiting checks.
		clientIp := ClientIP(c)

		// Check request rate limit.
		r := limiter.Login.Request(clientIp)

		if r.Reject() {
			event.RateLimitExceeded(clientIp, "passcode")
			limiter.AbortJSON(c)
			return
		}

		// Check user password and abort if invalid.
		if !confirmUserPasscodePassword(c, s, user, frm.Password, authn.ErrPasscodeGenerateFailed) {
			return
		}

		// Return the reserved request rate limit tokens after successful authentication.
		r.Success()

		// Get config.
		conf := get.Config()

		account := activity.TrackAccount(ActivityActor(c, s), user)
		defer func() { account.Record(c.Writer.Status()) }()

		// Generate and save new passcode key.
		var passcode *entity.Passcode
		if key, err := rnd.AuthKey(conf.AppName(), user.UserName); err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.ErrPasscodeGenerateFailed.Error(), clean.Error(err)}, s.RefID, clean.LogQuote(user.UserName))
			Abort(c, http.StatusInternalServerError, i18n.ErrUnexpected)
			return
		} else if passcode, err = entity.NewPasscode(user.GetUID(), key.String(), rnd.RecoveryCode()); err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.ErrPasscodeCreateFailed.Error(), clean.Error(err)}, s.RefID, clean.LogQuote(user.UserName))
			Abort(c, http.StatusInternalServerError, i18n.ErrUnexpected)
			return
		} else if err = passcode.Save(); err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.ErrPasscodeSaveFailed.Error(), clean.Error(err)}, s.RefID, clean.LogQuote(user.UserName))
			Abort(c, http.StatusConflict, i18n.ErrSaveFailed)
			return
		}

		event.AuditInfo([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.Passcode, status.Created}, s.RefID, clean.LogQuote(user.UserName))

		header.SetLocation(c)
		c.JSON(http.StatusCreated, passcode)
	})
}

// ConfirmUserPasscode verifies a newly created passcode so that it can be activated.
//
//	@Summary	verify a new 2FA passcode
//	@Id			ConfirmUserPasscode
//	@Tags		Users
//	@Accept		json
//	@Produce	json
//	@Param		uid					path		string			true	"user uid"
//	@Param		request				body		form.Passcode	true	"verification code"
//	@Success	200					{object}	entity.Passcode
//	@Failure	400,401,403,413,429	{object}	i18n.Response
//	@Router		/api/v1/users/{uid}/passcode/confirm [post]
func ConfirmUserPasscode(router *gin.RouterGroup) {
	router.POST("/users/:uid/passcode/confirm", func(c *gin.Context) {
		// Check authentication and authorization.
		s, user, frm, authErr := checkUserPasscodeAuth(c, acl.ActionUpdate)

		if authErr != nil {
			return
		}

		// Check request rate limit.
		r := limiter.Login.RequestN(ClientIP(c), 3)

		if r.Reject() {
			event.RateLimitExceeded(ClientIP(c), "passcode")
			limiter.AbortJSON(c)
			return
		}

		// A recovery code disables two-factor authentication.
		account := activity.TrackAccount(ActivityActor(c, s), user)
		defer func() { account.Record(c.Writer.Status()) }()

		// Verify passcode.
		valid, passcode, err := user.VerifyPasscode(frm.Passcode())

		if err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.ErrPasscodeVerificationFailed.Error(), clean.Error(err)}, s.RefID, clean.LogQuote(user.UserName))
			Abort(c, http.StatusForbidden, i18n.ErrInvalidPasscode)
			return
		} else if !valid {
			event.AuditWarn([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.ErrInvalidPasscode.Error()}, s.RefID, clean.LogQuote(user.UserName))
			Abort(c, http.StatusForbidden, i18n.ErrInvalidPasscode)
			return
		}

		// Return the reserved request rate limit tokens after successful authentication.
		r.Success()

		event.AuditInfo([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.Passcode, status.Verified}, s.RefID, clean.LogQuote(user.UserName))

		// Clear session cache.
		s.ClearCache()

		c.JSON(http.StatusOK, passcode)
	})
}

// ActivateUserPasscode activates 2FA after a passcode has been created and verified.
//
//	@Summary	activate 2FA with a verified passcode
//	@Id			ActivateUserPasscode
//	@Tags		Users
//	@Produce	json
//	@Param		uid					path		string	true	"user uid"
//	@Success	200					{object}	entity.Passcode
//	@Failure	401,403,404,413,429	{object}	i18n.Response
//	@Router		/api/v1/users/{uid}/passcode/activate [post]
func ActivateUserPasscode(router *gin.RouterGroup) {
	router.POST("/users/:uid/passcode/activate", func(c *gin.Context) {
		// Check authentication and authorization.
		s, user, _, authErr := checkUserPasscodeAuth(c, acl.ActionUpdate)

		if authErr != nil {
			return
		}

		account := activity.TrackAccount(ActivityActor(c, s), user)
		defer func() { account.Record(c.Writer.Status()) }()

		// Activate new passcode.
		passcode, err := user.ActivatePasscode()

		if err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.ErrPasscodeActivationFailed.Error(), clean.Error(err)}, s.RefID, clean.LogQuote(user.UserName))
			Abort(c, http.StatusForbidden, i18n.ErrSaveFailed)
			return
		}

		// Log event.
		event.AuditInfo([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.Passcode, status.Activated}, s.RefID, clean.LogQuote(user.UserName))

		// Revoke other user sessions after a privilege level change,
		// except for app passwords and client access tokens.
		event.AuditInfo([]string{ClientIP(c), "session %s", authn.Users, "%s", "revoked %s"}, s.RefID, clean.LogQuote(user.UserName),
			english.Plural(user.RevokeDerivedSessions([]string{s.ID}), authn.Session, authn.Sessions))

		// Clear session cache.
		s.ClearCache()

		c.JSON(http.StatusOK, passcode)
	})
}

// DeactivateUserPasscode removes a passcode key to disable two-factor authentication.
//
//	@Summary	deactivate 2FA and remove the passcode
//	@Id			DeactivateUserPasscode
//	@Tags		Users
//	@Accept		json
//	@Produce	json
//	@Param		uid						path		string			true	"user uid"
//	@Param		request					body		form.Passcode	true	"password for confirmation"
//	@Success	200						{object}	i18n.Response
//	@Failure	400,401,403,404,413,429	{object}	i18n.Response
//	@Router		/api/v1/users/{uid}/passcode/deactivate [post]
func DeactivateUserPasscode(router *gin.RouterGroup) {
	router.POST("/users/:uid/passcode/deactivate", func(c *gin.Context) {
		// Check authentication and authorization.
		s, user, frm, authErr := checkUserPasscodeAuth(c, acl.ActionDelete)

		if authErr != nil {
			return
		}

		// Get client IP address for logs and rate limiting checks.
		clientIp := ClientIP(c)

		// Check request rate limit.
		r := limiter.Login.Request(clientIp)

		if r.Reject() {
			event.RateLimitExceeded(clientIp, "passcode")
			limiter.AbortJSON(c)
			return
		}

		// Check user password and abort if invalid.
		if !confirmUserPasscodePassword(c, s, user, frm.Password, authn.ErrPasscodeDeactivationFailed) {
			return
		}

		// Return the reserved request rate limit tokens after successful authentication.
		r.Success()

		account := activity.TrackAccount(ActivityActor(c, s), user)
		defer func() { account.Record(c.Writer.Status()) }()

		// Delete passcode.
		if _, err := user.DeactivatePasscode(); err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.ErrPasscodeDeactivationFailed.Error(), clean.Error(err)}, s.RefID, clean.LogQuote(user.UserName))
			Abort(c, http.StatusNotFound, i18n.ErrNotFound)
			return
		}

		event.AuditInfo([]string{ClientIP(c), "session %s", authn.Users, "%s", authn.Passcode, status.Deactivated}, s.RefID, clean.LogQuote(user.UserName))

		// Clear session cache.
		s.ClearCache()

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgSettingsSaved))
	})
}

// checkUserPasscodeAuth checks authentication and authorization for the passcode endpoints.
func checkUserPasscodeAuth(c *gin.Context, action acl.Permission) (*entity.Session, *entity.User, *form.Passcode, error) {
	conf := get.Config()

	// Prevent API response caching.
	c.Header(header.CacheControl, header.CacheControlNoStore)

	// Passcode changes require authentication and enabled settings.
	if conf.Public() || conf.DisableSettings() {
		Abort(c, http.StatusForbidden, i18n.ErrPublic)
		return nil, nil, nil, authn.ErrPasscodeNotSupported
	}

	// Enforce the failed authentication rate limit.
	if limiter.Login.Reject(ClientIP(c)) {
		event.RateLimitExceeded(ClientIP(c), "passcode")
		limiter.AbortJSON(c)
		return nil, nil, nil, authn.ErrRateLimitExceeded
	}

	// Get session.
	s := Auth(c, acl.ResourcePasscode, action)

	if s.Abort(c) {
		return s, nil, nil, authn.ErrUnauthorized
	}

	// Normalize the target user UID.
	uid := clean.UID(c.Param("uid"))

	// Get user from session.
	user := s.GetUser()

	// Users may only manage passcodes for their own account.
	if user.UserUID != uid || !user.CanLogIn() {
		AbortForbidden(c)
		return s, nil, nil, authn.ErrUnauthorized
	}

	// Check if the user's authentication provider supports 2FA passcodes.
	if !user.Provider().SupportsPasscodeAuthentication() {
		Abort(c, http.StatusForbidden, i18n.ErrUnsupported)
		return s, nil, nil, authn.ErrPasscodeNotSupported
	}

	frm := &form.Passcode{}

	// Validate request form values.
	LimitRequestBodyBytes(c, MaxAuthRequestBytes)

	if err := c.BindJSON(frm); err != nil {
		if IsRequestBodyTooLarge(err) {
			AbortRequestTooLarge(c, i18n.ErrInvalidPassword)
			return s, nil, nil, authn.ErrInvalidRequest
		}

		AbortWithDetails(c, http.StatusBadRequest, i18n.ErrInvalidPassword, err)
		return s, nil, nil, authn.ErrInvalidRequest
	} else if authn.KeyTOTP.NotEqual(frm.Type) {
		Abort(c, http.StatusBadRequest, i18n.ErrUnsupportedType)
		return s, nil, nil, authn.ErrInvalidPasscodeType
	}

	return s, user, frm, nil
}

// confirmUserPasscodePassword checks the password of the account before its passcode changes, and logs and answers
// a refusal: a wrong password as a failed confirmation, any other error with failed. It reports whether to proceed.
func confirmUserPasscodePassword(c *gin.Context, s *entity.Session, user *entity.User, password string, failed error) bool {
	code, msg, err := checkUserPasscodePassword(c, user, password)

	switch {
	case err == nil:
		return true
	case errors.Is(err, authn.ErrInvalidPassword) || errors.Is(err, authn.ErrInvalidCredentials):
		event.SessionWarn(event.SessionEvent{ClientIP: ClientIP(c), RefID: s.RefID, UserName: user.UserName,
			Action: event.SessionConfirmPassword, Outcome: status.Error(err), Record: confirmRecord(c, s, user, code)})
	default:
		event.AuditErr([]string{ClientIP(c), "session %s", authn.Users, "%s", "%s", strings.ToLower(clean.Error(err))}, s.RefID, clean.LogQuote(user.UserName), failed.Error())
	}

	Abort(c, code, msg)

	return false
}

// checkUserPasscodePassword checks if the specified password is valid.
func checkUserPasscodePassword(c *gin.Context, user *entity.User, password string) (code int, msg i18n.Message, err error) {
	// Set result defaults.
	code = http.StatusForbidden
	msg = i18n.ErrInvalidPassword

	if user == nil {
		return code, msg, authn.ErrUserRequired
	} else if c == nil {
		return code, msg, authn.ErrContextRequired
	}

	username := user.Username()

	if username == "" {
		return code, msg, authn.ErrUsernameRequired
	}

	switch user.Provider() {
	// Check local account password.
	case authn.ProviderLocal:
		if user.InvalidPassword(password) {
			return code, msg, authn.ErrInvalidPassword
		}
	// Use generic authentication check.
	default:
		// Create user login form.
		f := form.Login{
			Username: username,
			Password: password,
		}

		// Check whether user login credentials are valid.
		authUser, provider, method, authErr := entity.Auth(f, nil, c)

		// A passcode-required result counts as verified only for the session user's own account.
		passcodeRequired := method == authn.Method2FA && errors.Is(authErr, authn.ErrPasscodeRequired)

		switch {
		case authErr != nil && !passcodeRequired && errors.Is(authErr, authn.ErrInvalidCredentials):
			// Report the generic refusal of a sign-in check, also when wrapped, which covers an unreachable directory too.
			return code, msg, authn.ErrInvalidCredentials
		case authErr != nil && !passcodeRequired:
			// Abort if authentication has failed otherwise.
			return code, msg, authErr
		case authUser == nil:
			// Abort if account was not found.
			return code, msg, authn.ErrAccountNotFound
		case !authUser.Equal(user):
			// Abort if user accounts do not match.
			return code, msg, authn.ErrUserDoesNotMatch
		case passcodeRequired:
			return http.StatusOK, i18n.MsgVerified, nil
		case !provider.SupportsPasscodeAuthentication() || method != authn.MethodDefault:
			// Abort if e.g. an app password was provided.
			return code, msg, authn.ErrInvalidCredentials
		default:
			return http.StatusOK, i18n.MsgVerified, nil
		}
	}

	return http.StatusOK, i18n.MsgVerified, nil
}
