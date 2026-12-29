package acl

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRules_Audit checks that no role has a permission for audit events, which only other editions grant.
func TestRules_Audit(t *testing.T) {
	roles := []Role{
		RoleDefault, RoleClusterAdmin, RoleAdmin, RoleManager, RoleUser, RoleContributor, RoleAuditor, RoleViewer,
		RoleGuest, RoleVisitor, RoleInstance, RoleService, RolePortal, RoleClient, RoleNone,
	}

	perms := Permissions{
		FullAccess, AccessShared, AccessLibrary, AccessPrivate, AccessArchived, AccessOwn, AccessAll, ActionUse,
		ActionSearch, ActionView, ActionUpload, ActionCreate, ActionUpdate, ActionUpdateOwn, ActionDownload,
		ActionShare, ActionDelete, ActionRate, ActionReact, ActionPublish, ActionSubscribe, ActionAudit,
		ActionManage, ActionManageOwn,
	}

	for _, names := range []RoleStrings{UserRoles, ClientRoles} {
		for _, role := range names {
			assert.Contains(t, roles, role)
		}
	}

	for _, role := range roles {
		for _, perm := range perms {
			assert.False(t, Rules.Allow(ResourceAudit, role, perm), "%s: %s", role, perm)
		}
	}

	// A positive control, as the row would otherwise fall back to ResourceDefault.
	assert.True(t, Rules.Allow(ResourceDefault, RoleAdmin, FullAccess))
}

// TestRules_EveryResourceListed checks that every resource has its own row, except those that may fall back to
// ResourceDefault, so that a new resource must be classified before it reaches admins.
func TestRules_EveryResourceListed(t *testing.T) {
	fallback := []Resource{}

	for _, res := range ResourceNames {
		_, found := Rules[res]
		assert.Equal(t, !slices.Contains(fallback, res), found, "resource %s", res)
	}
}
