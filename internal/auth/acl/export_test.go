package acl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestScopePermitsExport(t *testing.T) {
	for scope, want := range map[string]bool{
		"":               true,
		"*":              true,
		"photos":         true,
		"photos read":    true,
		"albums photos":  true,
		"files":          false,
		"read":           false,
		"* photos:false": false,
		"photos:false":   false,
		"webdav":         false,
	} {
		assert.Equal(t, want, ScopePermitsExport(scope), scope)
	}
}

func TestExportPermissions(t *testing.T) {
	assert.Equal(t, Permissions{AccessAll, ActionDownload}, ExportPermissions)
	assert.True(t, Rules.AllowAll(ResourcePhotos, RoleAdmin, ExportPermissions))
	assert.False(t, Rules.AllowAll(ResourcePhotos, RoleVisitor, ExportPermissions))
}
