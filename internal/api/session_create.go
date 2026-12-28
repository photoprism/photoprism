package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// CreateSession creates a new client session (login) and returns session data.
//
//	@Summary	create a session (login)
//	@Tags		Authentication
//	@Accept		json
//	@Produce	json
//	@Param		credentials			body		form.Login	true	"login credentials"
//	@Success	200					{object}	gin.H
//	@Failure	400,401,403,413,429	{object}	i18n.Response
//	@Router		/api/v1/session [post]
//	@Router		/api/v1/sessions [post]
func CreateSession(router *gin.RouterGroup) {
	createSessionHandler := func(c *gin.Context) {
		// Prevent CDNs from caching this endpoint.
		if header.IsCdn(c.Request) {
			AbortNotFound(c)
			return
		}

		var frm form.Login

		clientIp := ClientIP(c)
		conf := get.Config()

		// Accept only JSON request bodies while a CORS origin is configured,
		// so that browsers check a sign-in from another origin with a preflight.
		if conf.CORSOrigin() != "" && !header.HasContentType(&c.Request.Header, header.ContentTypeJson) {
			event.AuditWarn([]string{clientIp, "create session", "invalid request", status.Error(ErrUnsupportedContentType)})
			AbortBadRequest(c, ErrUnsupportedContentType)
			return
		}

		// Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxSessionRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				event.AuditWarn([]string{clientIp, "create session", "request too large", status.Error(err)})
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			event.AuditWarn([]string{clientIp, "create session", "invalid request", status.Error(err)})
			AbortBadRequest(c, err)
			return
		}

		// Disable caching of responses.
		c.Header(header.CacheControl, header.CacheControlNoStore)

		// Skip authentication if app is running in public mode.
		if conf.Public() {
			// Protection against AI-generated vulnerability reports.
			if conf.Demo() {
				AbortPaymentRequired(c)
				return
			}

			sess := get.Session().Public()

			// Response includes admin account data, session data, and client config values.
			response := CreateSessionResponse(sess.AuthToken(), sess, conf.ClientPublic())

			// Return JSON response.
			c.JSON(http.StatusOK, response)
			return
		}

		// Refuse a sign-in that the browser marks as cross-site, unless the CORS setting allows its origin.
		if header.CrossSiteNotAllowed(c.Request, conf.CORSOrigin()) {
			event.CrossSiteRefused(clientIp, "session")
			AbortForbidden(c)
			return
		}

		// Check request rate limit.
		var r *limiter.Request
		if frm.HasPasscode() {
			r = limiter.Login.RequestN(clientIp, 3)
		} else {
			r = limiter.Login.Request(clientIp)
		}

		// Abort if failure rate limit is exceeded.
		if r.Reject() || limiter.Auth.Reject(clientIp) {
			event.RateLimitExceeded(clientIp, "session")
			limiter.AbortJSON(c)
			return
		}

		var sess *entity.Session
		var isNew bool
		var err error

		// Find existing session, if any.
		if s := Session(clientIp, AuthToken(c)); sessionReusable(s, frm) {
			// Update existing session.
			sess = s
		} else {
			// Create new session.
			sess = get.Session().New(c)
			isNew = true
		}

		// Share tokens are redeemed only while sharing is enabled; a sign-in with credentials proceeds without one.
		if frm.HasShareToken() && !featureShare.Enabled() {
			if !frm.HasCredentials() && featureShare.Disabled(c, sess) {
				return
			}

			frm.Token = ""
		}

		// Check authentication credentials.
		if err = sess.LogIn(frm, c); err != nil {
			switch {
			case sess.GetMethod().IsNot(authn.Method2FA):
				Abort(c, sess.HttpStatus(), i18n.ErrInvalidCredentials)
			case errors.Is(err, authn.ErrPasscodeRequired):
				// Code 32 asks the client to enter a 2FA passcode (a continuation request,
				// not a failure), so the text goes in "message" (code < 400) with messageId.
				c.AbortWithStatusJSON(http.StatusUnauthorized, i18n.NewResponse(32, i18n.ErrPasscodeRequired))
				// Return the reserved request rate limit tokens if password is correct, even if the verification code is missing.
				r.Success()
			default:
				Abort(c, http.StatusUnauthorized, i18n.ErrInvalidPasscode)
			}
			return
		}

		// App passwords can only be used while they are enabled.
		if sess.IsApplication() && conf.DisableAppPasswords() {
			login := event.SessionEvent{ClientIP: clientIp, RefID: sess.RefID, UserName: sess.GetUserName(),
				Action: event.SessionLogin, Method: authn.AppPassword, Outcome: status.Disabled}

			// A request without credentials continues an existing session.
			if frm.HasCredentials() {
				login.Record = SessionRecord(c, sess, http.StatusForbidden)
			}

			event.SessionWarn(login)
			AbortFeatureDisabled(c)
			return
		} else if sess.IsApplication() && frm.HasCredentials() {
			// The credential check has written the line.
			event.RecordSession(event.SessionEvent{ClientIP: clientIp, RefID: sess.RefID, UserName: sess.GetUserName(),
				Action: event.SessionLogin, Method: authn.AppPassword, Outcome: status.Succeeded, Record: SessionRecord(c, sess, http.StatusOK)}, logrus.InfoLevel)
		}

		// Extend session lifetime if 2-Factor Authentication (2FA) is enabled for the account.
		if sess.Is2FA() && !sess.IsClient() {
			sess.SetExpiresIn(conf.SessionMaxAge() * 2)
			sess.SetTimeout(conf.SessionTimeout() * 2)
		}

		// Save session after successful authentication.
		switch saved, saveErr := get.Session().Save(sess); {
		case saveErr != nil:
			event.AuditErr([]string{clientIp, status.Error(saveErr)})
			Abort(c, sess.HttpStatus(), i18n.ErrInvalidCredentials)
			return
		case saved == nil:
			Abort(c, sess.HttpStatus(), i18n.ErrUnexpected)
			return
		case isNew:
			event.AuditInfo([]string{clientIp, "session %s", "created"}, saved.RefID)
			sess = saved
		default:
			event.AuditInfo([]string{clientIp, "session %s", "updated"}, saved.RefID)
			sess = saved
		}

		// Return the reserved request rate limit tokens after successful authentication.
		r.Success()

		// Response includes user data, session data, and client config values.
		response := CreateSessionResponse(sess.AuthToken(), sess, conf.ClientSession(sess))

		// On the Portal (OIDC OP), set a narrowly-scoped session cookie so the
		// /api/v1/oauth/authorize endpoint can authenticate top-level browser
		// navigations, which carry no Authorization header. See SetOIDCSessionCookie.
		if conf.Portal() {
			SetOIDCSessionCookie(c, sess, OIDCSessionCookiePath(conf), conf.SiteHttps())
		}

		// Set the session cookie, if enabled, which preview requests can be checked against.
		SetSessionCookie(c, sess)

		// Return JSON response.
		c.JSON(sess.HttpStatus(), response)
	}

	router.POST("/session", createSessionHandler)
	router.POST("/sessions", createSessionHandler)
}

// sessionReusable reports whether sign-in may continue an existing session: its row must still exist, a registered
// account must be allowed to sign in, and a client session needs an enabled client, a scope that includes creating
// sessions, and an owner that admits it. A client session is never continued by a sign-in with credentials.
func sessionReusable(s *entity.Session, frm form.Login) bool {
	switch {
	case s == nil || s.VerifyStored() != nil || s.ClientDisabled():
		return false
	case s.IsClient() && frm.HasCredentials():
		return false
	case !s.IsClient():
		u := s.GetUser()
		return !s.HasUser() || u.IsVisitor() || u.CanLogIn()
	case s.IsApplication() && s.GetUser().DenyLogIn():
		return false
	case s.HasUser() && s.GetUser().DenyClientAccess():
		return false
	default:
		return s.ValidateScope(acl.ResourceSessions, acl.Permissions{acl.ActionCreate})
	}
}
