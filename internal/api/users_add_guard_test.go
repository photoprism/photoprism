package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newDeletedGuardUser creates a deleted local account with the password and super admin flag, and removes it after the test.
func newDeletedGuardUser(t *testing.T, superAdmin bool) *entity.User {
	t.Helper()

	name := "guard-" + rnd.Base36(8)
	require.NoError(t, entity.AddUser(form.User{UserName: name, UserRole: acl.RoleAdmin.String(), AuthProvider: authn.ProviderLocal.String(), Password: "GuardPassword123!", SuperAdmin: superAdmin}))

	m := entity.FindUserByName(name)
	require.NotNil(t, m)
	t.Cleanup(func() {
		_ = entity.UnscopedDb().Delete(&entity.Password{}, "uid = ?", m.UserUID).Error
		_ = entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", m.UserUID).Error
	})
	require.NoError(t, m.Delete())

	restored, held := entity.FindRestorableUser(name)
	require.True(t, held)
	require.NotNil(t, restored)

	return restored
}

// newDeletedGuardOidcUser creates a deleted oidc account with an auth id and no password, and removes it after the test.
func newDeletedGuardOidcUser(t *testing.T) *entity.User {
	t.Helper()

	name := "guard-" + rnd.Base36(8)
	require.NoError(t, entity.AddUser(form.User{UserName: name, UserRole: acl.RoleAdmin.String(), AuthProvider: authn.ProviderOIDC.String(), AuthID: rnd.UUID()}))

	m := entity.FindUserByName(name)
	require.NotNil(t, m)
	t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", m.UserUID).Error })
	require.NoError(t, m.Delete())

	restored, held := entity.FindRestorableUser(name)
	require.True(t, held)
	require.NotNil(t, restored)

	return restored
}

func TestAbortUserRestore(t *testing.T) {
	const password = "GuardPassword123!"

	admin := entity.SessionFixtures.Pointer("bob")
	superAdmin := entity.SessionFixtures.Pointer("alice")
	clusterJWT := &entity.Session{GrantType: authn.GrantJwtBearer.String(), AuthScope: "cluster users"}

	t.Run("AdminKeepsCredentials", func(t *testing.T) {
		m := newDeletedGuardOidcUser(t)
		c, _ := guardTestContext()
		assert.False(t, AbortUserRestore(c, admin, m, form.User{UserName: m.UserName, AuthProvider: "oidc"}))
		assert.False(t, c.IsAborted())
	})
	t.Run("AdminOtherCredentials", func(t *testing.T) {
		m := newDeletedGuardUser(t, false)

		for _, frm := range []form.User{
			{UserName: m.UserName, AuthProvider: "local", Password: password},
			{UserName: m.UserName, AuthProvider: "local", Password: "OtherPassword123!"},
			{UserName: m.UserName, AuthProvider: "oidc"},
		} {
			hook := captureAuditLog(t)
			c, w := guardTestContext()
			assert.True(t, AbortUserRestore(c, admin, m, frm), frm.AuthProvider)
			assert.Equal(t, http.StatusForbidden, w.Code)
			require.Len(t, hook.AllEntries(), 1)
			assert.Regexp(t, `^audit: \S+ › session \S* › user › '`+m.UserName+`' › restore with other credentials › denied$`, hook.LastEntry().Message)
		}
	})
	t.Run("AdminOtherAuthID", func(t *testing.T) {
		m := newDeletedGuardOidcUser(t)
		c, w := guardTestContext()
		assert.True(t, AbortUserRestore(c, admin, m, form.User{UserName: m.UserName, AuthProvider: "oidc", AuthID: rnd.UUID()}))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
	t.Run("AdminOtherCredentialsOfSuperAdmin", func(t *testing.T) {
		m := newDeletedGuardUser(t, true)
		c, w := guardTestContext()
		assert.True(t, AbortUserRestore(c, admin, m, form.User{UserName: m.UserName, AuthProvider: "local", Password: "OtherPassword123!"}))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
	t.Run("AdminKeepsCredentialsOfSuperAdmin", func(t *testing.T) {
		m := newDeletedGuardUser(t, true)
		hook := captureAuditLog(t)
		c, w := guardTestContext()
		assert.True(t, AbortUserRestore(c, admin, m, form.User{UserName: m.UserName, AuthProvider: m.AuthProvider}))
		assert.Equal(t, http.StatusForbidden, w.Code)
		require.Len(t, hook.AllEntries(), 1)
		assert.Regexp(t, `^audit: \S+ › session \S* › user › '`+m.UserName+`' › restore super admin › denied$`, hook.LastEntry().Message)
	})
	t.Run("SuperAdminOtherCredentials", func(t *testing.T) {
		m := newDeletedGuardUser(t, true)
		c, _ := guardTestContext()
		assert.False(t, AbortUserRestore(c, superAdmin, m, form.User{UserName: m.UserName, AuthProvider: "oidc", Password: "OtherPassword123!"}))
		assert.False(t, c.IsAborted())
	})
	t.Run("ClusterJWTOtherCredentials", func(t *testing.T) {
		m := newDeletedGuardUser(t, true)
		c, _ := guardTestContext()
		assert.False(t, AbortUserRestore(c, clusterJWT, m, form.User{UserName: m.UserName, AuthProvider: "local", Password: "OtherPassword123!"}))
		assert.False(t, c.IsAborted())
	})
	t.Run("NilUser", func(t *testing.T) {
		c, _ := guardTestContext()
		assert.False(t, AbortUserRestore(c, admin, nil, form.User{Password: "OtherPassword123!"}))
	})
	t.Run("NilSession", func(t *testing.T) {
		m := newDeletedGuardUser(t, false)
		c, w := guardTestContext()
		assert.True(t, AbortUserRestore(c, nil, m, form.User{UserName: m.UserName, AuthProvider: "local", Password: "OtherPassword123!"}))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}

func TestAbortSuperAdminRestore(t *testing.T) {
	admin := entity.SessionFixtures.Pointer("bob")
	superAdmin := entity.SessionFixtures.Pointer("alice")
	clusterJWT := &entity.Session{GrantType: authn.GrantJwtBearer.String(), AuthScope: "cluster users"}

	t.Run("AdminRestoresSuperAdmin", func(t *testing.T) {
		c, w := guardTestContext()
		assert.True(t, abortSuperAdminRestore(c, admin, newDeletedGuardUser(t, true)))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
	t.Run("AdminRestoresAdmin", func(t *testing.T) {
		c, _ := guardTestContext()
		assert.False(t, abortSuperAdminRestore(c, admin, newDeletedGuardUser(t, false)))
		assert.False(t, c.IsAborted())
	})
	t.Run("SuperAdminRestoresSuperAdmin", func(t *testing.T) {
		c, _ := guardTestContext()
		assert.False(t, abortSuperAdminRestore(c, superAdmin, newDeletedGuardUser(t, true)))
	})
	t.Run("ClusterJWTRestoresSuperAdmin", func(t *testing.T) {
		c, _ := guardTestContext()
		assert.False(t, abortSuperAdminRestore(c, clusterJWT, newDeletedGuardUser(t, true)))
	})
	t.Run("NilSession", func(t *testing.T) {
		c, w := guardTestContext()
		assert.True(t, abortSuperAdminRestore(c, nil, newDeletedGuardUser(t, true)))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
	t.Run("NilUser", func(t *testing.T) {
		c, _ := guardTestContext()
		assert.False(t, abortSuperAdminRestore(c, admin, nil))
	})
}
