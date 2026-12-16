package api

import (
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/http/proxy"
	"github.com/photoprism/photoprism/pkg/http/scheme"
)

// SessionCookie is the name of the HttpOnly cookie that names the session of a browser on preview requests.
const SessionCookie = "photoprism_session"

// sessionCookieMaxValues limits how many cookie values of a request are verified.
const sessionCookieMaxValues = 8

var (
	sessionCookieProxiesMutex sync.Mutex
	sessionCookieProxiesKey   string
	sessionCookieProxies      []*net.IPNet
)

// SessionCookiePath returns the URL path of the session cookie, which covers the API of this instance.
func SessionCookiePath(conf *config.Config) string {
	return conf.BaseUri(config.ApiUri)
}

// SetSessionCookie sets the session cookie for a session that receives a per-user or visitor preview
// token, if the session-cookie option is enabled.
func SetSessionCookie(c *gin.Context, sess *entity.Session) {
	conf := get.Config()

	if c == nil || !conf.SessionCookie() || conf.Public() || !sessionCookieEligible(sess) {
		return
	}

	now := time.Now()
	expires := tokens.PreviewExpires(sess.ExpiresAt(), now)
	value := tokens.SignSessionCookie(sess.ID, expires)

	if value == "" || expires <= now.Unix() {
		return
	}

	removeSetCookie(c, SessionCookie)

	http.SetCookie(c.Writer, &http.Cookie{ //nolint:gosec // HttpOnly and SameSite are set; Secure follows the request scheme so plain-HTTP access keeps a cookie
		Name:     SessionCookie,
		Value:    value,
		Path:     SessionCookiePath(conf),
		MaxAge:   int(expires - now.Unix()),
		HttpOnly: true,
		Secure:   sessionCookieSecure(c, conf),
		SameSite: http.SameSiteLaxMode,
	})
}

// RefreshSessionCookie sets the session cookie unless the request carries a valid one for the session.
func RefreshSessionCookie(c *gin.Context, sess *entity.Session) {
	if c == nil || !get.Config().SessionCookie() || !sessionCookieEligible(sess) {
		return
	}

	for _, id := range SessionCookieIDs(c) {
		if id == sess.ID {
			return
		}
	}

	SetSessionCookie(c, sess)
}

// ClearSessionCookie removes the session cookie of the deleted session from the browser, unless the
// request carries a valid cookie of another session, e.g. of another tab, which then stays.
func ClearSessionCookie(c *gin.Context, sessionID string) {
	if c == nil || c.Request == nil {
		return
	}

	conf := get.Config()

	if _, err := c.Request.Cookie(SessionCookie); err != nil && !conf.SessionCookie() {
		return
	}

	// Drop a refresh this response would send, so it neither sets the deleted session nor replaces another.
	removeSetCookie(c, SessionCookie)

	if ids := SessionCookieIDs(c); len(ids) > 0 && !slices.Contains(ids, sessionID) {
		return
	}

	http.SetCookie(c.Writer, &http.Cookie{ //nolint:gosec // HttpOnly and SameSite are set; Secure follows the request scheme so plain-HTTP access keeps a cookie
		Name:     SessionCookie,
		Value:    "",
		Path:     SessionCookiePath(conf),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   sessionCookieSecure(c, conf),
		SameSite: http.SameSiteLaxMode,
	})
}

// SessionCookieIDs returns the session IDs of the valid session cookie values in the request, in the order
// they were sent. A request may carry several values of the same name, e.g. from another instance path.
func SessionCookieIDs(c *gin.Context) (ids []string) {
	if c == nil || c.Request == nil {
		return nil
	}

	checked := 0

	for _, cookie := range c.Request.Cookies() {
		if cookie.Name != SessionCookie {
			continue
		} else if checked++; checked > sessionCookieMaxValues {
			break
		}

		if id, ok := tokens.VerifySessionCookie(cookie.Value); ok {
			ids = append(ids, id)
		}
	}

	return ids
}

// sessionCookieEligible reports whether the session receives a per-user or visitor preview token, which
// the session cookie is checked against, and is not limited to an audience such as an app access token.
func sessionCookieEligible(sess *entity.Session) bool {
	return sess != nil && sess.ID != "" && !sess.HasAudience() && !sess.SignedPreview() && SessionPreviewToken(sess) != ""
}

// sessionCookieSecure reports whether the request was received over HTTPS, directly or through a
// trusted proxy.
func sessionCookieSecure(c *gin.Context, conf *config.Config) bool {
	trusted := proxy.TrustedRequest(c.Request, sessionCookieTrustedProxies(conf.TrustedProxies()))

	return proxy.ForwardedProto(c.Request, trusted, conf.ProxyProtoHeaders()) == scheme.Https
}

// sessionCookieTrustedProxies returns the parsed trusted proxy ranges, parsing them again only when the
// configured values change.
func sessionCookieTrustedProxies(values []string) []*net.IPNet {
	key := strings.Join(values, ",")

	sessionCookieProxiesMutex.Lock()
	defer sessionCookieProxiesMutex.Unlock()

	if sessionCookieProxies == nil || key != sessionCookieProxiesKey {
		sessionCookieProxies = proxy.ParseTrustedProxies(values)
		sessionCookieProxiesKey = key
	}

	return sessionCookieProxies
}

// removeSetCookie removes the Set-Cookie headers for the named cookie that the response already holds.
func removeSetCookie(c *gin.Context, name string) {
	h := c.Writer.Header()
	values := h.Values(header.SetCookie)

	if len(values) == 0 {
		return
	}

	h.Del(header.SetCookie)

	for _, v := range values {
		if !strings.HasPrefix(v, name+"=") {
			h.Add(header.SetCookie, v)
		}
	}
}
