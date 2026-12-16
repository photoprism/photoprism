package api

import (
	"errors"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Session finds the client session for the specified auth token, or returns nil if not found.
func Session(clientIp, authToken string) *entity.Session {
	sess, _ := LookupSession(clientIp, authToken)
	return sess
}

// LookupSession finds the client session for the specified auth token, or returns nil and an error that
// names the reason: authn.ErrTokenRequired, authn.ErrInvalidToken, or authn.ErrRateLimitExceeded.
// A failed database query also returns authn.ErrInvalidToken, without counting against the limit.
func LookupSession(clientIp, authToken string) (*entity.Session, error) {
	return lookupSession(clientIp, authToken, "")
}

// SessionTokenRefused reports whether LookupSession refused a well-formed auth token, as it does for a token without
// an active session, which it charges to the authentication failure limit, and after a failed query, which it does not.
func SessionTokenRefused(authToken string, err error) bool {
	return errors.Is(err, authn.ErrInvalidToken) && rnd.IsAuthAny(authToken)
}

// lookupSession finds the session for the auth token like LookupSession, and also accepts a session that was
// issued for the specified audience if it is not empty.
func lookupSession(clientIp, authToken, audience string) (*entity.Session, error) {
	// Skip authentication and return the default session when public mode is enabled.
	if get.Config().Public() {
		return get.Session().Public(), nil
	}

	if audience == "" {
		return findSessionByToken(clientIp, authToken, entity.FindSession)
	}

	return findSessionByToken(clientIp, authToken, func(id string) (*entity.Session, error) {
		return entity.FindAudienceSession(id, audience)
	})
}

// findSessionByToken finds the session of the auth token with the specified lookup. A client over the
// authentication failure limit is refused, and a token without an active session is charged to it.
func findSessionByToken(clientIp, authToken string, find func(id string) (*entity.Session, error)) (*entity.Session, error) {
	// Check auth token format and return nil if it is invalid.
	if authToken == "" {
		return nil, authn.ErrTokenRequired
	} else if !rnd.IsAuthAny(authToken) {
		return nil, authn.ErrInvalidToken
	}

	// Check failure rate limit and return nil if it has been exceeded.
	if limiter.Auth.Reject(clientIp) {
		return nil, authn.ErrRateLimitExceeded
	}

	// Try to find an active session based on the hashed auth token.
	sess, err := find(rnd.SessionID(authToken))

	// Count a token without an active session towards the failure rate limit and return nil.
	if err != nil {
		if entity.SessionNotFound(err) {
			limiter.Auth.Reserve(clientIp)
		}

		return nil, authn.ErrInvalidToken
	}

	// Return session.
	return sess, nil
}
