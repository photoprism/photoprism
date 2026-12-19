package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestConfig_SessionSettings(t *testing.T) {
	c := TestConfig()
	prevMode := c.AuthMode()
	c.SetAuthMode(AuthModePasswd)
	t.Cleanup(func() { c.SetAuthMode(prevMode) })

	t.Run("User", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("alice")
		want := sess.GetUser().Settings().ApplyTo(c.Settings().ApplyACL(acl.Rules, sess.GetUser().AclRole())).ApplyScope(sess.Scope())
		assert.Equal(t, want.Features, c.SessionSettings(sess).Features)
	})
	t.Run("NoUser", func(t *testing.T) {
		// A session without a user gets the settings of an account without a role, not the public settings.
		sess := &entity.Session{}
		require.True(t, sess.NoUser())
		require.False(t, sess.IsClient())
		settings := c.SessionSettings(sess)
		assert.Equal(t, c.Settings().ApplyACL(acl.Rules, acl.RoleNone).Features, settings.Features)
		assert.NotEqual(t, c.PublicSettings().Features, settings.Features)
	})
	t.Run("Public", func(t *testing.T) {
		c.SetAuthMode(AuthModePublic)
		t.Cleanup(func() { c.SetAuthMode(AuthModePasswd) })
		assert.Same(t, c.Settings(), c.SessionSettings(&entity.Session{}))
	})
}

func TestConfig_initSettings(t *testing.T) {
	// load initializes the settings of a new config with the given test mode and settings file content.
	load := func(t *testing.T, test bool, yaml string) bool {
		c := NewMinimalTestConfig(t.TempDir())
		c.options.Test = test
		c.settings = nil

		if yaml != "" {
			require.NoError(t, fs.MkdirAll(c.ConfigPath()))
			require.NoError(t, os.WriteFile(c.SettingsYaml(), []byte(yaml), fs.ModeConfigFile))
		} else {
			require.NoError(t, os.RemoveAll(c.SettingsYaml()))
		}

		c.initSettings()

		return c.Settings().UI.ReduceMotion
	}

	t.Run("TestMode", func(t *testing.T) {
		assert.True(t, load(t, true, ""))
		assert.True(t, load(t, true, "UI:\n  Scrollbar: true\n"))
	})
	t.Run("TestModeSavedValue", func(t *testing.T) {
		assert.False(t, load(t, true, "UI:\n  ReduceMotion: false\n"))
	})
	t.Run("Default", func(t *testing.T) {
		assert.False(t, load(t, false, ""))
		assert.True(t, load(t, false, "UI:\n  ReduceMotion: true\n"))
	})
}
