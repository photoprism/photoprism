package mcp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/oauth"
)

func TestToolAccess_Scopes(t *testing.T) {
	t.Run("ResourceOnly", func(t *testing.T) {
		assert.Equal(t, []string{"mcp", "labels"}, ToolAccess{Resource: acl.ResourceLabels, Action: acl.ActionSearch}.Scopes())
	})
	t.Run("Details", func(t *testing.T) {
		access := ToolAccess{Resource: acl.ResourcePhotos, Action: acl.ActionView, Details: []string{"people", "places"}}
		assert.Equal(t, []string{"mcp", "photos", "people", "places"}, access.Scopes())
	})
	t.Run("Static", func(t *testing.T) {
		assert.Equal(t, []string{"mcp"}, staticAccess.Scopes())
	})
}

func TestCollectionTypeScopes(t *testing.T) {
	assert.Equal(t, []string{"albums", "folders", "moments", "calendar", "places"}, collectionTypeScopes())
}

func TestMediaDetailScopes(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		assert.Equal(t, []string{"people", "albums", "folders", "moments", "calendar", "places"}, mediaDetailScopes())
	})
	t.Run("Extra", func(t *testing.T) {
		assert.Equal(t, []string{"people", "albums", "folders", "moments", "calendar", "places", "labels"}, mediaDetailScopes(acl.ResourcePlaces, acl.ResourceLabels))
	})
}

func TestScopeUsed(t *testing.T) {
	t.Run("Used", func(t *testing.T) {
		for _, scope := range []string{"mcp", "photos", "albums", "folders", "moments", "calendar", "places", "people", "labels"} {
			assert.True(t, ScopeUsed(scope), scope)
		}
	})
	t.Run("Unused", func(t *testing.T) {
		for _, scope := range []string{"videos", "favorites", "cameras", "lenses", "files", "", "unknown"} {
			assert.False(t, ScopeUsed(scope), scope)
		}
	})
}

func TestLibraryScopes(t *testing.T) {
	// Start from no declarations, so the result depends on the registration libraryScopes performs itself.
	toolAccessMu.Lock()
	saved := toolAccess
	toolAccess = make(map[string]ToolAccess)
	toolAccessMu.Unlock()
	t.Cleanup(func() {
		toolAccessMu.Lock()
		toolAccess = saved
		toolAccessMu.Unlock()
	})

	// The consent page has a label for each of these scopes (scopeLabel in frontend/src/page/auth/consent.vue, pinned
	// by frontend/tests/vitest/page/auth/consent.test.js), so change both lists together.
	expected := map[string]struct{}{}
	for _, scope := range []string{"mcp", "photos", "albums", "folders", "moments", "calendar", "places", "people", "labels"} {
		expected[scope] = struct{}{}
	}

	assert.Equal(t, expected, libraryScopes())
}

// TestScopeUsed_AppScopes checks that apps can request every scope the library tools declare.
func TestScopeUsed_AppScopes(t *testing.T) {
	used := usedScopes()
	require.NotEmpty(t, used)

	for scope := range used {
		assert.Contains(t, oauth.AppScopes, scope)
	}
}

func TestDeclaredScopes(t *testing.T) {
	const name = "test_declared_scopes_videos"

	declareTool(name, ToolAccess{Resource: acl.ResourceVideos, Action: acl.ActionSearch, Details: []string{"favorites"}})
	t.Cleanup(func() {
		toolAccessMu.Lock()
		delete(toolAccess, name)
		toolAccessMu.Unlock()
	})

	// A tool that declares a scope makes it count as used.
	scopes := declaredScopes([]string{name, "unknown_tool"})
	assert.Equal(t, map[string]struct{}{"mcp": {}, "videos": {}, "favorites": {}}, scopes)
}
