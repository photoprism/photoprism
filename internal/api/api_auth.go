package api

import (
	"crypto/subtle"
	"errors"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// Auth checks if the user is authorized to access a resource with the given permission
// and returns the session or nil otherwise.
func Auth(c *gin.Context, resource acl.Resource, perm acl.Permission) *entity.Session {
	return AuthAny(c, resource, acl.Permissions{perm})
}

// malformedTokenWarning logs a refused auth token that is neither well-formed nor a JWT whose signature was
// checked as a warning at most once per event.RateLimitWarnInterval, and at debug level otherwise.
var malformedTokenWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}

// AuthAny checks if the user is authorized to access a resource with any of the specified permissions
// and returns the session or nil otherwise.
func AuthAny(c *gin.Context, resource acl.Resource, perms acl.Permissions) (s *entity.Session) {
	return authAny(c, "", resource, perms)
}

// AuthAccess checks the action like Auth and then requires any of the access levels, so that a
// scope limited to read or write operations is checked against the action.
func AuthAccess(c *gin.Context, resource acl.Resource, action acl.Permission, access acl.Permissions) *entity.Session {
	s := Auth(c, resource, action)

	// Cluster JWT sessions are authorized by their scope alone, as in Auth.
	if s.Invalid() || s.GrantType == authn.GrantJwtBearer.String() {
		return s
	}

	if s.DeniesAll(resource, access) {
		auditAccessDenied(ClientIP(c), s, resource, access)
		return entity.SessionStatusForbidden()
	}

	return s
}

// auditAccessDenied logs a refused access level with the segments authorizeSession uses for the role that refused it.
// A refusal that neither role makes alone is logged like an owner refusal, which names both principals.
func auditAccessDenied(clientIp string, s *entity.Session, resource acl.Resource, access acl.Permissions) {
	switch {
	case !s.IsClient():
		event.AuditErr([]string{clientIp, "session %s", "%s %s as %s", status.Denied}, s.RefID, access.String(), string(resource), s.GetUserRole().String())
	case s.NoUser() || acl.Rules.DenyAll(resource, s.GetClientRole(), access):
		event.AuditErr([]string{clientIp, "client %s", "session %s", "%s %s", status.Denied}, clean.Log(s.GetClientInfo()), s.RefID, access.String(), string(resource))
	default:
		event.AuditErr([]string{clientIp, "client %s", "session %s", "%s %s as %s", status.Denied}, clean.Log(s.GetClientInfo()), s.RefID, access.String(), string(resource), s.GetUser().String())
	}
}

// AuthAudience checks the authorization like Auth, and also accepts a session issued for the specified
// audience, such as an app access token for the MCP endpoint.
func AuthAudience(c *gin.Context, audience string, resource acl.Resource, perm acl.Permission) *entity.Session {
	return authAny(c, audience, resource, acl.Permissions{perm})
}

// authAny implements AuthAny and AuthAudience.
func authAny(c *gin.Context, audience string, resource acl.Resource, perms acl.Permissions) (s *entity.Session) {
	// Prevent CDNs from caching responses that require authentication.
	if header.IsCdn(c.Request) {
		return entity.SessionStatusForbidden()
	}

	// Get client IP and auth token from the request headers.
	clientIp := ClientIP(c)
	authToken := AuthToken(c)

	// Disable response caching.
	c.Header(header.CacheControl, header.CacheControlNoStore)

	// Warn if requests forwarded by the Portal are attributed to its own address.
	warnUntrustedPortal(c, clientIp)

	// Refuse clients that exceeded the authentication failure rate limit.
	if limiter.Auth.Reject(clientIp) {
		event.RateLimitExceeded(clientIp, "auth")
		return entity.SessionStatusTooManyRequests()
	}

	// Allow requests based on an access token for specific resources. Session() counts a failed
	// token with the format of an access token or app password against the rate limit above.
	if resource == acl.ResourceVision && perms.Contains(acl.ActionUse) && vision.ServiceApi && vision.ServiceKey != "" && subtle.ConstantTimeCompare([]byte(vision.ServiceKey), []byte(authToken)) == 1 {
		s = entity.NewSessionFromToken(c, authToken, acl.ResourceVision.String(), "service-key")
		event.AuditInfo([]string{clientIp, "%s", "%s %s as %s", status.Granted}, s.RefID, perms.First(), string(resource), s.GetClientRole().String())
		return s
	}

	// Find active session to perform authorization check or deny if no session was found.
	var err error

	if s, err = lookupSession(clientIp, authToken, audience); s == nil {
		// Refuse a client that exceeded the rate limit after the check above.
		if errors.Is(err, authn.ErrRateLimitExceeded) {
			event.RateLimitExceeded(clientIp, "auth")
			return entity.SessionStatusTooManyRequests()
		}

		jwtSess, jwtChecked := authAnyJWT(c, clientIp, authToken, resource, perms)

		if s = jwtSess; s != nil {
			event.AuditInfo([]string{clientIp, "session %s", "%s %s as %s", status.Granted}, s.RefID, perms.First(), string(resource), s.GetClientRole().String())
			return s
		}

		// Log routine anonymous requests at debug level, a refused token that was looked up or whose signature was
		// checked as a warning, and any other token, which is not charged, as a warning at most once per interval.
		switch {
		case authToken == "":
			event.AuditDebug([]string{clientIp, "%s %s without authentication", status.Denied}, perms.String(), string(resource))
		case jwtChecked || SessionTokenRefused(authToken, err):
			event.AuditWarn([]string{clientIp, "%s %s with invalid authentication", status.Denied}, perms.String(), string(resource))
		default:
			event.AuditWarnSometimes(malformedTokenWarning, []string{clientIp, "%s %s with invalid authentication", status.Denied}, perms.String(), string(resource))
		}

		return entity.SessionStatusUnauthorized()
	}

	// Set client IP.
	s.SetClientIP(clientIp)

	// Set the session cookie of an authorized session if the request carries none for it.
	if s = authorizeSession(clientIp, s, resource, perms); s.Valid() {
		RefreshSessionCookie(c, s)
	}

	return s
}

// authorizeSession applies the credential, scope, owner, and ACL checks to a resolved session, and returns
// it, or a session carrying the HTTP status of the refusal.
func authorizeSession(clientIp string, s *entity.Session, resource acl.Resource, perms acl.Permissions) *entity.Session {
	// Refuse sessions of registered clients that are missing, deleted, or disabled.
	if s.ClientDisabled() {
		event.AuditErr([]string{clientIp, "client %s", "session %s", "%s %s", status.Disabled}, clean.Log(s.GetClientInfo()), s.RefID, perms.String(), string(resource))
		return entity.SessionStatusUnauthorized()
	}

	// Enforce restrictions for app password sessions, identified by the "application" auth provider.
	if s.IsApplication() {
		// Reject app passwords when the feature is disabled.
		if get.Config().DisableAppPasswords() {
			event.AuditWarn([]string{clientIp, "session %s", "%s %s with app password", status.Disabled}, s.RefID, perms.String(), string(resource))
			return entity.SessionStatusForbidden()
		}

		// Reject app passwords when the user is denied access to the Web UI/API.
		if u := s.GetUser(); u.DenyLogIn() {
			event.AuditWarn([]string{clientIp, "session %s", "%s %s with app password", status.Denied}, s.RefID, perms.String(), string(resource))
			return entity.SessionStatusForbidden()
		}
	}

	if s.IsClient() {
		// If the request is from a client application, check its authorization based
		// on the allowed scope, the ACL, and the user account it belongs to (if any).

		// Read the owner first, as its scope applies to a client with full access. An owner that
		// cannot be read, or may not use clients, is refused.
		var u *entity.User

		if s.HasUser() {
			if u = s.GetUser(); u.DenyClientAccess() {
				event.AuditErr([]string{clientIp, "client %s", "session %s", "%s %s as unauthorized user", status.Denied}, clean.Log(s.GetClientInfo()), s.RefID, perms.String(), string(resource))
				return entity.SessionStatusForbidden()
			}
		}

		// Check the resource and required permissions against the session scope.
		if s.InsufficientScope(resource, perms) {
			event.AuditErr([]string{clientIp, "client %s", "session %s", "access %s", status.Error(authn.ErrInsufficientScope)}, clean.Log(s.GetClientInfo()), s.RefID, string(resource))
			return entity.SessionStatusForbidden()
		}

		// Check request authorization against client application ACL rules.
		if acl.Rules.DenyAll(resource, s.GetClientRole(), perms) {
			event.AuditErr([]string{clientIp, "client %s", "session %s", "%s %s", status.Denied}, clean.Log(s.GetClientInfo()), s.RefID, perms.String(), string(resource))
			return entity.SessionStatusForbidden()
		}

		if u == nil {
			// Allow access based on the ACL defaults for client applications.
			event.AuditInfo([]string{clientIp, "client %s", "session %s", "%s %s", status.Granted}, clean.Log(s.GetClientInfo()), s.RefID, perms.String(), string(resource))
			return s
		}

		// Also check the request authorization against the owner's ACL rules.
		if acl.Rules.DenyAll(resource, u.AclRole(), perms) {
			event.AuditErr([]string{clientIp, "client %s", "session %s", "%s %s as %s", status.Denied}, clean.Log(s.GetClientInfo()), s.RefID, perms.String(), string(resource), u.String())
			return entity.SessionStatusForbidden()
		}

		// Allow access based on the user role.
		event.AuditInfo([]string{clientIp, "client %s", "session %s", "%s %s as %s", status.Granted}, clean.Log(s.GetClientInfo()), s.RefID, perms.String(), string(resource), u.String())
		return s
	}

	// Perform a regular ACL authorization check based on the user role.
	u := s.GetUser()

	// Reject requests from unknown or disabled users, app tokens of users who may not sign in, and refused login sessions.
	if sessionUserDenied(s, u) {
		event.AuditWarn([]string{clientIp, "session %s", "%s %s as unauthorized user", status.Denied}, s.RefID, perms.String(), string(resource))
		return entity.SessionStatusUnauthorized()
	}

	// Perform session scope check.
	if s.HasScope() {
		if s.InsufficientScope(resource, perms) {
			event.AuditErr([]string{clientIp, "session %s", "access %s", status.Error(authn.ErrInsufficientScope)}, s.RefID, string(resource))
			return entity.SessionStatusForbidden()
		}
	}

	// Perform ACL authorization check.
	if acl.Rules.DenyAll(resource, u.AclRole(), perms) {
		event.AuditErr([]string{clientIp, "session %s", "%s %s as %s", status.Denied}, s.RefID, perms.String(), string(resource), u.AclRole().String())
		return entity.SessionStatusForbidden()
	}

	// Permit access if all checks pass.
	event.AuditInfo([]string{clientIp, "session %s", "%s %s as %s", status.Granted}, s.RefID, perms.String(), string(resource), u.AclRole().String())
	return s
}

// sessionUserDenied reports whether a session's account is refused by the rules for login sessions and app tokens.
func sessionUserDenied(s *entity.Session, u *entity.User) bool {
	return u.IsUnknown() || u.IsDisabled() || s.IsOAuthApp() && u.DenyLogIn() || u.DenyLoginSession(get.Config().Public())
}

// AuthorizeSuperAdmin reports whether the session may grant super-admin status.
// Only an authenticated super admin, or the trusted Portal cluster JWT service
// principal (a user-less GrantJwtBearer with users-manage scope that IsSuperAdmin
// cannot recognize), is permitted, so a lower-privilege admin cannot create or
// restore a super-admin account and escalate. Mirrors the UpdateUser SaveForm gate.
func AuthorizeSuperAdmin(s *entity.Session) bool {
	if s == nil {
		return false
	}

	if s.GrantType == authn.GrantJwtBearer.String() && s.ValidateScope(acl.ResourceUsers, acl.Permissions{acl.ActionManage}) {
		return true
	}

	return s.GetUser().IsSuperAdmin()
}

// AuthToken returns the client authentication token from the request context if one was found,
// or an empty string if no supported request header value was provided.
func AuthToken(c *gin.Context) string {
	return header.AuthToken(c)
}

// SessionRefID returns the current session ref ID for audit logs, or "unknown" if unavailable.
func SessionRefID(c *gin.Context) string {
	if c == nil {
		return "unknown"
	}

	if s := Session(ClientIP(c), AuthToken(c)); s != nil && s.RefID != "" {
		return s.RefID
	}

	return "unknown"
}
