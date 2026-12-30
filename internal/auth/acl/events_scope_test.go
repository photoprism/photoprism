package acl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChannelScopes(t *testing.T) {
	t.Run("SameName", func(t *testing.T) {
		assert.Equal(t, ChannelScope{ResourcePhotos, ActionSubscribe}, ChannelScopes[ChannelPhotos])
	})
	t.Run("RestResource", func(t *testing.T) {
		for channel, expected := range map[Resource]ChannelScope{
			ChannelIndex:     {ResourcePhotos, ActionSubscribe},
			ChannelImport:    {ResourceFiles, ActionSubscribe},
			ChannelUpload:    {ResourceFiles, ActionSubscribe},
			ChannelSubjects:  {ResourcePeople, ActionSubscribe},
			ChannelCountries: {ResourcePlaces, ActionSubscribe},
			ChannelLog:       {ResourceLogs, ActionSubscribe},
			ChannelAudit:     {ResourceSessions, ActionAudit},
			ChannelRecording: {ResourceAudit, ActionView},
			ChannelSync:      {ResourceServices, ActionSubscribe},
		} {
			assert.Equal(t, expected, ChannelScopes[channel], "channel %s", channel)
		}
	})
	t.Run("EveryScope", func(t *testing.T) {
		for _, channel := range []Resource{ChannelNotify, ChannelCount} {
			scope, listed := ChannelScopes[channel]
			assert.True(t, listed, "channel %s", channel)
			assert.Empty(t, scope.Resource, "channel %s", channel)
		}
	})
	t.Run("NotListed", func(t *testing.T) {
		for _, channel := range []Resource{ChannelUser, ChannelSession, ChannelSystem, ChannelInstance, Resource("")} {
			_, listed := ChannelScopes[channel]
			assert.False(t, listed, "channel %s", channel)
		}
	})
}

func TestChannelScope_Permits(t *testing.T) {
	audit := ChannelScopes[ChannelAudit]
	t.Run("Resource", func(t *testing.T) {
		assert.True(t, audit.Permits(ScopeAttr("sessions")))
		assert.False(t, audit.Permits(ScopeAttr("photos")))
	})
	t.Run("Action", func(t *testing.T) {
		assert.False(t, audit.Permits(ScopeAttr("read sessions")))
		assert.False(t, audit.Permits(ScopeAttr("read")))
		assert.True(t, ChannelScopes[ChannelPhotos].Permits(ScopeAttr("read photos")))
		assert.False(t, ChannelScopes[ChannelPhotos].Permits(ScopeAttr("write photos")))
	})
	t.Run("EveryScope", func(t *testing.T) {
		assert.True(t, ChannelScopes[ChannelNotify].Permits(ScopeAttr("photos")))
		assert.True(t, ChannelScope{}.Permits(nil))
	})
}
