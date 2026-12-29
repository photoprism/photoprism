package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

// TestClientCommands_Activity checks what the commands for clients, app passwords, and sessions record.
func TestClientCommands_Activity(t *testing.T) {
	reopenConnection()
	log := activitytest.Start(t)

	// run runs a command and returns its only entry and its output.
	run := func(t *testing.T, cmd *cli.Command, args ...string) (activitytest.Event, string) {
		t.Helper()

		output, err := RunWithTestContext(cmd, append([]string{cmd.Name}, args...))
		require.NoError(t, err)
		reopenConnection()

		events := log.Events()
		require.Len(t, events, 1, "events: %v", activitytest.Names(events))
		assert.Equal(t, "cli", events[0].Source)

		return events[0], output
	}

	t.Run("Clients", func(t *testing.T) {
		e, _ := run(t, ClientsAddCommand, "--name=Activity Test", "--scope=metrics", "--secret=xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0f")
		assert.Equal(t, []any{"account/client", "create", "Activity Test"}, []any{e.Channel + "/" + e.Action, e.Values["op"], e.Values["client"]})
		assert.NotContains(t, e.JSON(), "xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0f")

		var uid string

		for target := range e.Targets {
			uid = target
		}

		require.NotNil(t, entity.FindClientByUID(uid))

		e, _ = run(t, ClientsModCommand, "--disable", uid)
		assert.Equal(t, map[string]any{"AuthEnabled": map[string]any{"changed": true}}, e.Targets[uid])
		e, _ = run(t, ClientsRemoveCommand, "--yes", "--purge", uid)
		assert.Equal(t, []any{"delete", "Activity Test"}, []any{e.Values["op"], e.Values["client"]})
	})
	t.Run("AppPassword", func(t *testing.T) {
		alice := entity.FindUserByName("alice")
		e, _ := run(t, AuthAddCommand, "--name=Activity Phone", "--scope=webdav", "alice")
		assert.Equal(t, []any{"account/client", "create", "alice", "Activity Phone", "webdav", alice.UserUID},
			[]any{e.Channel + "/" + e.Action, e.Values["op"], e.Values["name"], e.Values["client"], e.Values["scope"], e.OwnerUID})

		sess := entity.FindSessionByRefID(e.Values["session"].(string))
		require.NotNil(t, sess)
		assert.NotContains(t, e.JSON(), sess.ID)

		e, _ = run(t, AuthRemoveCommand, "--yes", sess.RefID)
		assert.Equal(t, []any{"account/client", "delete", "Activity Phone"}, []any{e.Channel + "/" + e.Action, e.Values["op"], e.Values["client"]})
	})
	t.Run("WebSession", func(t *testing.T) {
		alice := entity.FindUserByName("alice")
		sess := entity.NewSession(3600, 0).SetUser(alice)
		require.NoError(t, sess.Create())
		e, _ := run(t, AuthRemoveCommand, "--yes", sess.RefID)
		assert.Equal(t, []any{"session/logout", alice.UserUID, sess.RefID}, []any{e.Channel + "/" + e.Action, e.OwnerUID, e.Values["session"]})
	})
}

func TestRecordAccessReset(t *testing.T) {
	reopenConnection()
	log := activitytest.Start(t)
	recordAccessReset("sessions", countRows(entity.UnscopedDb(), &entity.Session{}))
	events := log.Events()
	require.Equal(t, []string{"account/client"}, activitytest.Names(events))
	assert.Equal(t, "reset", events[0].Values["op"])
	assert.Equal(t, "sessions", events[0].Values["kind"])
	assert.Positive(t, events[0].Values["count"])
}
