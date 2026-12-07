package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/authn"
)

// newWebDAVClientSession returns an unsaved client session with the role, bound to the account.
func newWebDAVClientSession(t *testing.T, role acl.Role, user *entity.User) *entity.Session {
	t.Helper()

	// Editions register the contributor role for clients; CE does not, so the test swaps in a copy that does.
	if _, ok := acl.ClientRoles[role.String()]; !ok {
		prev := acl.ClientRoles
		roles := make(acl.RoleStrings, len(prev)+1)
		for k, v := range prev {
			roles[k] = v
		}
		roles[role.String()] = role
		acl.ClientRoles = roles
		t.Cleanup(func() { acl.ClientRoles = prev })
	}

	s := &entity.Session{AuthProvider: authn.ProviderAccessToken.String(), AuthMethod: authn.MethodJWT.String(), AuthIssuer: role.String() + ":test"}
	s.SetUser(user)
	require.Equal(t, role, s.GetClientRole())

	return s
}

func TestWebDAVClientUnconfined(t *testing.T) {
	admin := &entity.User{UserUID: "uqxetse3cy5eo9z2", UserName: "webdav-admin", UserRole: acl.RoleAdmin.String()}
	confined := &entity.User{UserUID: "uqxc08w3d0ej2283", UserName: "webdav-confined", UserRole: acl.RoleAdmin.String(), BasePath: "mybox"}

	t.Run("ContributorWithoutBaseFolder", func(t *testing.T) {
		assert.True(t, webDAVClientUnconfined(newWebDAVClientSession(t, acl.RoleContributor, admin)))
	})
	t.Run("ContributorWithBaseFolder", func(t *testing.T) {
		assert.False(t, webDAVClientUnconfined(newWebDAVClientSession(t, acl.RoleContributor, confined)))
	})
	t.Run("ClientRole", func(t *testing.T) {
		assert.False(t, webDAVClientUnconfined(newWebDAVClientSession(t, acl.RoleClient, admin)))
	})
	t.Run("AccountSession", func(t *testing.T) {
		s := &entity.Session{}
		s.SetUser(admin)
		assert.False(t, webDAVClientUnconfined(s))
		assert.False(t, webDAVClientUnconfined(nil))
	})
}
