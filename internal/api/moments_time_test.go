package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
)

func TestGetMomentsTime(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()
		GetMomentsTime(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/moments/time")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.LessOrEqual(t, gjson.Get(r.Body.String(), `#(Year=="2790").Count`).Int(), int64(2))
	})
	t.Run("Unauthenticated", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		GetMomentsTime(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/moments/time")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("ExperimentalDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		experimental := conf.Options().Experimental
		conf.Options().Experimental = false
		t.Cleanup(func() { conf.Options().Experimental = experimental })
		GetMomentsTime(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/moments/time")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
}

// TestGetMomentsTime_Access checks that the counts reach only sessions that may see the library,
// and that a restricted scope must include read access to the calendar.
func TestGetMomentsTime_Access(t *testing.T) {
	testentity.CleanupTestSaveSessions(t, "visitor")
	testentity.CleanupTestUsersClearLoginAt(t, 1)

	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	GetMomentsTime(router)

	session := func(t *testing.T, scope string, user *entity.User) string {
		return scopedSessionToken(t, conf, scope, user)
	}

	request := func(token string) int {
		return AuthenticatedRequest(app, http.MethodGet, "/api/v1/moments/time", token).Code
	}

	t.Run("Admin", func(t *testing.T) {
		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/moments/time", AuthenticateAdmin(t, app, router))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.True(t, gjson.Get(r.Body.String(), "#").Exists())
	})
	t.Run("Client", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, request(session(t, "calendar", nil)))
	})
	t.Run("Guest", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, request(session(t, "*", entity.UserFixtures.Pointer("guest"))))
	})
	t.Run("Visitor", func(t *testing.T) {
		visitor := entity.SessionFixtures.Get("visitor")
		assert.Equal(t, http.StatusForbidden, request(visitor.AuthToken()))
	})
	t.Run("ScopeRead", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, request(session(t, "calendar read", entity.UserFixtures.Pointer("alice"))))
	})
	t.Run("ScopeWrite", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, request(session(t, "calendar write", entity.UserFixtures.Pointer("alice"))))
	})
	t.Run("ScopeOtherResource", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, request(session(t, "photos", entity.UserFixtures.Pointer("alice"))))
	})
	t.Run("PrivateAccess", func(t *testing.T) {
		// With the Private feature disabled, only sessions that may see private pictures count them.
		private := conf.Settings().Features.Private
		conf.Settings().Features.Private = false
		t.Cleanup(func() { conf.Settings().Features.Private = private })

		role := acl.RoleGuest
		prev, found := acl.Rules[acl.ResourceCalendar][role]
		acl.Rules[acl.ResourceCalendar][role] = acl.Grant{acl.AccessLibrary: true, acl.ActionSearch: true}
		t.Cleanup(func() {
			if found {
				acl.Rules[acl.ResourceCalendar][role] = prev
			} else {
				delete(acl.Rules[acl.ResourceCalendar], role)
			}
		})

		total := func(token string) int64 {
			r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/moments/time", token)
			require.Equal(t, http.StatusOK, r.Code)
			var n int64
			for _, count := range gjson.Get(r.Body.String(), "#.PhotoCount").Array() {
				n += count.Int()
			}
			return n
		}

		all, err := query.MomentsTime(1, false)
		require.NoError(t, err)
		public, err := query.MomentsTime(1, true)
		require.NoError(t, err)
		require.Greater(t, momentsTotal(all), momentsTotal(public))

		assert.Equal(t, momentsTotal(all), total(session(t, "*", entity.UserFixtures.Pointer("alice"))))
		assert.Equal(t, momentsTotal(public), total(session(t, "*", entity.UserFixtures.Pointer("guest"))))
	})
	t.Run("LibraryWithoutSearch", func(t *testing.T) {
		// No built-in role sees the library without search access, so the test installs one.
		role := acl.RoleGuest
		prev, found := acl.Rules[acl.ResourceCalendar][role]
		acl.Rules[acl.ResourceCalendar][role] = acl.Grant{acl.AccessLibrary: true, acl.ActionView: true}
		t.Cleanup(func() {
			if found {
				acl.Rules[acl.ResourceCalendar][role] = prev
			} else {
				delete(acl.Rules[acl.ResourceCalendar], role)
			}
		})

		assert.Equal(t, http.StatusForbidden, request(session(t, "*", entity.UserFixtures.Pointer("guest"))))
	})
}

// momentsTotal returns the number of pictures counted in the moments.
func momentsTotal(moments query.Moments) (n int64) {
	for _, m := range moments {
		n += int64(m.PhotoCount)
	}

	return n
}
