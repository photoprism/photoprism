package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// deliveryUser returns a user value with the given role and UID, as the connection map holds one.
func deliveryUser(role acl.Role, uid string) entity.User {
	return entity.User{UserUID: uid, UserName: "delivery-" + role.String(), UserRole: role.String()}
}

func TestWsRelease(t *testing.T) {
	const connId = "connection-under-release"

	t.Run("EveryMap", func(t *testing.T) {
		wsAuth.mutex.Lock()
		wsAuth.sid[connId] = "sid"
		wsAuth.rid[connId] = "rid"
		wsAuth.user[connId] = deliveryUser(acl.RoleAdmin, "us6sg6bxpogaaba1")
		wsAuth.client[connId] = wsClientRole{Role: acl.RoleInstance, Present: true}
		wsAuth.scope[connId] = wsScope{acl.ChannelPhotos: false}
		wsAuth.mutex.Unlock()

		wsRelease(connId)

		wsAuth.mutex.RLock()
		defer wsAuth.mutex.RUnlock()

		assert.NotContains(t, wsAuth.sid, connId)
		assert.NotContains(t, wsAuth.rid, connId)
		assert.NotContains(t, wsAuth.user, connId)
		assert.NotContains(t, wsAuth.client, connId)
		assert.NotContains(t, wsAuth.scope, connId)
	})
	t.Run("UnknownConnection", func(t *testing.T) {
		assert.NotPanics(t, func() { wsRelease("connection-never-opened") })
	})
}

func TestWsSessionClient(t *testing.T) {
	t.Run("NilSession", func(t *testing.T) {
		assert.Equal(t, wsClientRole{}, wsSessionClient(nil))
	})
	t.Run("UserSession", func(t *testing.T) {
		sess := (&entity.Session{}).SetUser(entity.UserFixtures.Pointer("alice"))
		assert.Equal(t, wsClientRole{}, wsSessionClient(sess))
	})
	t.Run("AppPassword", func(t *testing.T) {
		// An app password belongs to a client or an agent rather than to a person at a browser. It
		// records no client of its own, so it takes the default client role.
		sess := entity.NewClientSession("app", 3600, "*", authn.GrantPassword, entity.UserFixtures.Pointer("alice"))

		require.False(t, sess.HasClient())
		assert.Equal(t, wsClientRole{Role: acl.RoleClient, Present: true}, wsSessionClient(sess))
	})
	t.Run("AccessToken", func(t *testing.T) {
		sess := entity.NewClientSession("token", 3600, "*", authn.GrantClientCredentials, nil)

		assert.Equal(t, wsClientRole{Role: acl.RoleClient, Present: true}, wsSessionClient(sess))
	})
	t.Run("RegisteredClientWithTheDefaultRole", func(t *testing.T) {
		client := &entity.Client{
			ClientUID:    rnd.GenerateUID(entity.ClientUID),
			ClientName:   "default-role",
			ClientRole:   acl.RoleClient.String(),
			AuthProvider: authn.ProviderClient.String(),
			AuthMethod:   authn.MethodOAuth2.String(),
		}

		assert.Equal(t, wsClientRole{Role: acl.RoleClient, Present: true}, wsSessionClient((&entity.Session{}).SetClient(client)))
	})
	t.Run("ClientWithAnotherProvider", func(t *testing.T) {
		// The provider decides, and reading the role rewrites it from the client record, so the two are
		// read in that order. Here the record names a provider that is not a client one, and the REST
		// handlers read the session the same way.
		client := &entity.Client{
			ClientUID:    rnd.GenerateUID(entity.ClientUID),
			ClientName:   "provider-test",
			ClientRole:   acl.RoleInstance.String(),
			AuthProvider: authn.ProviderLocal.String(),
			AuthMethod:   authn.MethodOAuth2.String(),
		}
		sess := (&entity.Session{}).SetClient(client)

		require.False(t, sess.IsClient())
		assert.Equal(t, wsClientRole{}, wsSessionClient(sess))
	})
}

func TestWsDelivery(t *testing.T) {
	const (
		userUID   = "us6sg6bxpogaaba1"
		sessionID = "sessionidfordelivery"
	)

	admin := deliveryUser(acl.RoleAdmin, userUID)
	guest := deliveryUser(acl.RoleGuest, userUID)

	t.Run("UserSessionReceivesItsChannels", func(t *testing.T) {
		// A session with no client of its own is decided by the account role alone, which is what an
		// ordinary browser login is.
		ev, ok := wsDelivery("log.info", sessionID, admin, wsClientRole{}, nil)
		assert.Equal(t, "log.info", ev)
		assert.True(t, ok)
	})
	t.Run("RegisteredClientReceivesNothing", func(t *testing.T) {
		// Clients and agents read through the REST API, so a client session receives no events at all -
		// including under the admin role, which an operator assigns to lift a client's other limits.
		for _, role := range []acl.Role{acl.RoleClient, acl.RoleAdmin, acl.RoleInstance, acl.RoleService, acl.RolePortal} {
			_, ok := wsDelivery("log.info", sessionID, admin, wsClientRole{Role: role, Present: true}, nil)
			assert.False(t, ok, "role %s", role)
		}
	})
	t.Run("InstanceClientForAdminAccount", func(t *testing.T) {
		for _, topic := range []string{"log.info", "log.error", "audit.log.info", "notify.info", "index.updated"} {
			_, ok := wsDelivery(topic, sessionID, admin, wsClientRole{Role: acl.RoleInstance, Present: true}, nil)
			assert.False(t, ok, "topic %s", topic)
		}
	})
	t.Run("ServiceClientForAdminAccount", func(t *testing.T) {
		for _, topic := range []string{"log.info", "audit.log.info", "photos.updated"} {
			_, ok := wsDelivery(topic, sessionID, admin, wsClientRole{Role: acl.RoleService, Present: true}, nil)
			assert.False(t, ok, "topic %s", topic)
		}
	})
	t.Run("ClientWithAnUnlistedRole", func(t *testing.T) {
		// A client role this edition does not list resolves to no role at all. The session still
		// authenticates a client, which is what decides.
		_, ok := wsDelivery("log.info", sessionID, admin, wsClientRole{Present: true}, nil)
		assert.False(t, ok)
	})
	t.Run("NarrowAccountLimitsItsOwnSession", func(t *testing.T) {
		// A narrow account is held to its own role, with no client involved.
		_, ok := wsDelivery("log.info", sessionID, guest, wsClientRole{}, nil)
		assert.False(t, ok)
	})
	t.Run("AddressedUserTopic", func(t *testing.T) {
		ev, ok := wsDelivery("user."+userUID+".albums.updated", sessionID, guest, wsClientRole{}, nil)
		assert.Equal(t, "albums.updated", ev)
		assert.True(t, ok)
	})
	t.Run("AddressedUserTopicRefusedForInstanceClient", func(t *testing.T) {
		ev, ok := wsDelivery("user."+userUID+".albums.updated", sessionID, guest, wsClientRole{Role: acl.RoleInstance, Present: true}, nil)
		assert.Equal(t, "albums.updated", ev)
		assert.False(t, ok)
	})
	t.Run("AddressedUserTopicOfAnotherAccount", func(t *testing.T) {
		_, ok := wsDelivery("user.us6sg6bxpogaaba2.albums.updated", sessionID, guest, wsClientRole{}, nil)
		assert.False(t, ok)
	})
	t.Run("AddressedSessionTopic", func(t *testing.T) {
		ev, ok := wsDelivery("session."+sessionID+".albums.updated", sessionID, guest, wsClientRole{}, nil)
		assert.Equal(t, "albums.updated", ev)
		assert.True(t, ok)
	})
	t.Run("AddressedSessionTopicRefusedForInstanceClient", func(t *testing.T) {
		_, ok := wsDelivery("session."+sessionID+".albums.updated", sessionID, guest, wsClientRole{Role: acl.RoleInstance, Present: true}, nil)
		assert.False(t, ok)
	})
	t.Run("AddressedSessionTopicOfAnotherSession", func(t *testing.T) {
		_, ok := wsDelivery("session.othersessionid.albums.updated", sessionID, guest, wsClientRole{}, nil)
		assert.False(t, ok)
	})
	t.Run("FourPartTopicFromTheChannelTable", func(t *testing.T) {
		// An admin reaches a four-part topic through the channel in its third segment, without the
		// address matching.
		ev, ok := wsDelivery("user.us6sg6bxpogaaba2.albums.updated", sessionID, admin, wsClientRole{}, nil)
		assert.Equal(t, "albums.updated", ev)
		assert.True(t, ok)
	})
	t.Run("FourPartTopicRefusedForInstanceClientOfAdminAccount", func(t *testing.T) {
		// The account reaches the channel named in the third segment, which is the arm a client session
		// would otherwise be delivered through.
		_, ok := wsDelivery("user.us6sg6bxpogaaba2.albums.updated", sessionID, admin, wsClientRole{Role: acl.RoleInstance, Present: true}, nil)
		assert.False(t, ok)
	})
	t.Run("ThreePartTopicDelivered", func(t *testing.T) {
		// The level-tagged audit topics Pro and Portal forward take the same arm as a two-part topic.
		ev, ok := wsDelivery("audit.log.info", sessionID, admin, wsClientRole{}, nil)
		assert.Equal(t, "audit.log.info", ev)
		assert.True(t, ok)
	})
	t.Run("UnknownTopicShape", func(t *testing.T) {
		for _, topic := range []string{"", "log", "user.uid.albums.updated.extra"} {
			_, ok := wsDelivery(topic, sessionID, admin, wsClientRole{}, nil)
			assert.False(t, ok, "topic %q", topic)
		}
	})
	t.Run("UnknownUserReceivesNothing", func(t *testing.T) {
		for _, topic := range []string{"log.info", "photos.updated", "user." + userUID + ".albums.updated"} {
			_, ok := wsDelivery(topic, sessionID, entity.UnknownUser, wsClientRole{}, nil)
			assert.False(t, ok, "topic %s", topic)
		}
	})
	t.Run("ScopeRestrictsChannels", func(t *testing.T) {
		scope := wsSessionScope(&entity.Session{AuthScope: "cluster config passcode password sessions settings users"})
		for _, topic := range []string{"config.updated", "audit.log.info", "notify.info", "count.photos", "user." + userUID + ".notify.info"} {
			_, ok := wsDelivery(topic, sessionID, admin, wsClientRole{}, scope)
			assert.True(t, ok, "topic %s", topic)
		}
		for _, topic := range []string{"photos.updated", "albums.created", "labels.updated", "subjects.updated", "countries.created", "index.indexing", "import.file", "upload.saved", "log.info", "sync.completed", "user." + userUID + ".albums.updated", "custom.topic", "user." + userUID + ".custom.updated"} {
			_, ok := wsDelivery(topic, sessionID, admin, wsClientRole{}, scope)
			assert.False(t, ok, "topic %s", topic)
		}
	})
	t.Run("ScopeChecksAction", func(t *testing.T) {
		_, ok := wsDelivery("audit.log.info", sessionID, admin, wsClientRole{}, wsSessionScope(&entity.Session{AuthScope: "read sessions"}))
		assert.False(t, ok)
	})
	t.Run("ScopeKeepsRoleCheck", func(t *testing.T) {
		_, ok := wsDelivery("log.info", sessionID, guest, wsClientRole{}, wsSessionScope(&entity.Session{AuthScope: "logs"}))
		assert.False(t, ok)
	})
}

func TestWsSessionScope(t *testing.T) {
	t.Run("Unrestricted", func(t *testing.T) {
		assert.Nil(t, wsSessionScope(nil))
		assert.Nil(t, wsSessionScope(&entity.Session{}))
		assert.Nil(t, wsSessionScope(&entity.Session{AuthScope: "*"}))
	})
	t.Run("ResourceList", func(t *testing.T) {
		scope := wsSessionScope(&entity.Session{AuthScope: "cluster config passcode password sessions settings users"})
		require.Len(t, scope, len(acl.ChannelScopes))
		assert.True(t, scope[acl.ChannelConfig])
		assert.True(t, scope[acl.ChannelAudit])
		assert.False(t, scope[acl.ChannelPhotos])
		assert.False(t, scope[acl.ChannelIndex])
		assert.False(t, scope[acl.ChannelUpload])
		assert.False(t, scope[acl.ChannelLog])
	})
	t.Run("Read", func(t *testing.T) {
		scope := wsSessionScope(&entity.Session{AuthScope: "read"})
		require.Len(t, scope, len(acl.ChannelScopes))
		for channel, permitted := range scope {
			assert.Equal(t, channel != acl.ChannelAudit, permitted, "channel %s", channel)
		}
	})
	t.Run("ReadResource", func(t *testing.T) {
		scope := wsSessionScope(&entity.Session{AuthScope: "read photos"})
		assert.True(t, scope[acl.ChannelPhotos])
		assert.True(t, scope[acl.ChannelIndex])
		assert.False(t, scope[acl.ChannelAlbums])
	})
	t.Run("WriteResource", func(t *testing.T) {
		scope := wsSessionScope(&entity.Session{AuthScope: "write photos"})
		assert.False(t, scope[acl.ChannelPhotos])
		assert.False(t, scope[acl.ChannelIndex])
	})
}

func TestWsScope_Permits(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		assert.True(t, wsScope(nil).Permits(acl.ChannelPhotos))
	})
	t.Run("Restricted", func(t *testing.T) {
		scope := wsScope{acl.ChannelPhotos: false, acl.ChannelConfig: true}
		assert.False(t, scope.Permits(acl.ChannelPhotos))
		assert.True(t, scope.Permits(acl.ChannelConfig))
	})
	t.Run("EveryScope", func(t *testing.T) {
		scope := wsSessionScope(&entity.Session{AuthScope: "settings"})
		assert.True(t, scope.Permits(acl.ChannelNotify))
		assert.True(t, scope.Permits(acl.ChannelCount))
	})
	t.Run("NotListed", func(t *testing.T) {
		scope := wsSessionScope(&entity.Session{AuthScope: "settings"})
		assert.False(t, scope.Permits(acl.Resource("custom")))
		assert.True(t, wsScope(nil).Permits(acl.Resource("custom")))
	})
}

func TestWsPayload(t *testing.T) {
	fields := event.Data{"fileName": "users/other/2026/10/photo.jpg", "baseName": "photo.jpg"}
	t.Run("AdminReceivesFields", func(t *testing.T) {
		for _, topic := range []string{"index.indexing", "import.file", "upload.saved"} {
			assert.Equal(t, fields, wsPayload(topic, deliveryUser(acl.RoleAdmin, "us6sg6bxpogaaba1"), fields), topic)
		}
	})
	t.Run("RestrictedRoleReceivesEventOnly", func(t *testing.T) {
		for _, topic := range []string{"index.indexing", "index.completed", "import.file", "upload.saved"} {
			assert.Empty(t, wsPayload(topic, deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), fields), topic)
		}
	})
	t.Run("OtherChannelsUnchanged", func(t *testing.T) {
		for _, topic := range []string{"photos.updated", "notify.info", "config.updated", "indexed.custom"} {
			assert.Equal(t, fields, wsPayload(topic, deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), fields), topic)
		}
	})
	t.Run("AddressedProgressTopic", func(t *testing.T) {
		assert.Empty(t, wsPayload("user.us6sg6bxpogaaba2.index.indexing", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), fields))
		assert.Equal(t, fields, wsPayload("user.us6sg6bxpogaaba2.albums.updated", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), fields))
	})
	t.Run("NilFields", func(t *testing.T) {
		assert.Nil(t, wsPayload("photos.updated", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), nil))
		assert.NotNil(t, wsPayload("index.completed", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), nil))
	})
}

func TestWsPayload_Config(t *testing.T) {
	usage := config.Usage{FilesUsed: 1024, FilesUsedPct: 40, FilesFree: 2048, FilesFreePct: 60, FilesTotal: 3072, StorageLow: true, UsersUsedPct: 50, UsersFreePct: 50}
	cfg := &config.ClientConfig{Usage: usage}
	fields := event.Data{"config": cfg}

	t.Run("Admin", func(t *testing.T) {
		result := wsPayload("config.updated", deliveryUser(acl.RoleAdmin, "us6sg6bxpogaaba1"), fields)
		assert.Same(t, cfg, result["config"])
	})
	t.Run("Guest", func(t *testing.T) {
		result := wsPayload("config.updated", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), fields)
		restricted, ok := result["config"].(*config.ClientConfig)
		require.True(t, ok)
		assert.NotSame(t, cfg, restricted)
		assert.Equal(t, sessionUsage(usage, acl.RoleGuest), restricted.Usage)
		assert.Equal(t, uint64(0), restricted.Usage.FilesTotal)
		assert.Equal(t, usage, cfg.Usage)
		assert.Same(t, restricted, wsPayload("config.updated", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba3"), fields)["config"])
	})
	t.Run("AddressedTopic", func(t *testing.T) {
		result := wsPayload("user.us6sg6bxpogaaba2.config.updated", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), fields)
		restricted, ok := result["config"].(*config.ClientConfig)
		require.True(t, ok)
		assert.Equal(t, sessionUsage(usage, acl.RoleGuest), restricted.Usage)
	})
	t.Run("UnreadableConfig", func(t *testing.T) {
		unread := event.Data{"config": config.ClientConfig{Usage: usage}}
		assert.Empty(t, wsPayload("config.updated", deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2"), unread))
		assert.Equal(t, unread, wsPayload("config.updated", deliveryUser(acl.RoleAdmin, "us6sg6bxpogaaba1"), unread))
	})
	t.Run("Uploader", func(t *testing.T) {
		// A role that may upload keeps the storage figures, but not the seat figures without users view.
		role := acl.RoleGuest
		installGrant(t, acl.ResourcePhotos, role, acl.Grant{acl.ActionUpload: true})
		installGrant(t, acl.ResourceUsers, role, acl.Grant{})

		other := &config.ClientConfig{Usage: usage}
		require.NotEqual(t, usage, sessionUsage(usage, role))
		result := wsPayload("config.updated", deliveryUser(role, "us6sg6bxpogaaba2"), event.Data{"config": other})
		restricted, ok := result["config"].(*config.ClientConfig)
		require.True(t, ok)
		assert.Equal(t, sessionUsage(usage, role), restricted.Usage)
		assert.Equal(t, uint64(3072), restricted.Usage.FilesTotal)
		assert.Equal(t, -1, restricted.Usage.UsersUsedPct)
	})
}

// installGrant replaces the grant of a role on a resource until the test ends.
func installGrant(t *testing.T, resource acl.Resource, role acl.Role, grant acl.Grant) {
	t.Helper()
	prev, found := acl.Rules[resource][role]
	acl.Rules[resource][role] = grant
	t.Cleanup(func() {
		if found {
			acl.Rules[resource][role] = prev
		} else {
			delete(acl.Rules[resource], role)
		}
	})
}

// sessionUsage returns the usage figures the session config of a role shows.
func sessionUsage(usage config.Usage, role acl.Role) config.Usage {
	return (&config.ClientConfig{Usage: usage}).ApplyACL(acl.Rules, role).Usage
}

func TestWsOutgoing(t *testing.T) {
	fields := event.Data{"fileName": "users/other/2026/10/photo.jpg"}
	admin := deliveryUser(acl.RoleAdmin, "us6sg6bxpogaaba1")
	guest := deliveryUser(acl.RoleGuest, "us6sg6bxpogaaba2")
	t.Run("AdminReceivesFields", func(t *testing.T) {
		ev, data, ok := wsOutgoing("index.indexing", "sid", admin, wsClientRole{}, nil, fields)

		assert.True(t, ok)
		assert.Equal(t, "index.indexing", ev)
		assert.Equal(t, fields, data)
	})
	t.Run("AddressedEventWithoutProgressFields", func(t *testing.T) {
		ev, data, ok := wsOutgoing("user.us6sg6bxpogaaba2.index.indexing", "sid", guest, wsClientRole{}, nil, fields)

		assert.True(t, ok)
		assert.Equal(t, "index.indexing", ev)
		assert.Empty(t, data)
	})
	t.Run("AddressedEventKeepsOtherFields", func(t *testing.T) {
		ev, data, ok := wsOutgoing("user.us6sg6bxpogaaba2.albums.updated", "sid", guest, wsClientRole{}, nil, fields)

		assert.True(t, ok)
		assert.Equal(t, "albums.updated", ev)
		assert.Equal(t, fields, data)
	})
	t.Run("NotDelivered", func(t *testing.T) {
		_, data, ok := wsOutgoing("log.info", "sid", guest, wsClientRole{}, nil, fields)

		assert.False(t, ok)
		assert.Nil(t, data)
	})
	t.Run("ClientSession", func(t *testing.T) {
		_, data, ok := wsOutgoing("index.indexing", "sid", admin, wsClientRole{Role: acl.RoleClient, Present: true}, nil, fields)

		assert.False(t, ok)
		assert.Nil(t, data)
	})
}
