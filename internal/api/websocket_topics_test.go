package api

import (
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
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
