package api

import (
	"maps"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestWebsocketTopicsExcludeSystem(t *testing.T) {
	// Operator-only detail, including server paths, is reported on the system channel
	// because no client subscribes to it. Two properties keep that true.
	t.Run("NoSubscription", func(t *testing.T) {
		for _, topic := range WebsocketTopics {
			require.False(t, strings.HasPrefix(topic, string(acl.ChannelSystem)+"."),
				"websocket topic %q would forward the system channel to clients", topic)
		}
	})
	t.Run("NoDelivery", func(t *testing.T) {
		h := event.NewHub()
		sub := h.NonBlockingSubscribe(10, WebsocketTopics...)

		for _, topic := range []string{"system.log.error", "system.log.warning", "system.log.info", "system.cluster.error"} {
			h.Publish(event.Message{Name: topic})
		}

		require.Empty(t, sub.Receiver, "a websocket topic matches the system channel")

		h.Publish(event.Message{Name: "log.error"})
		require.Len(t, sub.Receiver, 1, "positive control: log.error is forwarded")
	})
	t.Run("NoHooks", func(t *testing.T) {
		// A hook on the system logger would republish its entries as "log.*", which is
		// subscribed. The ordinary logger carries one by design.
		systemLog, ok := event.SystemLog.(*logrus.Logger)
		require.True(t, ok)
		require.Empty(t, systemLog.Hooks)
	})
}

func TestAppendWebsocketTopics(t *testing.T) {
	original := append([]string(nil), WebsocketTopics...)

	t.Cleanup(func() {
		WebsocketTopics = original
	})

	AppendWebsocketTopics("audit.log.*", "custom.topic")

	require.Len(t, WebsocketTopics, len(original)+2)
	require.Contains(t, WebsocketTopics, "audit.log.*")
	require.Contains(t, WebsocketTopics, "custom.topic")
}

func TestWebsocketTopicsScoped(t *testing.T) {
	// A session with a scope receives no channel acl.ChannelScopes does not list, so every forwarded
	// channel must be listed; addressed user and session topics are checked by their third segment.
	for _, topic := range WebsocketTopics {
		ch := strings.Split(topic, ".")

		if len(ch) == 4 && (acl.ChannelUser.Equal(ch[0]) || acl.ChannelSession.Equal(ch[0])) {
			continue
		}

		_, listed := acl.ChannelScopes[acl.Resource(ch[0])]
		assert.True(t, listed, "websocket topic %q is not listed in acl.ChannelScopes", topic)
	}
}

// appendAuditTopics adds the topics of the audit log, as extensions do.
func appendAuditTopics(t *testing.T) {
	t.Helper()

	original := append([]string(nil), WebsocketTopics...)
	t.Cleanup(func() { WebsocketTopics = original })
	AppendWebsocketTopics("audit.log.*", audit.StatusEvent)
}

func TestWsTopics(t *testing.T) {
	appendAuditTopics(t)

	assert.Equal(t, WebsocketTopics, wsTopics(false))
	assert.Equal(t, WebsocketTopics[:len(WebsocketTopics)-2], wsTopics(true))
	assert.Contains(t, wsTopics(true), "log.info")
	assert.Contains(t, WebsocketTopics, "audit.log.*", "the list itself is unchanged")
}

// TestWebSocket_AuditTopics checks that audit messages require a sign-in, while log messages are also sent in public mode.
func TestWebSocket_AuditTopics(t *testing.T) {
	app, router, conf := NewApiTest()
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	appendAuditTopics(t)
	WebSocket(router)

	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)

	// receives reports whether an audit message arrives before a log message that is sent after it.
	receives := func(t *testing.T, authToken string) (found bool) {
		t.Helper()

		conn := wsConnect(t, srv, authToken)
		marker := rnd.UUID()
		event.Publish("audit.log.info", event.Data{"message": "audit " + marker})
		event.Publish("log.info", event.Data{"message": "log " + marker})

		for {
			_, raw, err := conn.ReadMessage()
			require.NoError(t, err)

			if strings.Contains(string(raw), "audit "+marker) {
				found = true
			} else if strings.Contains(string(raw), "log "+marker) {
				return found
			}
		}
	}

	t.Run("Admin", func(t *testing.T) {
		conf.SetAuthMode(config.AuthModePasswd)
		assert.True(t, receives(t, AuthenticateAdmin(app, router)))
	})
	t.Run("Public", func(t *testing.T) {
		conf.SetAuthMode(config.AuthModePublic)
		assert.False(t, receives(t, ""))
	})
}

// TestWebSocket_RecordingStatus checks that a new connection receives the status of the recording only with permission.
func TestWebSocket_RecordingStatus(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	WebSocket(router)

	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)

	events := acl.Events
	t.Cleanup(func() { acl.Events = events })
	acl.Events = maps.Clone(events)
	acl.Events[acl.ChannelRecording] = acl.Roles{acl.RoleAdmin: acl.GrantSubscribeAll}

	// statuses returns those a new connection receives before the client config that follows when it signs in again.
	statuses := func(t *testing.T, authToken string) (found []any) {
		t.Helper()

		conn := wsConnect(t, srv, authToken)
		require.NoError(t, conn.WriteJSON(map[string]string{"session": authToken}))

		for {
			var msg struct {
				Event string         `json:"event"`
				Data  map[string]any `json:"data"`
			}

			require.NoError(t, conn.ReadJSON(&msg))

			switch msg.Event {
			case audit.StatusEvent:
				assert.Len(t, msg.Data, 1)
				found = append(found, msg.Data["recording"])
			case "config.updated":
				return found
			}
		}
	}

	admin := AuthenticateAdmin(app, router)
	assert.Empty(t, statuses(t, admin), "recording is off")
	activitytest.Start(t)
	assert.Empty(t, statuses(t, admin), "no extension has added the topic")
	appendAuditTopics(t)
	assert.Equal(t, []any{true}, statuses(t, admin))

	user := entity.UserFixtures.Get("guest")
	sess := entity.NewSession(3600, 0).SetUser(&user)
	require.NoError(t, sess.Create())
	t.Cleanup(func() { _ = sess.Delete() })
	assert.Empty(t, statuses(t, sess.AuthToken()), "without permission")

	conf.SetAuthMode(config.AuthModePublic)
	assert.Empty(t, statuses(t, ""), "public mode")
}
