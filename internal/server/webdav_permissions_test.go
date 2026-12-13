package server

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// TestWebDAVMethodPermissions checks the shared method classification.
func TestWebDAVMethodPermissions(t *testing.T) {
	for _, tc := range []struct {
		method string
		perms  acl.Permissions
		write  bool
	}{
		{"GET", acl.Permissions{acl.ActionDownload}, false},
		{"HEAD", acl.Permissions{acl.ActionDownload}, false},
		{"POST", acl.Permissions{acl.ActionDownload}, false},
		{"PROPFIND", acl.Permissions{acl.ActionView}, false},
		{"PUT", acl.Permissions{acl.ActionUpload}, true},
		{"MKCOL", acl.Permissions{acl.ActionUpload}, true},
		{"MOVE", acl.Permissions{acl.ActionUpload}, true},
		{"COPY", acl.Permissions{acl.ActionDownload, acl.ActionUpdate}, true},
		{"DELETE", acl.Permissions{acl.ActionDelete}, true},
		{"PROPPATCH", acl.Permissions{acl.ActionUpdate}, true},
		{"LOCK", acl.Permissions{acl.ActionUpdate}, true},
		{"UNLOCK", acl.Permissions{acl.ActionUpdate}, true},
		{"OPTIONS", nil, false},
		{"PATCH", nil, false},
		{"UNKNOWN", nil, false},
	} {
		t.Run(tc.method, func(t *testing.T) {
			assert.Equal(t, tc.perms, WebDAVMethodPermissions(tc.method))
			assert.Equal(t, tc.write, WebDAVWriteMethod(tc.method))
		})
	}
}

// TestWebDAVRequestPermits checks the explicit target-only upload probe exception.
func TestWebDAVRequestPermits(t *testing.T) {
	sess := entity.NewSession(3600, 0).SetUser(entity.UserFixtures.Pointer("alice"))
	sess.SetScope("write webdav")
	for _, tc := range []struct {
		name    string
		depth   []string
		allowed bool
	}{
		{"Target", []string{"0"}, true},
		{"Missing", nil, false},
		{"Children", []string{"1"}, false},
		{"Recursive", []string{"infinity"}, false},
		{"Invalid", []string{"00"}, false},
		{"Combined", []string{"0, 1"}, false},
		{"Repeated", []string{"0", "1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("PROPFIND", "/originals/", nil)
			r.Header["Depth"] = tc.depth
			assert.Equal(t, tc.allowed, WebDAVRequestPermits(sess, r))
		})
	}
	for _, scope := range []string{"photos", "read photos", "write photos"} {
		sess.SetScope(scope)
		r := httptest.NewRequest("PROPFIND", "/originals/", nil)
		r.Header.Set("Depth", "0")
		assert.False(t, WebDAVRequestPermits(sess, r))
	}
	assert.False(t, WebDAVRequestPermits(sess, nil))
}

// TestWebDAVRolePermits checks that a role needs every permission a method requires on the resource.
func TestWebDAVRolePermits(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		for _, method := range []string{header.MethodGet, header.MethodPut, header.MethodCopy, header.MethodDelete} {
			assert.True(t, WebDAVRolePermits(acl.ResourceWebDAV, acl.RoleAdmin, method), method)
			assert.True(t, WebDAVRolePermits(acl.ResourceFiles, acl.RoleAdmin, method), method)
		}
	})
	t.Run("Guest", func(t *testing.T) {
		assert.False(t, WebDAVRolePermits(acl.ResourceWebDAV, acl.RoleGuest, header.MethodGet))
		assert.False(t, WebDAVRolePermits(acl.ResourceFiles, acl.RoleGuest, header.MethodDelete))
	})
	t.Run("EveryPermission", func(t *testing.T) {
		// COPY requires download and update, so a role granted only one of them is refused.
		resource := acl.Resource("webdav-role-permits-test")
		acl.Rules[resource] = acl.Roles{acl.RoleUser: acl.Grant{acl.ActionDownload: true}}
		t.Cleanup(func() { delete(acl.Rules, resource) })
		assert.True(t, WebDAVRolePermits(resource, acl.RoleUser, header.MethodGet))
		assert.False(t, WebDAVRolePermits(resource, acl.RoleUser, header.MethodCopy))
	})
	t.Run("NoPermissionRequired", func(t *testing.T) {
		assert.True(t, WebDAVRolePermits(acl.ResourceWebDAV, acl.RoleGuest, header.MethodOptions))
		assert.False(t, acl.Rules.AllowAll(acl.ResourceWebDAV, acl.RoleAdmin, WebDAVMethodPermissions(header.MethodOptions)))
	})
}
