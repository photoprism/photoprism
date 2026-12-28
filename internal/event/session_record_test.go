package event

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetSessionRecorder(t *testing.T) {
	prev := SetSessionRecorder(nil)
	t.Cleanup(func() { SetSessionRecorder(prev) })
	useSessionLoggers(t, true, logrus.InfoLevel, logrus.InfoLevel)

	assert.False(t, SessionsRecorded())
	SessionInfo(SessionEvent{Action: SessionLogin, Record: SessionRecord{UserUID: "uqxetse3cy5eo9z2"}})

	var events []SessionEvent
	var levels []logrus.Level

	assert.Nil(t, SetSessionRecorder(func(e SessionEvent, level logrus.Level) {
		events, levels = append(events, e), append(levels, level)
	}))
	assert.True(t, SessionsRecorded())

	user := SessionEvent{UserName: "alice", Action: SessionLogin, Record: SessionRecord{UserUID: "uqxetse3cy5eo9z2"}}
	client := SessionEvent{Action: SessionLogin, Record: SessionRecord{ClientUID: "cs5cpu17n6gj2qo5"}}

	SessionWarn(user)
	SessionInfo(client)
	SessionWarn(failedLogin) // Neither account nor client.

	require.Len(t, events, 2)
	RecordSession(user, logrus.InfoLevel)
	require.Len(t, events, 3)
	assert.Equal(t, logrus.InfoLevel, levels[2])
	events, levels = events[:2], levels[:2]
	assert.Equal(t, []SessionEvent{user, client}, events)
	assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.InfoLevel}, levels)
	assert.NotNil(t, SetSessionRecorder(nil))
}

func TestSessionRecord_Empty(t *testing.T) {
	assert.True(t, SessionRecord{UserName: "alice", Endpoint: "POST /api/v1/session"}.Empty())
	assert.False(t, SessionRecord{UserUID: "uqxetse3cy5eo9z2"}.Empty())
	assert.False(t, SessionRecord{ClientUID: "cs5cpu17n6gj2qo5"}.Empty())
}
