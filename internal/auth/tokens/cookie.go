package tokens

import (
	"time"

	"github.com/photoprism/photoprism/pkg/rnd"
)

// PurposeSessionCookie labels the values of the session cookie.
const PurposeSessionCookie = "session-cookie"

// Cookie signs the session cookie values. Its key is set by config.Propagate; its signature path is
// not used.
var Cookie = &Signer{}

// SignSessionCookie returns the session cookie value "<sid>.<expires>.<mac>", or "" for an invalid
// session ID or an unconfigured signer.
func SignSessionCookie(sessionID string, expires int64) string {
	if !rnd.IsSessionID(sessionID) {
		return ""
	}

	return Cookie.SignValue(PurposeSessionCookie, sessionID, expires)
}

// VerifySessionCookie returns the session ID of a session cookie value, or ok=false if the value is
// forged, expired, signed for another purpose, or the signer is unconfigured.
func VerifySessionCookie(value string) (sessionID string, ok bool) {
	sessionID, err := Cookie.VerifyValue(PurposeSessionCookie, value, time.Now().Unix())

	if err != nil || !rnd.IsSessionID(sessionID) {
		return "", false
	}

	return sessionID, true
}
