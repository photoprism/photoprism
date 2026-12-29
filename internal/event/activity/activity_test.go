package activity

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/log/status"
)

func TestMain(m *testing.M) {
	event.SystemLog = logrus.StandardLogger()
	logrus.SetLevel(logrus.WarnLevel)
	m.Run()
}

// receive returns the events that are reported until the test ends.
func receive(t *testing.T) *[]Event {
	t.Helper()

	result := &[]Event{}

	SetRecorder(func(e Event) { *result = append(*result, e) })
	t.Cleanup(func() { SetRecorder(nil) })

	return result
}

// testEntry returns an entry whose path contains name.
func testEntry(name string) Entry {
	return Entry{
		Actor:   Actor{UserUID: "uqxetse3cy5eo9z2", UserName: "alice", Source: SourceWeb},
		Channel: ChannelUpload,
		Action:  ActionUpload,
		Outcome: status.Succeeded,
		Path:    name,
		Targets: []Target{{UID: "ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "before-value", New: "after-value"}}}},
	}
}

func TestSetRecorder(t *testing.T) {
	login := event.SessionEvent{Action: event.SessionLogin, Outcome: status.Succeeded, Record: event.SessionRecord{UserUID: "uqxetse3cy5eo9z2"}}

	t.Run("Off", func(t *testing.T) {
		assert.False(t, Enabled())
		assert.False(t, event.SessionsRecorded())
		assert.NotPanics(t, func() { Record(testEntry("off")) })
	})
	t.Run("On", func(t *testing.T) {
		events := receive(t)

		assert.True(t, Enabled())
		Record(testEntry("on"))
		event.SessionInfo(login)
		require.Len(t, *events, 2)
		assert.Equal(t, "on", (*events)[0].Path)
		assert.Equal(t, []any{ChannelSession, ActionLogin}, []any{(*events)[1].Channel, (*events)[1].Action})
	})
	t.Run("Replaced", func(t *testing.T) {
		// Only the last one receives sign-ins and other actions, and each of them once.
		first, second := receive(t), receive(t)

		event.SessionInfo(login)
		Record(testEntry("second"))
		assert.Empty(t, *first)
		assert.Len(t, *second, 2)
	})
	t.Run("Removed", func(t *testing.T) {
		events := receive(t)

		SetRecorder(nil)
		assert.False(t, Enabled())
		assert.False(t, event.SessionsRecorded())
		event.SessionInfo(login)
		Record(testEntry("removed"))
		assert.Empty(t, *events)
	})
}

func TestRecord(t *testing.T) {
	t.Run("Waits", func(t *testing.T) {
		// A command may end right after it has reported an action.
		done := false

		SetRecorder(func(Event) { done = true })
		t.Cleanup(func() { SetRecorder(nil) })
		Record(testEntry("waits"))
		assert.True(t, done)
	})
	t.Run("Panic", func(t *testing.T) {
		logger, hook := logtest.NewNullLogger()
		previous := event.SystemLog
		event.SystemLog = logger
		t.Cleanup(func() { event.SystemLog = previous })

		SetRecorder(func(Event) { panic("test") })
		t.Cleanup(func() { SetRecorder(nil) })

		assert.NotPanics(t, func() { Record(testEntry("panic")) })
		require.Len(t, hook.AllEntries(), 1)
		assert.Contains(t, hook.LastEntry().Message, "failed to record upload/upload")
		assert.NotContains(t, hook.LastEntry().Message, "after-value")
	})
}

// TestDependencies checks that packages below the database can report actions.
func TestDependencies(t *testing.T) {
	output, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	require.NoError(t, err, string(output))

	deps := strings.Fields(string(output))

	assert.Contains(t, deps, "github.com/photoprism/photoprism/internal/event")

	for _, name := range deps {
		assert.NotContains(t, name, "photoprism/internal/entity")
		assert.NotContains(t, name, "photoprism/internal/auth/audit")
	}
}

func TestSessionReasons(t *testing.T) {
	assert.True(t, sessionReasons[authn.ErrInvalidPassword.Error()])
	assert.False(t, sessionReasons["duplicate entry"])
}
