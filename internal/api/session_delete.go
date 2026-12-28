package api

import (
	"net/http"
	"strings"

	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/http/scheme"
	"github.com/photoprism/photoprism/pkg/log/status"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/oidc"
	"github.com/photoprism/photoprism/internal/auth/session"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// DeleteSession deletes an existing client session (logout).
//
//	@Summary	delete a session (logout)
//	@Tags		Authentication
//	@Produce	json
//	@Param		id				path		string	true	"session id or ref id"
//	@Success	200				{object}	gin.H
//	@Failure	401,403,404,429	{object}	i18n.Response
//	@Router		/api/v1/session [delete]
//	@Router		/api/v1/session/{id} [delete]
//	@Router		/api/v1/sessions/{id} [delete]
func DeleteSession(router *gin.RouterGroup) {
	deleteSessionHandler := func(c *gin.Context) {
		// Prevent CDNs from caching this endpoint.
		if header.IsCdn(c.Request) {
			AbortNotFound(c)
			return
		}

		// Abort if running in public mode.
		if get.Config().Public() {
			c.JSON(http.StatusOK, DeleteSessionResponse(session.PublicID))
			return
		}

		// Require session management or delete access.
		s := AuthAny(c, acl.ResourceSessions, acl.Permissions{acl.ActionManage, acl.ActionDelete})

		if s.Abort(c) {
			return
		}

		// Session of the request, which differs from s if another one is deleted by ref ID.
		caller := s
		id := clean.ID(c.Param("id"))

		// Get client IP and auth token from request headers.
		clientIp := ClientIP(c)

		// Grant of the connected app, if one is disconnected.
		var grant *entity.Grant

		// Only sessions with an account that may manage all sessions can delete sessions by ref ID.
		if rnd.IsRefID(id) {
			// Name the client role in the audit log for a client session, since its grants are checked as well.
			role := s.LogRole()

			if !s.HasUser() || !s.GrantsAll(acl.ResourceSessions, acl.ManageAllPermissions) {
				event.AuditErr([]string{clientIp, "session %s", "delete %s as %s", status.Denied}, s.RefID, acl.ResourceSessions.String(), role)
				Abort(c, http.StatusForbidden, i18n.ErrForbidden)
				return
			}

			event.AuditDebug([]string{clientIp, "session %s", "delete %s as %s", status.Granted}, s.RefID, acl.ResourceSessions.String(), role)

			if s = entity.FindSessionByRefID(id); s == nil {
				Abort(c, http.StatusNotFound, i18n.ErrNotFound)
				return
			}

			// Deleting an app access token as manager disconnects the app.
			if s.IsOAuthApp() {
				if grant = entity.FindGrant(s.AuthID); grant != nil {
					if err := grant.Delete(); err != nil {
						GrantEnded(c, caller, grant, err, http.StatusOK)
						grant = nil
					}
				}
			}
		} else if id != "" && s.ID != id {
			event.AuditWarn([]string{clientIp, "session %s", "delete %s as %s", "ids do not match"}, s.RefID, acl.ResourceSessions.String(), s.GetUserRole())
			Abort(c, http.StatusForbidden, i18n.ErrForbidden)
			return
		}

		// Values of the session for the audit records, unless the credential itself is deleted.
		record := SessionRecord(c, caller, http.StatusOK)

		if caller.IsAppPassword() {
			record = event.SessionRecord{}
		}

		// Delete session cache and database record; deleting the caller's own session is a sign-out.
		deleteErr := s.Delete()

		switch {
		case rnd.IsRefID(id) && deleteErr != nil:
			SessionEnded(c, caller, s, deleteErr, http.StatusOK)
		case grant != nil:
			GrantEnded(c, caller, grant, nil, http.StatusOK)
		case rnd.IsRefID(id):
			SessionEnded(c, caller, s, nil, http.StatusOK)
		case deleteErr != nil:
			event.SessionErr(event.SessionEvent{ClientIP: clientIp, RefID: s.RefID, UserName: s.GetUserName(),
				Action: event.SessionLogout, Outcome: status.Error(deleteErr), Record: record})
		default:
			event.SessionInfo(event.SessionEvent{ClientIP: clientIp, RefID: s.RefID, UserName: s.GetUserName(),
				Action: event.SessionLogout, Outcome: status.Succeeded, Record: record})
		}

		if !rnd.IsRefID(id) && caller.IsAppPassword() {
			recordSessionEnded(c, caller, caller, deleteErr, http.StatusOK)
		}

		resp := DeleteSessionResponse(s.ID)

		// On the caller's own logout (not a manager deleting by ref id), clear the session cookie and
		// end the provider session too when PHOTOPRISM_OIDC_LOGOUT is enabled.
		if conf := get.Config(); !rnd.IsRefID(id) {
			ClearSessionCookie(c, s.ID)

			if logoutUri := oidcLogoutURL(conf, get.OIDC, s); logoutUri != "" {
				// Delegate to the provider's end-session endpoint (the Portal OP in a cluster),
				// which clears the OP session cookie itself — clearing it here would strip the
				// cookie the Portal OP needs to resolve the session and chain the upstream logout.
				resp["providerLogoutUri"] = logoutUri
				event.AuditInfo([]string{clientIp, "session %s", "oidc provider logout initiated", status.Granted}, s.RefID)
			} else if clearPath := OIDCSessionCookieClearPath(conf); clearPath != "" {
				// Otherwise clear the OP cookie locally so cluster-wide Sign-Out stops silent re-SSO.
				ClearOIDCSessionCookie(c, clearPath, conf.SiteHttps())
			}
		}

		// Return JSON response for confirmation.
		c.JSON(http.StatusOK, resp)
	}

	router.DELETE("/session", deleteSessionHandler)
	router.DELETE("/session/:id", deleteSessionHandler)
	router.DELETE("/sessions/:id", deleteSessionHandler)
}

// oidcLogoutURL returns the RP-initiated logout URL for a just-deleted OIDC session, or ""
// when logout is disabled, the session was not OIDC, or the provider advertises no
// end_session_endpoint. The browser is redirected there to end the provider SSO session.
func oidcLogoutURL(conf *config.Config, provider func() *oidc.Client, s *entity.Session) string {
	if conf == nil || provider == nil || s == nil {
		return ""
	} else if !conf.OIDCLogout() || s.IdToken == "" || !s.GetProvider().IsOIDC() {
		return ""
	}

	// Resolved only here, since resolving the client may contact the provider.
	client := provider()

	if client == nil {
		return ""
	}

	logoutUri, err := client.EndSessionURL(s.IdToken, AbsoluteLoginURL(conf), "")

	if err != nil {
		event.AuditWarn([]string{"oidc", "provider logout", status.Error(err)})
		return ""
	}

	return logoutUri
}

// AbsoluteLoginURL returns the node's login page as an absolute URL, suitable as an OIDC
// post_logout_redirect_uri (providers require it absolute). LoginUri() is root-relative,
// so it is joined to the site origin.
func AbsoluteLoginURL(conf *config.Config) string {
	path := conf.LoginUri()

	if strings.Contains(path, "://") {
		return path
	}

	origin := scheme.OriginURL(conf.SiteUrl())

	if origin == "" {
		return path
	}

	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	return strings.TrimRight(origin, "/") + path
}
