package activity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newTestClient creates a client and returns a function that lists the entries written since the last call.
func newTestClient(t *testing.T) (*entity.Client, func() []entity.AuditEvent) {
	t.Helper()

	createAccountTables(t)
	resetLog(t)
	Configure(testOptions(t))
	t.Cleanup(Disable)

	client, err := entity.AddClient(form.Client{ClientName: "Test " + rnd.Base36(8), AuthScope: "metrics"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Purge() })

	n := 0

	return client, func() (result []entity.AuditEvent) {
		result = findEvents(t)[n:]
		n += len(result)
		return result
	}
}

func TestClientFields(t *testing.T) {
	// Fails for a field that is not in one of the maps.
	before := clientState{}
	after := clientState{client: entity.Client{ClientName: "a", AuthScope: "metrics"}, data: entity.ClientData{SiteURL: "https://user:pass@example.com", AllowGroups: []string{"admins"}}, secret: "hash"}
	c, err := after.compare(before)
	require.NoError(t, err)
	assert.Equal(t, changes.Changes{"ClientName": {Secret: true}, "AuthScope": {Secret: true}, "siteUrl": {Secret: true}, "ClientSecret": {Secret: true},
		"allowGroups": {Old: []string(nil), New: []string{"admins"}}}, c)
}

func TestClient_Record(t *testing.T) {
	actor := Actor{Source: SourceCLI}

	t.Run("Off", func(t *testing.T) {
		client, _ := newTestClient(t)
		Disable()
		tracked := TrackClient(actor, client.ClientUID)
		assert.Nil(t, tracked)
		tracked.Record(200)
		client.NodeUUID = rnd.UUIDv7()
		require.NoError(t, client.Save())
		assert.Empty(t, TrackNode(actor, client.NodeUUID))
	})
	t.Run("Lifecycle", func(t *testing.T) {
		client, events := newTestClient(t)
		RecordNewClient(actor, client.ClientUID, 201)
		got := events()
		require.Len(t, got, 1)
		assert.JSONEq(t, `{"op":"create","name":"","client":"`+client.ClientName+`"}`, got[0].Data)
		assert.Equal(t, 201, got[0].Status)

		// Only the time of the last activity has changed.
		tracked := TrackClient(actor, client.ClientUID)
		client.UpdateLastActive(true)
		tracked.Record(200)
		assert.Empty(t, events())

		tracked = TrackClient(actor, client.ClientUID)
		secret, err := client.NewSecret()
		require.NoError(t, err)
		client.AuthScope = "photos"
		require.NoError(t, client.Save())
		tracked.Record(200)
		got = events()
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Data, `"op":"update"`)
		changed := string(findTargets(t, got[0].ID)[0].Changes)
		assert.JSONEq(t, `{"AuthScope":{"changed":true},"ClientSecret":{"changed":true}}`, changed)
		assert.NotContains(t, changed, secret)

		tracked = TrackClient(actor, client.ClientUID)
		require.NoError(t, client.Delete())
		tracked.Record(200)
		tracked = TrackClient(actor, client.ClientUID)
		require.NoError(t, client.Restore())
		tracked.Record(200)
		tracked = TrackClient(actor, client.ClientUID)
		require.NoError(t, client.Purge())
		tracked.Record(200)
		got = events()
		require.Len(t, got, 3)

		for i, op := range []string{"delete", "restore", "delete"} {
			assert.Contains(t, got[i].Data, `"op":"`+op+`"`)
			assert.Contains(t, got[i].Data, client.ClientName)
		}
	})
	t.Run("Node", func(t *testing.T) {
		// All clients that hold the UUID are tracked, including one that was deleted before.
		client, events := newTestClient(t)
		nodeUUID := rnd.UUIDv7()
		client.NodeUUID = nodeUUID
		require.NoError(t, client.Save())

		for _, deleted := range []bool{false, true} {
			other, err := entity.AddClient(form.Client{ClientName: "Test " + rnd.Base36(8), AuthScope: "metrics"})
			require.NoError(t, err)
			t.Cleanup(func() { _ = other.Purge() })
			other.NodeUUID = nodeUUID
			require.NoError(t, other.Save())

			if deleted {
				require.NoError(t, other.Delete())
			}
		}

		tracked := TrackNode(actor, nodeUUID)
		require.Len(t, tracked, 3)

		for _, c := range entity.FindClientsByNodeUUID(nodeUUID) {
			require.NoError(t, c.Purge())
		}

		tracked.Record(200)
		assert.Len(t, events(), 3)
	})
	t.Run("Data", func(t *testing.T) {
		// What a client does not show is recorded for this one only, even if it was deleted before.
		client, events := newTestClient(t)
		nodeUUID := rnd.UUIDv7()
		client.NodeUUID = nodeUUID
		require.NoError(t, client.Save())
		retired, err := entity.AddClient(form.Client{ClientName: "Test " + rnd.Base36(8), AuthScope: "metrics"})
		require.NoError(t, err)
		t.Cleanup(func() { _ = retired.Purge() })
		retired.NodeUUID = nodeUUID
		require.NoError(t, retired.Save())
		require.NoError(t, retired.Delete())

		tracked := TrackNode(actor, nodeUUID)
		require.Len(t, tracked, 2)
		tracked.Set(retired.ClientUID, "databaseDeleted", true)
		tracked.Record(0)

		got := events()
		require.Len(t, got, 1)
		assert.JSONEq(t, `{"op":"update","name":"","client":"`+retired.ClientName+`","databaseDeleted":true}`, got[0].Data)
		assert.Equal(t, retired.ClientUID, findTargets(t, got[0].ID)[0].TargetUID)
	})
	t.Run("Unreadable", func(t *testing.T) {
		client, events := newTestClient(t)
		tracked := TrackClient(actor, client.ClientUID)
		require.NoError(t, entity.UnscopedDb().Migrator().RenameTable("auth_clients", "auth_clients_test"))
		tracked.Record(200)
		node := TrackNode(actor, rnd.UUIDv7())
		require.NoError(t, entity.UnscopedDb().Migrator().RenameTable("auth_clients_test", "auth_clients"))
		require.Len(t, node, 1)
		node.Set(client.ClientUID, "databaseDeleted", true)
		node.Record(200)

		got := events()
		require.Len(t, got, 2)

		for _, e := range got {
			assert.Equal(t, []string{"failed", "changes could not be determined"}, []string{e.Outcome, e.Message})
		}

		assert.Contains(t, got[0].Data, client.ClientName)
		assert.Contains(t, got[1].Data, `"databaseDeleted":true`)
	})
}

func TestNewSessionEndedEntry(t *testing.T) {
	sess := &entity.Session{UserUID: "uqxetse3cy5eo9z2", UserName: "alice", ClientName: "Phone", RefID: "sessxbuq1iks"}

	e := NewSessionEndedEntry(Actor{}, sess)
	assert.Equal(t, []any{ChannelSession, ActionLogout, sess.UserUID}, []any{e.Channel, e.Action, e.OwnerUID})
	assert.Equal(t, map[string]any{"name": "alice", "client": "Phone", "session": "sessxbuq1iks"}, e.Data)

	e = NewSessionEndedEntry(Actor{}, sess.SetProvider(authn.ProviderApplication))
	assert.Equal(t, []any{ChannelAccount, ActionClient, "delete"}, []any{e.Channel, e.Action, e.Data["op"]})
}

func TestNewAppPasswordEntry(t *testing.T) {
	sess := entity.NewClientSession("Phone", 3600, "webdav", authn.GrantCLI, &entity.User{UserUID: "uqxetse3cy5eo9z2", UserName: "alice"})
	e := NewAppPasswordEntry(Actor{Source: SourceCLI}, sess)

	assert.Equal(t, []any{ChannelAccount, ActionClient, status.Succeeded}, []any{e.Channel, e.Action, e.Outcome})
	assert.Equal(t, []any{"create", "alice", "Phone", "webdav"}, []any{e.Data["op"], e.Data["name"], e.Data["client"], e.Data["scope"]})
	data := encodeData(e.Data, 4096)
	assert.NotContains(t, data, sess.AuthToken())
	assert.NotContains(t, data, sess.ID)
}

func TestNewClientEntry(t *testing.T) {
	data := map[string]any{"name": "Phone"}
	e := NewClientEntry(Actor{Source: SourceCLI}, ActionDelete, "uqxetse3cy5eo9z2", data, "", "gsxetse3cy5eo9z2")

	assert.Equal(t, Entry{
		Actor: Actor{Source: SourceCLI}, OwnerUID: "uqxetse3cy5eo9z2", Channel: ChannelAccount, Action: ActionClient, Outcome: status.Succeeded,
		Data: map[string]any{"op": "delete", "name": "Phone"}, Targets: []Target{{UID: "uqxetse3cy5eo9z2"}, {UID: "gsxetse3cy5eo9z2"}},
	}, e)
	assert.Equal(t, map[string]any{"name": "Phone"}, data)
	assert.Empty(t, NewClientEntry(Actor{}, ActionCreate, "", nil).Targets)
}
