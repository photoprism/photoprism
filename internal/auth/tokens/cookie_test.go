package tokens

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/rnd"
)

// withCookieKey configures the cookie signer for a test and restores it afterward.
func withCookieKey(t *testing.T, key []byte) {
	t.Helper()
	orig := *Cookie
	Cookie.Key = key
	t.Cleanup(func() { *Cookie = orig })
}

func TestSignSessionCookie(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		withCookieKey(t, make([]byte, KeyLen))
		sid := rnd.SessionID(rnd.AuthToken())
		expires := time.Now().Add(time.Hour).Unix()
		value := SignSessionCookie(sid, expires)
		assert.True(t, strings.HasPrefix(value, sid+"."+strconv.FormatInt(expires, 10)+"."))
		assert.Len(t, value, 108)
		id, ok := VerifySessionCookie(value)
		assert.True(t, ok)
		assert.Equal(t, sid, id)
	})
	t.Run("InvalidSessionID", func(t *testing.T) {
		withCookieKey(t, make([]byte, KeyLen))
		assert.Equal(t, "", SignSessionCookie("abc", time.Now().Add(time.Hour).Unix()))
	})
	t.Run("Unconfigured", func(t *testing.T) {
		withCookieKey(t, nil)
		assert.Equal(t, "", SignSessionCookie(rnd.SessionID(rnd.AuthToken()), time.Now().Add(time.Hour).Unix()))
	})
}

func TestVerifySessionCookie(t *testing.T) {
	sid := rnd.SessionID(rnd.AuthToken())
	expires := time.Now().Add(time.Hour).Unix()

	t.Run("Tampered", func(t *testing.T) {
		withCookieKey(t, make([]byte, KeyLen))
		value := SignSessionCookie(sid, expires)
		other := rnd.SessionID(rnd.AuthToken())
		_, ok := VerifySessionCookie(other + value[len(sid):])
		assert.False(t, ok, "session ID changed")
		_, ok = VerifySessionCookie(sid + "." + strconv.FormatInt(expires+1, 10) + value[len(sid)+1+len(strconv.FormatInt(expires, 10)):])
		assert.False(t, ok, "expiry changed")
		last := "0"
		if strings.HasSuffix(value, last) {
			last = "1"
		}
		_, ok = VerifySessionCookie(value[:len(value)-1] + last)
		assert.False(t, ok, "mac changed")
		_, ok = VerifySessionCookie(sid)
		assert.False(t, ok, "unsigned session ID")
	})
	t.Run("Expired", func(t *testing.T) {
		withCookieKey(t, make([]byte, KeyLen))
		_, ok := VerifySessionCookie(SignSessionCookie(sid, time.Now().Add(-time.Second).Unix()))
		assert.False(t, ok)
	})
	t.Run("OtherKey", func(t *testing.T) {
		withCookieKey(t, make([]byte, KeyLen))
		value := SignSessionCookie(sid, expires)
		Cookie.Key = []byte(strings.Repeat("k", KeyLen))
		_, ok := VerifySessionCookie(value)
		assert.False(t, ok)
	})
	t.Run("OtherPurpose", func(t *testing.T) {
		key := make([]byte, KeyLen)
		withCookieKey(t, key)
		withOAuthKey(t, key)
		_, ok := VerifySessionCookie(OAuth.SignValue(PurposeRefresh, sid, expires))
		assert.False(t, ok, "refresh token")
		_, ok = VerifySessionCookie(SignCode(sid, time.Unix(expires, 0)))
		assert.False(t, ok, "authorization code")
		assert.ErrorIs(t, VerifyCode(SignSessionCookie(sid, expires)), ErrInvalidValue)
		_, err := VerifyRefresh(SignSessionCookie(sid, expires))
		assert.ErrorIs(t, err, ErrInvalidValue)
	})
	t.Run("Unconfigured", func(t *testing.T) {
		withCookieKey(t, make([]byte, KeyLen))
		value := SignSessionCookie(sid, expires)
		Cookie.Key = nil
		_, ok := VerifySessionCookie(value)
		assert.False(t, ok)
	})
}
