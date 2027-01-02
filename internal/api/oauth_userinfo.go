package api

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// OAuthUserinfo registers the OAuth2/OIDC userinfo endpoint. The behavior is
// provided by OAuthUserinfoHandler, which defaults to returning the OpenID
// Connect standard claims of the authenticated user and is replaced by Portal
// builds with the OIDC OP userinfo handler (see oauth_handlers.go and
// portal/internal/server/register.go). Both GET and POST are registered per
// OIDC Core §5.3.1.
//
//	@Summary	OAuth2/OIDC userinfo endpoint
//	@Id			OAuthUserinfo
//	@Tags		Authentication
//	@Produce	json
//	@Success	200			{object}	gin.H
//	@Failure	401,403,405,429	{object}	i18n.Response
//	@Router		/api/v1/oauth/userinfo [get]
func OAuthUserinfo(router *gin.RouterGroup) {
	router.GET("/oauth/userinfo", func(c *gin.Context) {
		OAuthUserinfoHandler(c)
	})

	OAuthUserinfoPost(router)
}

// OAuthUserinfoPost registers the POST variant of the userinfo endpoint, which OAuthUserinfo
// registers together with GET.
//
//	@Summary	OAuth2/OIDC userinfo endpoint
//	@Id			OAuthUserinfoPost
//	@Tags		Authentication
//	@Produce	json
//	@Success	200			{object}	gin.H
//	@Failure	401,403,405,429	{object}	i18n.Response
//	@Router		/api/v1/oauth/userinfo [post]
func OAuthUserinfoPost(router *gin.RouterGroup) {
	router.POST("/oauth/userinfo", func(c *gin.Context) {
		OAuthUserinfoHandler(c)
	})
}

// defaultOAuthUserinfo returns the OpenID Connect standard claims of the authenticated user from the
// User entity, unless a Portal build overrides OAuthUserinfoHandler with the OIDC OP userinfo handler.
func defaultOAuthUserinfo(c *gin.Context) {
	// Prevent CDNs from caching this endpoint.
	if header.IsCdn(c.Request) {
		AbortNotFound(c)
		return
	}

	// Disable caching of responses.
	c.Header(header.CacheControl, header.CacheControlNoStore)

	// Get client IP address for logs and rate limiting checks.
	clientIp := ClientIP(c)
	actor := "unknown client"
	action := "userinfo"

	// Abort if running in public mode.
	if get.Config().Public() {
		event.AuditThrottled("public mode oauth userinfo", []string{clientIp, "oauth2", actor, action, authn.ErrDisabledInPublicMode.Error()})
		Abort(c, http.StatusForbidden, i18n.ErrForbidden)
		return
	}

	// Require an active session with permission to view session data.
	s := AuthAny(c, acl.ResourceSessions, acl.Permissions{acl.ActionView})

	if s.Status == http.StatusUnauthorized {
		if AuthToken(c) == "" {
			c.Header(header.WWWAuthenticate, header.AuthBearer)
		} else {
			c.Header(header.WWWAuthenticate, header.AuthBearer+` error="invalid_token"`)
		}
	}

	if s.Abort(c) {
		return
	}

	if s.IsClient() {
		actor = fmt.Sprintf("client %s", clean.Log(s.GetClientInfo()))
	} else if name := s.GetUserName(); name != "" {
		actor = fmt.Sprintf("user %s", clean.LogQuote(name))
	}

	// Userinfo claims describe an account, so sessions without a registered user are refused.
	u := s.GetUser()

	if s.NoUser() || !u.IsRegistered() || u.IsDisabled() {
		event.AuditWarn([]string{clientIp, "oauth2", "%s", "%s", authn.ErrUserRequired.Error(), status.Denied}, actor, action)
		AbortForbidden(c)
		return
	}

	info := u.OidcUserInfo()

	if info == nil {
		event.AuditWarn([]string{clientIp, "oauth2", "%s", "%s", authn.ErrInvalidUser.Error(), status.Denied}, actor, action)
		AbortForbidden(c)
		return
	}

	c.JSON(http.StatusOK, info)
}
