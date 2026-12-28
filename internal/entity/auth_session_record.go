package entity

import (
	"cmp"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// NewSessionRecord returns the values of the request and the existing account, if any, that the audit records store
// with a sign-in using the provider, or that of the account if it is empty. The HTTP status is that of a refusal, which
// a success replaces. The result is empty while session events are not recorded.
func NewSessionRecord(c *gin.Context, user *User, provider authn.ProviderType) (r event.SessionRecord) {
	if !event.SessionsRecorded() {
		return r
	}

	r.Endpoint = header.Endpoint(c)
	r.RemoteAddr = header.RemoteIP(c)
	r.ForwardedFor = header.UnverifiedForwardedFor(c)
	r.UserAgent = header.ClientUserAgent(c)
	r.AuthProvider = string(provider)
	r.Status = http.StatusUnauthorized

	if user.IsRegistered() {
		r.UserUID, r.UserName, r.UserRole = user.UserUID, user.UserName, user.AclRole().String()
		r.AuthProvider = cmp.Or(r.AuthProvider, user.AuthProvider)
	}

	return r
}
