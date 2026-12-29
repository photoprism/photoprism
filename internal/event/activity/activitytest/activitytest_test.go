package activitytest

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestMain(m *testing.M) {
	conn := &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: entity.TestDbDSN(dsn.DriverSQLite3, ".activitytest.db")}
	entity.SetDbProvider(conn)

	for _, table := range []any{&entity.AuditEvent{}, &entity.AuditEventTarget{}, &entity.AuditEventHead{}} {
		if err := conn.Db().AutoMigrate(table); err != nil {
			panic(err)
		}
	}

	code := m.Run()
	conn.Close()
	fs.PurgeTestDbFiles(".", false)
	os.Exit(code)
}

func TestStart(t *testing.T) {
	t.Run("Recorded", func(t *testing.T) {
		log := Start(t)
		assert.True(t, activity.Enabled())
		assert.True(t, event.SessionsRecorded())

		activity.Record(activity.Entry{Channel: activity.ChannelDownload, Action: activity.ActionZip, Data: map[string]any{"count": 2},
			Targets: []activity.Target{{UID: "ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "a", New: "b"}}}}})

		e := log.One(activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, map[string]any{"count": 2.0}, e.Values)
		assert.Equal(t, map[string]map[string]any{"ps6sg6be2lvl0yh7": {"Title": map[string]any{"old": "a", "new": "b"}}}, e.Targets)
		assert.Contains(t, e.JSON(), `\"count\":2`)
		assert.Empty(t, log.Events(), "each entry is returned once")
	})
	t.Run("OffAfterwards", func(t *testing.T) {
		assert.False(t, activity.Enabled())
		assert.False(t, event.SessionsRecorded())
	})
	t.Run("Again", func(t *testing.T) {
		// The entries of an earlier test do not break the chain of this one.
		log := Start(t)
		require.Empty(t, log.Events())
		activity.Record(activity.Entry{Channel: activity.ChannelLink, Action: activity.ActionCreate})
		assert.Equal(t, []string{"link/create"}, Names(log.Events()))
	})
}
