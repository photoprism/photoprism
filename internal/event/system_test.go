package event

import (
	"io"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/pkg/clean"
)

type systemTestLogger struct {
	*logrus.Logger
	mu      sync.Mutex
	entries []logEntry
}

type logEntry struct {
	level logrus.Level
	args  []any
}

func newSystemTestLogger() *systemTestLogger {
	logger := logrus.New()
	logger.SetOutput(io.Discard)

	return &systemTestLogger{Logger: logger}
}

func (l *systemTestLogger) Log(level logrus.Level, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entryArgs := append([]any(nil), args...)
	l.entries = append(l.entries, logEntry{level: level, args: entryArgs})
}

func (l *systemTestLogger) lastEntry() (logEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) == 0 {
		return logEntry{}, false
	}

	return l.entries[len(l.entries)-1], true
}

func (l *systemTestLogger) entryCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return len(l.entries)
}

func TestSystemLoggingFunctions(t *testing.T) {
	tests := []struct {
		name  string
		level logrus.Level
		call  func(ev []string, args ...any)
	}{
		{name: "Info", level: logrus.InfoLevel, call: func(ev []string, args ...any) { SystemInfo(ev, args...) }},
		{name: "Warn", level: logrus.WarnLevel, call: func(ev []string, args ...any) { SystemWarn(ev, args...) }},
		{name: "Debug", level: logrus.DebugLevel, call: func(ev []string, args ...any) { SystemDebug(ev, args...) }},
		{name: "Error", level: logrus.ErrorLevel, call: func(ev []string, args ...any) { SystemError(ev, args...) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := newSystemTestLogger()
			orig := SystemLog
			SystemLog = logger
			t.Cleanup(func() { SystemLog = orig })

			events := []string{"config", "database", "register %s"}
			args := []any{"failed"}
			expectedMessage := Format(events, args...)
			topic := "system.log." + tt.level.String()

			subscription := Subscribe(topic)
			t.Cleanup(func() { Unsubscribe(subscription) })

			tt.call(events, args...)

			var msg Message
			select {
			case msg = <-subscription.Receiver:
			case <-time.After(100 * time.Millisecond):
				t.Fatalf("timeout waiting for %s event", topic)
			}

			require.Equal(t, topic, msg.Name)
			require.Equal(t, tt.level.String(), msg.Fields["level"])
			require.Equal(t, expectedMessage, msg.Fields["message"])

			require.IsType(t, time.Time{}, msg.Fields["time"])
			timeValue := msg.Fields["time"].(time.Time)
			assert.False(t, timeValue.IsZero())

			entry, ok := logger.lastEntry()
			require.True(t, ok)
			assert.Equal(t, tt.level, entry.level)
			require.Len(t, entry.args, 1)
			// The first segment becomes the log prefix; args fill the rest.
			assert.Equal(t, "config: "+Format(events[1:], args...), entry.args[0])
		})
	}
}

func TestSystemLogPrefix(t *testing.T) {
	tests := []struct {
		name     string
		events   []string
		args     []any
		expected string
	}{
		{name: "SingleSegment", events: []string{"something happened"}, expected: SystemPrefix + "something happened"},
		{name: "MultipleSegments", events: []string{"config", "database", "connect"}, expected: "config: database › connect"},
		{name: "MultipleSegmentsWithArgs", events: []string{"config", "database", "register", "%s"}, args: []any{"boom"}, expected: "config: database › register › boom"},
		// The leading segment is rendered outside Format, so it is folded on this path too.
		{name: "LeadingSegmentSeparator", events: []string{"config" + string(clean.FieldSep), "connect"}, expected: "config?: connect"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := newSystemTestLogger()
			orig := SystemLog
			SystemLog = logger
			t.Cleanup(func() { SystemLog = orig })

			SystemInfo(tt.events, tt.args...)

			entry, ok := logger.lastEntry()
			require.True(t, ok)
			require.Len(t, entry.args, 1)
			assert.Equal(t, tt.expected, entry.args[0])
		})
	}
}

func TestSystemSkipsEmptyEvents(t *testing.T) {
	logger := newSystemTestLogger()
	orig := SystemLog
	SystemLog = logger
	defer func() { SystemLog = orig }()

	topic := "system.log." + logrus.InfoLevel.String()
	subscription := Subscribe(topic)
	defer Unsubscribe(subscription)

	System(logrus.InfoLevel, nil)
	System(logrus.InfoLevel, []string{})
	SystemInfo(nil)

	assert.Equal(t, 0, logger.entryCount())

	select {
	case msg := <-subscription.Receiver:
		t.Fatalf("unexpected message received: %#v", msg)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestSystemPublishesWithoutLogger(t *testing.T) {
	orig := SystemLog
	SystemLog = nil
	defer func() { SystemLog = orig }()

	events := []string{"maintenance"}
	expectedMessage := Format(events)
	topic := "system.log." + logrus.InfoLevel.String()

	subscription := Subscribe(topic)
	defer Unsubscribe(subscription)

	System(logrus.InfoLevel, events)

	var msg Message
	select {
	case msg = <-subscription.Receiver:
	case <-time.After(100 * time.Millisecond):
		t.Fatalf("timeout waiting for %s event", topic)
	}

	require.Equal(t, topic, msg.Name)
	require.Equal(t, logrus.InfoLevel.String(), msg.Fields["level"])
	require.Equal(t, expectedMessage, msg.Fields["message"])

	require.IsType(t, time.Time{}, msg.Fields["time"])
	timeValue := msg.Fields["time"].(time.Time)
	assert.False(t, timeValue.IsZero())
}

func TestSystemWarnSometimes(t *testing.T) {
	ev := []string{"api", "preview", "requests arrive without a session cookie"}

	capture := func(t *testing.T) *systemTestLogger {
		t.Helper()

		logger := newSystemTestLogger()
		orig := SystemLog
		SystemLog = logger
		t.Cleanup(func() { SystemLog = orig })

		return logger
	}

	t.Run("WarnsOncePerInterval", func(t *testing.T) {
		logger := capture(t)
		s := &rate.Sometimes{Interval: time.Hour}

		SystemWarnSometimes(s, ev)
		SystemWarnSometimes(s, ev)

		require.Equal(t, 2, logger.entryCount())
		assert.Equal(t, logrus.WarnLevel, logger.entries[0].level)
		assert.Equal(t, logrus.DebugLevel, logger.entries[1].level)
		assert.Equal(t, logger.entries[0].args, logger.entries[1].args)
	})
	t.Run("WarnsAgainAfterInterval", func(t *testing.T) {
		logger := capture(t)
		s := &rate.Sometimes{Interval: time.Millisecond}

		SystemWarnSometimes(s, ev)
		time.Sleep(5 * time.Millisecond)
		SystemWarnSometimes(s, ev)

		require.Equal(t, 2, logger.entryCount())
		assert.Equal(t, logrus.WarnLevel, logger.entries[1].level)
	})
	t.Run("NilLogsAtDebugLevel", func(t *testing.T) {
		logger := capture(t)

		SystemWarnSometimes(nil, ev)

		entry, ok := logger.lastEntry()
		require.True(t, ok)
		assert.Equal(t, logrus.DebugLevel, entry.level)
	})
}

func TestSystemErrorSometimes(t *testing.T) {
	ev := []string{"places", "find locations for query %s", "%s"}

	capture := func(t *testing.T) *systemTestLogger {
		t.Helper()

		logger := newSystemTestLogger()
		orig := SystemLog
		SystemLog = logger
		t.Cleanup(func() { SystemLog = orig })

		return logger
	}

	t.Run("ErrorOncePerInterval", func(t *testing.T) {
		logger := capture(t)
		s := &rate.Sometimes{Interval: time.Hour}

		SystemErrorSometimes(s, ev, "berlin", "timeout")
		SystemErrorSometimes(s, ev, "berlin", "timeout")

		require.Equal(t, 2, logger.entryCount())
		assert.Equal(t, logrus.ErrorLevel, logger.entries[0].level)
		assert.Equal(t, logrus.DebugLevel, logger.entries[1].level)
		assert.Equal(t, logger.entries[0].args, logger.entries[1].args)
	})
	t.Run("ErrorAgainAfterInterval", func(t *testing.T) {
		logger := capture(t)
		s := &rate.Sometimes{Interval: time.Millisecond}

		SystemErrorSometimes(s, ev, "berlin", "timeout")
		time.Sleep(5 * time.Millisecond)
		SystemErrorSometimes(s, ev, "berlin", "timeout")

		require.Equal(t, 2, logger.entryCount())
		assert.Equal(t, logrus.ErrorLevel, logger.entries[1].level)
	})
	t.Run("NilLogsAtDebugLevel", func(t *testing.T) {
		logger := capture(t)

		SystemErrorSometimes(nil, ev, "berlin", "timeout")

		entry, ok := logger.lastEntry()
		require.True(t, ok)
		assert.Equal(t, logrus.DebugLevel, entry.level)
	})
}
