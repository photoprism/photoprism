package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

// TestConfig_RecordAdminAccount checks that the password which MigrateDb sets for the admin account is recorded, at once
// by a command and after recording has started by a server.
func TestConfig_RecordAdminAccount(t *testing.T) {
	c := TestConfig()
	require.NotEmpty(t, c.AdminPassword())
	log := activitytest.Start(t)

	password := entity.FindPassword(entity.Admin.UserUID)
	require.NotNil(t, password)
	t.Cleanup(func() {
		c.SetStarting(false)
		require.NoError(t, password.Save())
	})

	// check compares the entry about the password.
	check := func(t *testing.T) {
		e := log.One(activity.ChannelAccount, activity.ActionPassword)
		assert.Equal(t, []string{"system", "", entity.Admin.UserUID}, []string{e.Source, e.UserUID, e.OwnerUID})
		assert.Equal(t, map[string]any{"Password": map[string]any{"changed": true}}, e.Targets[entity.Admin.UserUID])
		assert.NotContains(t, e.JSON(), c.AdminPassword())
	}

	t.Run("Unchanged", func(t *testing.T) {
		require.NoError(t, c.MigrateDb(false, nil))
		assert.Empty(t, log.Events())
	})
	t.Run("Command", func(t *testing.T) {
		require.NoError(t, entity.FindPassword(entity.Admin.UserUID).Delete())
		require.NoError(t, c.MigrateDb(false, nil))
		check(t)
	})
	t.Run("Server", func(t *testing.T) {
		c.SetStarting(true)
		require.NoError(t, entity.FindPassword(entity.Admin.UserUID).Delete())
		require.NoError(t, c.MigrateDb(false, nil))
		assert.Empty(t, log.Events(), "recording has not started")
		c.RecordAdminAccount()
		check(t)
		c.RecordAdminAccount()
		assert.Empty(t, log.Events())
	})
}
