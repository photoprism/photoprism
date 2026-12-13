package entity

import (
	"errors"
	"fmt"
	"time"

	gc "github.com/patrickmn/go-cache"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// SessionNotFound reports whether err means that no active session matches the id, as opposed to a
// failed database query.
func SessionNotFound(err error) bool {
	return errors.Is(err, ErrSessionIdInvalid) || errors.Is(err, ErrSessionNotFound) || errors.Is(err, ErrSessionExpired)
}

// SessionCacheDuration specifies how long sessions are cached.
var SessionCacheDuration = 15 * time.Minute
var sessionCache = gc.New(SessionCacheDuration, time.Minute)

// FindSessionByAuthToken finds a session based on the auth token string or returns nil if it does not exist.
func FindSessionByAuthToken(token string) (*Session, error) {
	return FindSession(rnd.SessionID(token))
}

// FindSession finds a session based on the id string or returns an error if it does not exist. Sessions
// issued for a specific audience, such as app access tokens, are only returned by FindAudienceSession.
func FindSession(id string) (*Session, error) {
	sess, err := FindAnySession(id)

	if err == nil && sess.HasAudience() {
		return &Session{}, ErrSessionNotFound
	}

	return sess, err
}

// FindAudienceSession finds a session that has no audience or was issued for the specified audience.
func FindAudienceSession(id, audience string) (*Session, error) {
	sess, err := FindAnySession(id)

	if err == nil && sess.HasAudience() && sess.AuthAudience != audience {
		return &Session{}, ErrSessionNotFound
	}

	return sess, err
}

// FindAnySession finds a session based on the id string regardless of its audience, e.g. to revoke it.
func FindAnySession(id string) (*Session, error) {
	generation := CurrentAuthCacheGeneration()

	if !rnd.IsSessionID(id) {
		return &Session{}, ErrSessionIdInvalid
	}

	// Find the session in the cache with a fallback to the database.
	if cacheData, ok := sessionCache.Get(id); ok && cacheData != nil {
		if cached := cacheData.(*Session); !cached.Expired() {
			// Set session activity timestamp, also update the last_active column in the sessions table if it is new.
			cached.UpdateLastActive(cached.LastActive <= 0)
			return cached, nil
		} else if err := cached.Delete(); err != nil {
			event.AuditErr([]string{cached.IP(), "session %s", "failed to delete after expiration", status.Error(err)}, cached.RefID)
		}

		return &Session{}, ErrSessionExpired
	}

	found, err := loadSession(id)

	if err != nil {
		return found, err
	} else if found.Expired() {
		if err = found.Delete(); err != nil {
			event.AuditErr([]string{found.IP(), "session %s", "failed to delete after expiration", status.Error(err)}, found.RefID)
		}

		return found, ErrSessionExpired
	}

	found.cacheGeneration = &generation
	found.stored = true
	// Set session activity timestamp and update the last_active column in the sessions table.
	found.UpdateLastActive(true)

	// Cache the session with its client and owner resolved, or with a client that no longer exists, after
	// resolving its account, which CacheSession reads before registering the preview token.
	if err = found.resolveClient(); err == nil || errors.Is(err, ErrClientNotFound) {
		found.GetUser()
		CacheSession(found, SessionCacheDuration)
	}

	return found, nil
}

// PeekSession finds an active session like FindSession, but neither records activity nor adds the session
// to the cache, so frequent checks such as preview requests do not change how activity is saved.
func PeekSession(id string) (*Session, error) {
	if !rnd.IsSessionID(id) {
		return &Session{}, ErrSessionIdInvalid
	}

	var found *Session

	if cacheData, ok := sessionCache.Get(id); ok && cacheData != nil {
		found = cacheData.(*Session)
	} else if loaded, err := loadSession(id); err != nil {
		return loaded, err
	} else if err = loaded.resolveClient(); err != nil && !errors.Is(err, ErrClientNotFound) {
		return loaded, err
	} else {
		// Callers load the account when they need it, e.g. with PeekUser.
		found = loaded
	}

	switch {
	case found.Expired():
		return found, ErrSessionExpired
	case found.HasAudience():
		return &Session{}, ErrSessionNotFound
	}

	return found, nil
}

// loadSession reads the session with the specified ID from the database.
func loadSession(id string) (*Session, error) {
	found := &Session{}

	if res := Db().First(found, "id = ?", id); errors.Is(res.Error, gorm.ErrRecordNotFound) {
		return found, ErrSessionNotFound
	} else if res.Error != nil {
		return found, res.Error
	} else if !rnd.IsSessionID(found.ID) {
		return found, fmt.Errorf("%w %s", ErrSessionIdInvalid, clean.LogQuote(found.ID))
	}

	return found, nil
}

// FlushSessionCache resets session and WebDAV authentication caches.
func FlushSessionCache() {
	authCacheState.Lock()
	defer authCacheState.Unlock()

	authCacheState.version++
	authCacheState.flushed = authCacheState.version
	clear(authCacheState.users)
	clear(authCacheState.deleted)
	sessionCache.Flush()
	webDAVUserCache.Flush()
}

// FlushUserSessionCache evicts cached sessions and WebDAV credentials for one user.
// Persisted credentials and other users' cache entries are left unchanged.
func FlushUserSessionCache(userUID string) {
	if userUID == "" {
		return
	}

	authCacheState.Lock()
	defer authCacheState.Unlock()

	authCacheState.version++
	authCacheState.users[userUID] = authCacheState.version

	for key, item := range sessionCache.Items() {
		if sess, ok := item.Object.(*Session); ok && sess != nil && sess.UserUID == userUID {
			sessionCache.Delete(key)
		}
	}

	for key, item := range webDAVUserCache.Items() {
		if user, ok := item.Object.(*User); ok && user != nil && user.UserUID == userUID {
			webDAVUserCache.Delete(key)
		}
	}
}

// CacheSession adds a session to the cache if its ID is valid.
func CacheSession(s *Session, d time.Duration) {
	if s == nil {
		return
	} else if !rnd.IsSessionID(s.ID) {
		return
	}

	authCacheState.Lock()
	defer authCacheState.Unlock()

	if s.cacheGeneration == nil {
		// Unbound database records may be cached before their user is resolved.
		if s.user != nil {
			return
		}
		s.cacheGeneration = &AuthCacheGeneration{version: authCacheState.version, at: time.Now()}
	}
	if !s.cacheGeneration.valid(s.UserUID) || s.cacheGeneration.sessionDeleted(s.ID) {
		return
	}

	if d == 0 {
		d = SessionCacheDuration
	}

	// Register the preview token only for an active account, a link visitor, or a session without an account.
	if s.PreviewToken != "" && ((s.user == nil && (s.UserUID == "" || s.UserUID == Visitor.UserUID)) || (s.user != nil && !s.user.isInactive())) {
		PreviewToken.Set(s.ID, s.PreviewToken)
	}

	sessionCache.Set(s.ID, s, d)
}
