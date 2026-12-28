package server

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// WebDAVAuthSession returns the client session that belongs to the auth token provided, or returns nil if it was not found.
func WebDAVAuthSession(c *gin.Context, authToken string) (sess *entity.Session, user *entity.User, sid string, cached bool) {
	// Check if an auth token in a valid format was provided.
	if authToken == "" {
		// Return if no token was provided.
		return nil, nil, "", false
	} else if !rnd.IsAuthAny(authToken) {
		// Return if token does not match any of the supported formats.
		return nil, nil, "", false
	}

	// Get client IP address.
	clientIp := header.ClientIP(c)

	// Check failure rate limit and return nil if it has been exceeded.
	if limiter.Auth.Reject(clientIp) {
		return nil, nil, "", false
	}

	// Get session ID for the auth token provided.
	sid = rnd.SessionID(authToken)

	var err error

	// Find the session based on the hashed token used as session ID and return it.
	sess, err = entity.FindSession(sid)

	// Count a token without an active session towards the failure rate limit, emit an audit event, and return nil.
	if sess == nil || err != nil {
		if err == nil || entity.SessionNotFound(err) {
			limiter.Auth.Reserve(clientIp)
		}

		event.AuditErr([]string{header.ClientIP(c), "webdav", "access with invalid auth token", status.Denied})
		return nil, nil, sid, false
	}

	// The account is recorded even if the session is refused.
	if webDAVActivityOf(c.Request) != nil {
		setWebDAVAccount(c, sess.GetUser(), sess)
	}

	// Refuse sessions of registered clients that are missing, deleted, or disabled.
	if sess.ClientDisabled() {
		event.AuditErr([]string{header.ClientIP(c), "webdav", "session %s", "client disabled", status.Denied}, sess.RefID)
		return nil, nil, sid, false
	}

	// Refuse a login session whose account may not sign in, as the API does; client sessions follow the WebDAV setting.
	if !sess.IsClient() && sess.GetUser().DenyLoginSession(get.Config().Public()) {
		event.AuditErr([]string{header.ClientIP(c), "webdav", "session %s", "login denied", status.Denied}, sess.RefID)
		return nil, nil, sid, false
	}

	// Retain credential permissions when reusing the authenticated account.
	if cachedUser := entity.CachedWebDAVUser(sid); cachedUser != nil {
		return sess, cachedUser, sid, true
	}

	// Update client IP and user agent of the session from the HTTP request context.
	if sess.UpdateContext(c) != nil {
		limiter.Auth.Reserve(clientIp)
		event.AuditErr([]string{header.ClientIP(c), "webdav", "access with invalid auth token", status.Denied})
		return nil, nil, sid, false
	}

	// Return session and user.
	return sess, sess.GetUser(), sid, false
}

// WebDAVSessionPermits checks the credential's WebDAV admission and requested action scope.
func WebDAVSessionPermits(sess *entity.Session, method string) bool {
	if sess == nil || !sess.Grants(acl.ResourceWebDAV, acl.ActionDownload) {
		return false
	}

	perms := WebDAVMethodPermissions(method)

	for _, perm := range perms {
		if !sess.Grants(acl.ResourceWebDAV, perm) {
			return false
		}
	}

	return !sess.IsClient() && !sess.HasScope() || sess.ValidateScope(acl.ResourceWebDAV, perms)
}

// WebDAVRequestPermits refuses write methods to a client that cannot be confined to a base folder and includes
// target-only property probes in upload scope.
func WebDAVRequestPermits(sess *entity.Session, r *http.Request) bool {
	if r == nil {
		return false
	} else if WebDAVWriteMethod(r.Method) && webDAVClientUnconfined(sess) {
		return false
	}

	if WebDAVSessionPermits(sess, r.Method) {
		return true
	}

	depth := r.Header.Values("Depth")

	return r.Method == header.MethodPropfind && len(depth) == 1 && depth[0] == "0" &&
		WebDAVSessionPermits(sess, header.MethodPut)
}

// webDAVClientUnconfined reports whether a client session has a role that confines an account to its base folder,
// but belongs to an account without one, so that its writes cannot be confined.
func webDAVClientUnconfined(sess *entity.Session) bool {
	return sess != nil && sess.IsClient() && sess.GetClientRole().RequiresBasePath() && sess.GetUser().GetBasePath() == ""
}
