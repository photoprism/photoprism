package audit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event/activity"
)

func TestLogLost(t *testing.T) {
	t.Run("ManyTargets", func(t *testing.T) {
		hook := captureLog(t)
		e := testEntry("20\n26/\"file\".jpg")
		e.ClientName = "Sync App"
		e.Targets = nil

		for i := range 2*logTargets + 1 {
			e.Targets = append(e.Targets, activity.Target{UID: fmt.Sprintf("p%015d", i)})
		}

		logLost(errRefused, newItem(e))

		lines := logMessages(hook, "lost entry")

		require.Len(t, lines, 3)
		assert.Contains(t, lines[0], "Sync App")
		assert.Contains(t, lines[0], "p000000000000099")
		assert.Contains(t, lines[2], "p000000000000200")
		assert.NotContains(t, lines[0], "more")
	})
	t.Run("Fields", func(t *testing.T) {
		hook := captureLog(t)
		e := testEntry(strings.Repeat("a", 600) + "/${x} › 'file'.jpg")
		e.ClientName, e.ClientUID, e.ClientIP, e.SessionRef = "Sync cs5cpu17n6gj2qo5", "", "192.0.2.1", "sessabcdefgh"

		logLost(errRefused, newItem(e))

		lines := logMessages(hook, "lost entry")

		require.Len(t, lines, 1)
		assert.Contains(t, lines[0], "client 'Sync cs5cpu17n6gj2qo5' › '' › session 'sessabcdefgh' › ip '192.0.2.1'")
		assert.Contains(t, lines[0], "'uqxetse3cy5eo9z2'")
		assert.Contains(t, lines[0], "''file''.jpg'")
	})
	t.Run("NoTargets", func(t *testing.T) {
		hook := captureLog(t)
		logLost(errRefused, newItem(activity.Entry{Channel: activity.ChannelSession, Action: activity.ActionLogin}))
		assert.Len(t, logMessages(hook, "session/login"), 1)
	})
}

func TestUnavailable(t *testing.T) {
	assert.True(t, unavailable(unavailableError("no key in %s", "keys")))
	assert.True(t, unavailable(errLost))
	assert.False(t, unavailable(errRefused))
	assert.False(t, unavailable(nil))
	assert.EqualError(t, unavailableError("no %s", "key"), "recording is not possible: no key")
}
