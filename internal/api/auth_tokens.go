package api

import (
	"crypto/subtle"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// PreviewSignedSegment is the reserved :token path value of a preview URL that carries a signed preview
// token in "?t=" instead.
const PreviewSignedSegment = "signed"

// previewSessionKey is the gin context key under which the session of a signed preview token is memoized.
const previewSessionKey = "preview_session"

// previewRequestSessionKey is the gin context key under which the session shown by a preview request's auth
// header or session cookie is memoized.
const previewRequestSessionKey = "preview_request_session"

// previewWithoutSessionWarning and previewCookieInvalidWarning log the warnings about preview requests
// without a session cookie, and with session cookies that do not verify, at most once an hour each.
var (
	previewWithoutSessionWarning = &rate.Sometimes{Interval: time.Hour}
	previewCookieInvalidWarning  = &rate.Sometimes{Interval: time.Hour}
)

// InvalidPreviewToken checks if the request carries no token that authorizes previews of the resources.
// Registered preview tokens and the coarse download token are matched by value, signed preview tokens by
// their session. With preview-access session, a per-user or visitor token also requires a session of its
// user, and a refused response must not be stored.
func InvalidPreviewToken(c *gin.Context, resources acl.Resources) bool {
	if !entity.ValidateTokens {
		return false
	}

	if invalidPreviewToken(c, resources) {
		AddPreviewRefusalHeader(c)
		return true
	}

	return false
}

// AddPreviewRefusalHeader marks a refused preview response as not to be stored while previews require a session.
func AddPreviewRefusalHeader(c *gin.Context) {
	if entity.PreviewSessionRequired {
		c.Header(header.CacheControl, header.CacheControlNoStore)
	}
}

// invalidPreviewToken implements InvalidPreviewToken.
func invalidPreviewToken(c *gin.Context, resources acl.Resources) bool {
	if signed, static := previewTokens(c); signed == "" {
		if entity.InvalidPreviewToken(static) && !tokens.IsCoarseDownload(static) {
			return true
		}

		return entity.PreviewSessionRequired && previewSessionDenied(c, static, resources)
	}

	sess := PreviewSession(c)

	return sess == nil || previewDenied(c, sess, resources)
}

// previewSessionDenied reports whether the request shows no session of the user the preview token belongs
// to. The instance token and the coarse download token are operator credentials and need no session.
func previewSessionDenied(c *gin.Context, token string, resources acl.Resources) bool {
	if previewOperatorToken(token) {
		return false
	}

	return previewRequestSession(c, token, resources) == nil
}

// previewSessionAdmitted reports whether the session owns the token and may load previews of the resources.
// The token is compared first, so a session that does not own it costs no account lookup, and an account
// that is not loaded yet is read without its related records.
func previewSessionAdmitted(c *gin.Context, sess *entity.Session, token string, resources acl.Resources) bool {
	if sess == nil || !previewTokenEqual(token, SessionPreviewToken(sess)) {
		return false
	}

	sess.PeekUser()

	return sess.Valid() && !previewDenied(c, sess, resources)
}

// previewTokenEqual compares preview tokens in constant time, ignoring case as the token registry does.
func previewTokenEqual(token, expected string) bool {
	return expected != "" && subtle.ConstantTimeCompare([]byte(strings.ToLower(token)), []byte(strings.ToLower(expected))) == 1
}

// previewOperatorToken reports whether the token is the instance preview token or the coarse download token.
func previewOperatorToken(token string) bool {
	if token == "" {
		return false
	} else if tokens.IsCoarseDownload(token) {
		return true
	}

	return previewTokenEqual(token, entity.PreviewToken.Get(entity.TokenConfig))
}

// previewRequestSession returns the session that the request shows by its auth header or, if the header
// resolves none, by a session cookie, and that may load previews of the resources with the token. The
// result is memoized on the request context under a key of its own, apart from signed preview tokens.
func previewRequestSession(c *gin.Context, token string, resources acl.Resources) *entity.Session {
	if v, ok := c.Get(previewRequestSessionKey); ok {
		sess, _ := v.(*entity.Session)
		return sess
	}

	sess := resolvePreviewRequestSession(c, token, resources)
	c.Set(previewRequestSessionKey, sess)

	return sess
}

// resolvePreviewRequestSession implements previewRequestSession without recording activity. An auth token
// that resolves no session is charged to the authentication failure limit, and a client over it is refused.
func resolvePreviewRequestSession(c *gin.Context, token string, resources acl.Resources) *entity.Session {
	// Requests from a CDN are never authorized by a session.
	if header.IsCdn(c.Request) {
		return nil
	}

	authToken := AuthToken(c)

	if sess, err := findSessionByToken(ClientIP(c), authToken, entity.PeekSession); err == nil {
		if previewSessionAdmitted(c, sess, token, resources) {
			return sess
		}

		return nil
	} else if errors.Is(err, authn.ErrRateLimitExceeded) {
		return nil
	}

	// Of several cookies, e.g. from another path or subdomain, the first one whose session owns the token is used.
	ids := SessionCookieIDs(c)

	for _, id := range ids {
		if sess, err := entity.PeekSession(id); err == nil && previewSessionAdmitted(c, sess, token, resources) {
			return sess
		}
	}

	if len(ids) == 0 {
		warnPreviewWithoutSession(c, authToken)
	}

	return nil
}

// warnPreviewWithoutSession logs a warning at most once per hour, and at debug level otherwise, when preview
// requests carry no auth header and no valid session cookie, e.g. behind a proxy that removes cookies or with
// replicas using different keys.
func warnPreviewWithoutSession(c *gin.Context, authToken string) {
	if authToken != "" {
		return
	}

	if _, err := c.Request.Cookie(SessionCookie); err == nil {
		event.SystemWarnSometimes(previewCookieInvalidWarning, []string{"api", "preview", "session cookies do not verify, check that all replicas use the same signing key"})
	} else {
		event.SystemWarnSometimes(previewWithoutSessionWarning, []string{"api", "preview", "requests arrive without a session cookie, check that your proxy forwards the Cookie header"})
	}
}

// previewTokens returns the cleaned preview token of the request, either as one to verify as a signed
// token or as one to match by value. "?t=" is read after the "signed" segment, where it must be a signed
// token, and when the segment is empty, where it is matched by value.
func previewTokens(c *gin.Context) (signed, static string) {
	segment := clean.UrlToken(c.Param("token"))

	switch {
	case segment == PreviewSignedSegment && c.Query("t") != "":
		if signed = clean.UrlToken(c.Query("t")); signed == "" {
			return "", ""
		}

		return signed, ""
	case segment == "":
		return "", clean.UrlToken(c.Query("t"))
	}

	if _, _, _, ok := tokens.ParseCompact(segment); ok {
		return segment, ""
	}

	return "", segment
}

// PreviewSession returns the session a signed preview token in the request is bound to, or nil if there
// is none or it does not receive signed preview tokens. The result is memoized on the request context.
func PreviewSession(c *gin.Context) *entity.Session {
	if v, ok := c.Get(previewSessionKey); ok {
		sess, _ := v.(*entity.Session)
		return sess
	}

	var sess *entity.Session

	if signed, _ := previewTokens(c); signed != "" {
		if expires, sid, token, ok := tokens.ParseCompact(signed); !ok {
			// Not a signed token.
		} else if id, valid := tokens.VerifyPreview(expires, sid, token); !valid {
			// Forged or expired.
		} else if found, err := entity.FindSession(id); err == nil && found.SignedPreview() {
			sess = found
		}
	}

	c.Set(previewSessionKey, sess)

	return sess
}

// previewDenied reports whether the session may not load previews of any of the resources, because its
// client or account is not admitted, or because its scope or role does not cover viewing them.
func previewDenied(c *gin.Context, sess *entity.Session, resources acl.Resources) bool {
	return downloadNotAdmitted(c, sess) || previewOutOfScope(sess, resources) || previewRoleDenied(sess, resources)
}

// previewRoleDenied reports whether the session is granted view on none of the resources.
func previewRoleDenied(sess *entity.Session, resources acl.Resources) bool {
	if sess == nil {
		return true
	}

	for _, resource := range resources {
		if sess.Grants(resource, acl.ActionView) {
			return false
		}
	}

	return true
}

// previewOutOfScope reports whether the session's authorization scope excludes viewing every one of the
// resources.
func previewOutOfScope(sess *entity.Session, resources acl.Resources) bool {
	if !sess.HasScope() {
		return false
	}

	for _, resource := range resources {
		if sess.ValidateScope(resource, acl.Permissions{acl.ActionView}) {
			return false
		}
	}

	return true
}

// AuthDownload authorizes a download request for any of the specified resources and returns the session
// it is scoped to together with whether the request is authorized. The session is nil for a coarse
// capability, a configured static token, in which case the handler applies the by-design broad
// (public, non-private) access. It merges the token gate and the session lookup, so a caller need not
// call InvalidDownloadToken and DownloadSession separately.
func AuthDownload(c *gin.Context, resources acl.Resources) (sess *entity.Session, valid bool) {
	if sess = DownloadSession(c); sess != nil {
		if downloadNotAdmitted(c, sess) || downloadRoleDenied(c, sess, resources) {
			event.AuditWarn([]string{ClientIP(c), "session %s", "download %s", status.Denied}, sess.RefID, resources.String())
			return nil, false
		}

		if downloadOutOfScope(c, sess, resources) {
			event.AuditErr([]string{ClientIP(c), "session %s", "download %s with scope %s", status.Error(authn.ErrInsufficientScope)},
				sess.RefID, resources.String(), clean.Scope(sess.AuthScope))
			return nil, false
		}

		return sess, true
	}

	// No bound session: a coarse (configured static or auto-generated instance) token still authorizes
	// an unscoped download.
	if tokens.IsCoarseDownload(clean.UrlToken(c.Query("t"))) {
		return nil, true
	}

	// Audit the unauthorized request centrally, so the endpoints do not each log it. It charges no limit, so a
	// refusal is audited at debug level, as AuthAny audits requests without authentication.
	if DownloadRateLimited(c) {
		event.RateLimitExceeded(ClientIP(c), "download")
	} else {
		event.AuditDebug([]string{ClientIP(c), resources.First().String(), "download", status.Denied})
	}

	return nil, false
}

// downloadOutOfScope reports whether the session's authorization scope excludes downloading every one of
// the resources. A session pre-authorized by its request header is exempt: resolveDownloadSession admits
// only a cluster JWT whose scope and the instance's JWT scope allow-list both permit downloading files.
func downloadOutOfScope(c *gin.Context, sess *entity.Session, resources acl.Resources) bool {
	if !sess.HasScope() || headerAuthorizedDownload(c) {
		return false
	}

	for _, resource := range resources {
		if sess.ValidateScope(resource, acl.Permissions{acl.ActionDownload}) {
			return false
		}
	}

	return true
}

// downloadRoleDenied reports whether the session is granted the download permission on none of the resources,
// evaluating the client role and the account's role. A session pre-authorized by its request header is exempt.
func downloadRoleDenied(c *gin.Context, sess *entity.Session, resources acl.Resources) bool {
	if headerAuthorizedDownload(c) {
		return false
	}

	for _, resource := range resources {
		if sess.Grants(resource, acl.ActionDownload) {
			return false
		}
	}

	return true
}

// downloadNotAdmitted reports whether the credential or the account behind the session is currently
// ineligible, applying the checks AuthAny performs. A session carrying no account of its own is
// admitted unless it is an app password; public mode and a header-authorized session are exempt.
func downloadNotAdmitted(c *gin.Context, sess *entity.Session) bool {
	if get.Config().Public() || headerAuthorizedDownload(c) {
		return false
	}

	// A session of a registered client requires the client to be enabled.
	if sess.ClientDisabled() {
		return true
	}

	// An app password depends on the feature flag and on its account's Web UI/API access.
	if sess.IsApplication() && (get.Config().DisableAppPasswords() || sess.GetUser().DenyLogIn()) {
		return true
	}

	if sess.NoUser() {
		return false
	}

	u := sess.GetUser()

	// Sessions without an account were admitted above. A client session of an account requires an owner that
	// permits client access, and any other session an account that may sign in.
	if sess.IsClient() {
		return u.IsUnknown() || u.IsDisabled() || u.DenyClientAccess()
	}

	return u.IsUnknown() || u.IsDisabled() || u.DenyLoginSession(get.Config().Public())
}

// InvalidDownloadToken checks if the request is not authorized to download any of the resources. It is a
// thin wrapper around AuthDownload for callers that only need the yes/no gate; prefer AuthDownload when
// the resolved session is needed to scope the response.
func InvalidDownloadToken(c *gin.Context, resources acl.Resources) bool {
	_, valid := AuthDownload(c, resources)
	return !valid
}

// downloadSessionKey is the gin context key under which the resolved download session is memoized.
const downloadSessionKey = "download_session"

// downloadHeaderAuthKey is the gin context key marking a session that a request header authorized.
const downloadHeaderAuthKey = "download_header_auth"

// downloadRateLimitedKey is the gin context key marking a request header token that was not checked
// because the client exceeded the authentication failure limit.
const downloadRateLimitedKey = "download_rate_limited"

// DownloadRateLimited reports whether a download request was not authorized because its client exceeded
// the authentication failure limit, so the handler can answer 429 instead of 403.
func DownloadRateLimited(c *gin.Context) bool {
	v, _ := c.Get(downloadRateLimitedKey)
	ok, _ := v.(bool)

	return ok
}

// DownloadSession returns the session the request is bound to (a signed "?t=" token or a Portal JWT
// header), the shared public session in public mode, or nil for a coarse/forged/expired token. The
// result is memoized on the request context so the gate and the handler resolve it once.
func DownloadSession(c *gin.Context) *entity.Session {
	if v, ok := c.Get(downloadSessionKey); ok {
		sess, _ := v.(*entity.Session)
		return sess
	}

	sess := resolveDownloadSession(c)
	c.Set(downloadSessionKey, sess)

	return sess
}

// headerAuthorizedDownload reports whether resolveDownloadSession authorized this request through its
// cluster JWT header rather than a "?t=" token.
func headerAuthorizedDownload(c *gin.Context) bool {
	v, _ := c.Get(downloadHeaderAuthKey)
	ok, _ := v.(bool)

	return ok
}

// resolveDownloadSession does the actual token → session resolution for DownloadSession.
func resolveDownloadSession(c *gin.Context) *entity.Session {
	if get.Config().Public() {
		return get.Session().Public()
	}

	// The Portal authorizes a download with its cluster JWT in a request header (a transient JWT session
	// can't back a "?t=" token). Only JWTs qualify (authAnyJWT rejects other tokens), and their scope and the
	// instance allow-list must permit downloading files; every other client presents a "?t=".
	if AuthToken(c) != "" {
		if s, _ := authAnyJWT(c, ClientIP(c), AuthToken(c), acl.ResourceFiles, acl.Permissions{acl.ActionDownload, acl.AccessAll}); s != nil && s.Valid() {
			c.Set(downloadHeaderAuthKey, true)
			return s
		} else if limiter.Auth.Reject(ClientIP(c)) {
			c.Set(downloadRateLimitedKey, true)
		}
		// Not a cluster JWT for files: fall through to the "?t=" token path so a non-JWT header (a
		// client that also sends a bearer) does not shadow a valid download token.
	}

	// Header-less browser context: a signed, session-bound "?t=" token (compact `<expires>.<sid>.<token>`
	// or verbose `token=…`) binds the request to its session.
	if sessionID, ok := signedDownloadSession(c); ok {
		if sess, err := entity.FindSession(sessionID); err == nil {
			return sess
		}
	}

	// A coarse (static/instance) token or an unknown value resolves to no session: the handlers treat a
	// nil session as an unscoped coarse capability (public/share access) or reject it as invalid.
	return nil
}

// signedDownloadSession verifies a signed download token in the request and returns the bound session
// ID. It accepts the compact origin form (`?t=<expires>.<sid>.<token>`) used by download URLs and the
// verbose bunny.net edge form (`?token=…&expires=…&sid=…`), returning ok=false when neither is a valid
// signed token. The compact form is tried first and falls through to the verbose form on any failure.
func signedDownloadSession(c *gin.Context) (sessionID string, ok bool) {
	// Compact origin form: t=<expires>.<sid>.<token>.
	if t := c.Query("t"); strings.Count(t, ".") == 2 {
		parts := strings.SplitN(t, ".", 3)

		if id, valid := verifyDownloadParams(parts[0], parts[1], parts[2]); valid {
			return id, true
		}
	}

	// bunny.net edge form: token=…&expires=…&sid=….
	if token := c.Query("token"); token != "" {
		return verifyDownloadParams(c.Query("expires"), c.Query("sid"), token)
	}

	return "", false
}

// verifyDownloadParams parses the string expiry and verifies the signed download token, returning the
// bound session ID. It is the shared tail of signedDownloadSession's compact and verbose forms.
func verifyDownloadParams(expiresStr, sid, token string) (sessionID string, ok bool) {
	expires, err := strconv.ParseInt(expiresStr, 10, 64)
	if err != nil {
		return "", false
	}

	return tokens.VerifyDownload(expires, sid, token)
}
