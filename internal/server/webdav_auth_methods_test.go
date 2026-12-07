package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newWebDAVMethodsUser creates an account with WebDAV access and a password, and removes it after the test.
func newWebDAVMethodsUser(t *testing.T, role acl.Role, password string) *entity.User {
	t.Helper()

	m := entity.NewUser()
	m.UserName = "webdav-methods-" + rnd.Base36(6)
	m.UserRole = role.String()
	m.AuthProvider = authn.ProviderLocal.String()
	m.CanLogin = true
	m.WebDAV = true

	require.NoError(t, entity.Db().Create(m).Error)
	t.Cleanup(func() {
		entity.FlushSessionCache()
		if base := m.GetBasePath(); base != "" {
			_ = os.Remove(filepath.Join(get.Config().OriginalsPath(), base))
		}
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.Password{}, "uid = ?", m.UserUID).Error)
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID).Error)
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID).Error)
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", m.UserUID).Error)
	})
	require.NoError(t, m.SetPassword(password))

	return m
}

// TestWebDAVAuth_BasicAuthMethods checks that account credentials are admitted only for the methods the
// account's role grants on WebDAV, on the first request and while the credentials are cached.
func TestWebDAVAuth_BasicAuthMethods(t *testing.T) {
	conf := config.TestConfig()
	webdavHandler := WebDAVAuth(conf)

	// A role with upload access only, as contributors have in editions that register it.
	role := acl.RoleContributor
	if _, ok := acl.UserRoles[role.String()]; !ok {
		acl.UserRoles[role.String()] = role
		t.Cleanup(func() { delete(acl.UserRoles, role.String()) })
	}
	if _, ok := acl.Rules[acl.ResourceWebDAV][role]; !ok {
		acl.Rules[acl.ResourceWebDAV][role] = acl.GrantUploadAccess
		t.Cleanup(func() { delete(acl.Rules[acl.ResourceWebDAV], role) })
	}

	const password = "Webdav-Methods-123"

	contributor := newWebDAVMethodsUser(t, role, password)
	admin := newWebDAVMethodsUser(t, acl.RoleAdmin, password)

	// request sends a request with the method and returns the status the middleware leaves, or 0 if it neither
	// installed the account nor aborted the request.
	request := func(user *entity.User, method string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/originals/", nil)
		c.Request.SetBasicAuth(user.UserName, password)

		webdavHandler(c)

		if c.IsAborted() {
			assert.Empty(t, c.Writer.Header().Get("WWW-Authenticate"), method)
			assert.Nil(t, c.Value(gin.AuthUserKey), method)
			return c.Writer.Status()
		} else if installed, ok := c.Get(gin.AuthUserKey); !ok || installed.(*entity.User).UserUID != user.UserUID {
			return 0
		}

		return c.Writer.Status()
	}

	allowed := []string{header.MethodGet, header.MethodHead, header.MethodPropfind, header.MethodPut, header.MethodMkcol, header.MethodMove, http.MethodOptions}
	denied := []string{header.MethodDelete, header.MethodCopy, header.MethodProppatch, header.MethodLock, header.MethodUnlock}

	for _, warm := range []bool{false, true} {
		name := "Cold"
		if warm {
			name = "Warm"
		}

		t.Run(name, func(t *testing.T) {
			// Warm runs start from cached credentials for both accounts.
			if warm {
				require.Equal(t, http.StatusOK, request(contributor, header.MethodGet))
				require.Equal(t, http.StatusOK, request(admin, header.MethodGet))
			}

			for _, method := range allowed {
				if !warm {
					entity.FlushSessionCache()
				}
				assert.Equal(t, http.StatusOK, request(contributor, method), method)
			}
			for _, method := range denied {
				if !warm {
					entity.FlushSessionCache()
				}
				assert.Equal(t, http.StatusForbidden, request(contributor, method), method)
			}
			for _, method := range append(allowed, denied...) {
				if !warm {
					entity.FlushSessionCache()
				}
				assert.Equal(t, http.StatusOK, request(admin, method), method)
			}
		})
	}
}

// TestWebDAVAccountPermits checks the role grants required for request methods.
func TestWebDAVAccountPermits(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		admin := &entity.User{UserName: "admin", UserRole: acl.RoleAdmin.String()}
		assert.True(t, webDAVAccountPermits(admin, header.MethodDelete))
		assert.True(t, webDAVAccountPermits(admin, header.MethodPut))
	})
	t.Run("UploadAccess", func(t *testing.T) {
		role := acl.RoleContributor
		if _, ok := acl.Rules[acl.ResourceWebDAV][role]; !ok {
			acl.Rules[acl.ResourceWebDAV][role] = acl.GrantUploadAccess
			t.Cleanup(func() { delete(acl.Rules[acl.ResourceWebDAV], role) })
		}
		if _, ok := acl.UserRoles[role.String()]; !ok {
			acl.UserRoles[role.String()] = role
			t.Cleanup(func() { delete(acl.UserRoles, role.String()) })
		}
		contributor := &entity.User{UserName: "jane", UserRole: role.String()}
		assert.True(t, webDAVAccountPermits(contributor, header.MethodPut))
		assert.False(t, webDAVAccountPermits(contributor, header.MethodDelete))
		assert.True(t, webDAVAccountPermits(contributor, header.MethodOptions))
	})
	t.Run("NoWebDAVGrant", func(t *testing.T) {
		guest := &entity.User{UserName: "guest", UserRole: acl.RoleGuest.String()}
		assert.False(t, webDAVAccountPermits(guest, header.MethodGet))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, webDAVAccountPermits(nil, header.MethodGet))
	})
}

// TestWebDAVAbortMethodDenied checks that a refused method is answered without an authentication challenge.
func TestWebDAVAbortMethodDenied(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(header.MethodDelete, "/originals/", nil)

	webDAVAbortMethodDenied(c, "10.0.0.1", "jane")

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, c.Writer.Status())
	assert.Empty(t, c.Writer.Header().Get("WWW-Authenticate"))
}
