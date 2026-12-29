package commands

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// runAuditEvents runs the command and returns the events as objects.
func runAuditEvents(t *testing.T, args ...string) (events []map[string]string) {
	t.Helper()

	output, err := RunWithTestContext(AuditEventsCommand, append([]string{"events", "--json"}, args...))

	// The command closes the database when it ends.
	get.Config().RegisterDb()
	require.NoError(t, err)

	start := strings.Index(output, "[")
	require.GreaterOrEqual(t, start, 0, output)
	require.NoError(t, json.NewDecoder(strings.NewReader(output[start:])).Decode(&events), output)

	return events
}

func TestAuditEventsCommand(t *testing.T) {
	activitytest.Start(t)
	t.Cleanup(func() { activitytest.Reset(t) })

	bob := entity.UserFixtures.Get("bob")
	activity.Record(activity.Entry{
		Actor:   activity.Actor{UserUID: bob.UserUID, UserName: "bob", UserRole: "admin", ClientUID: "cs5cpu17n6gj2qo5", ClientName: "Phone", Source: activity.SourceApp, ClientIP: "10.0.0.1"},
		Channel: activity.ChannelDownload, Action: activity.ActionZip, Outcome: status.Denied, Path: "2026/Sommer/a.jpg", Message: "not allowed",
		Data: map[string]any{"count": 2}, Targets: []activity.Target{{UID: "ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "a", New: "b"}}}, {UID: "ps6sg6be2lvl0yh8"}},
		Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	})
	activity.Record(activity.Entry{Actor: activity.Actor{Source: activity.SourceCLI}, Channel: activity.ChannelUpload, Action: activity.ActionImport, Outcome: status.Succeeded})

	// findHead returns the row that every writer changes.
	findHead := func() (row entity.AuditEventHead) {
		require.NoError(t, entity.UnscopedDb().Take(&row).Error)
		return row
	}

	head := findHead()

	t.Run("All", func(t *testing.T) {
		events := runAuditEvents(t)
		require.Len(t, events, 2)
		assert.Equal(t, "2", events[0]["id"])
		assert.Equal(t, map[string]string{
			"id": "1", "time": "2026-01-02T03:04:05Z", "account": "bob", "role": "admin", "app": "Phone", "source": "app", "client_ip": "10.0.0.1",
			"channel": "download", "action": "zip", "outcome": "denied", "path": "2026/Sommer/a.jpg", "message": "not allowed", "details": `{"count":2}`,
			"targets": "2", "signature": "valid",
		}, events[1])
	})
	t.Run("Filters", func(t *testing.T) {
		for _, args := range [][]string{
			{"--before", "2"}, {"--user", "bob"}, {"--user", bob.UserUID}, {"--client", "Phone"}, {"--client", "cs5cpu17n6gj2qo5"}, {"--source", "app"}, {"--channel", "download,delete"}, {"--channel", "download", "--channel", "delete"},
			{"--action", "zip"}, {"--outcome", "denied"}, {"--ip", "10.0.0.1"}, {"--uid", "ps6sg6be2lvl0yh8"}, {"--path", "sommer/"},
			{"--until", "2026-01-03"}, {"--after", "2026-01-02T03:04:05Z", "--until", "2026-01-02T03:04:06Z"},
		} {
			events := runAuditEvents(t, args...)
			require.Len(t, events, 1, args)
			assert.Equal(t, "1", events[0]["id"], args)
		}

		assert.Len(t, runAuditEvents(t, "--count", "1"), 1)
		assert.Len(t, runAuditEvents(t, "-n", "1"), 1)
		assert.Empty(t, runAuditEvents(t, "--channel", "config"))
	})
	t.Run("Changes", func(t *testing.T) {
		events := runAuditEvents(t, "--changes")
		require.Len(t, events, 2)
		assert.Empty(t, events[0]["changes"])
		assert.JSONEq(t, `{"ps6sg6be2lvl0yh7": {"Title": {"old": "a", "new": "b"}}, "ps6sg6be2lvl0yh8": null}`, events[1]["changes"])
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, args := range [][]string{
			{"--channel", "other"}, {"--source", "other"}, {"--outcome", "other"}, {"--action", "A"}, {"--ip", "x"}, {"--uid", "/"}, {"--after", "yesterday"},
			{"--after", "2026-01-02", "--until", "2026-01-01"}, {"bob"}, {"--json", "--csv"}, {"--channel", ","}, {"--changes"}, {"--changes", "--md"},
		} {
			output, err := RunWithTestContext(AuditEventsCommand, append([]string{"events"}, args...))

			var exit cli.ExitCoder
			require.ErrorAs(t, err, &exit, args)
			assert.Equal(t, 2, exit.ExitCode(), args)
			assert.NotContains(t, output, "2026/Sommer", args)
		}
	})
	t.Run("Changed", func(t *testing.T) {
		// Characters that change what a terminal shows are escaped.
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("id = 1").UpdateColumn("message", []byte("a\x1b[2Jb\u202ec")).Error)

		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEventTarget{}).Where("target_uid = 'ps6sg6be2lvl0yh7'").UpdateColumn("changes", []byte("{\"Title\": {\"new\": \"\u202ed\"}}")).Error)

		assert.Equal(t, "changed", runAuditEvents(t, "--before", "2")[0]["signature"])

		for _, format := range []string{"--json", "--csv", "--tsv", "--md", ""} {
			args := []string{"events", "--before", "2"}

			if format != "" {
				args = append(args, format)
			}

			if format != "" && format != "--md" {
				args = append(args, "--changes")
			}

			output, err := RunWithTestContext(AuditEventsCommand, args)
			get.Config().RegisterDb()
			require.NoError(t, err, format)
			assert.Contains(t, output, "changed", format)
			assert.NotContains(t, output, "\x1b[2J", format)
			assert.NotContains(t, output, "\u202e", format)
		}
	})
	t.Run("ReadOnly", func(t *testing.T) {
		assert.Equal(t, head, findHead())
	})
	t.Run("Off", func(t *testing.T) {
		audit.Disable()

		events := runAuditEvents(t)
		require.Len(t, events, 2)
		assert.Equal(t, "unchecked", events[0]["signature"])
		assert.Equal(t, head, findHead())
	})
	t.Run("NoKey", func(t *testing.T) {
		created := false
		audit.Configure(audit.Options{KeysPath: t.TempDir(), Signer: func(create bool) (audit.Signer, error) {
			created = created || create
			return nil, assert.AnError
		}})

		events := runAuditEvents(t)
		require.Len(t, events, 2)

		for _, e := range events {
			assert.Equal(t, "unchecked", e["signature"])
		}

		assert.False(t, created)
	})
}

func TestAuditEventsForm(t *testing.T) {
	f, err := auditEventsForm(newCommandContext(t, AuditEventsCommand))
	require.NoError(t, err)
	assert.Equal(t, form.SearchAuditEvents{Count: form.AuditEventsCount}, f)

	f, err = auditEventsForm(newCommandContext(t, AuditEventsCommand, "--count", "1000", "--before", "7"))
	require.NoError(t, err)
	assert.Equal(t, form.SearchAuditEvents{Count: form.MaxAuditEventsCount, Before: 7}, f)

	_, err = auditEventsForm(newCommandContext(t, AuditEventsCommand, "bob"))
	assert.ErrorContains(t, err, "flags")
}

func TestAuditChannelNames(t *testing.T) {
	assert.Contains(t, auditChannelNames(), "webdav")
	assert.Len(t, auditChannelNames(), len(activity.Channels))
}

func TestAuditEventsReport(t *testing.T) {
	t.Run("Removed", func(t *testing.T) {
		activitytest.Start(t)
		t.Cleanup(func() { activitytest.Reset(t) })

		for range 2 {
			activity.Record(activity.Entry{Channel: activity.ChannelDownload, Action: activity.ActionZip, Targets: []activity.Target{{UID: "ps6sg6be2lvl0yh7"}}})
		}

		events, err := query.AuditEvents(form.SearchAuditEvents{Count: 10})
		require.NoError(t, err)
		require.Len(t, events, 2)
		require.NoError(t, entity.UnscopedDb().Where("event_id = 1").Delete(&entity.AuditEventTarget{}).Error)
		require.NoError(t, entity.UnscopedDb().Where("id = 1").Delete(&entity.AuditEvent{}).Error)

		rows, _, err := auditEventsReport(events, false)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "2", rows[0][0])
	})

	rows, cols, err := auditEventsReport(nil, false)
	require.NoError(t, err)
	assert.Empty(t, rows)
	assert.Equal(t, "Signature", cols[len(cols)-1])

	_, cols, err = auditEventsReport(nil, true)
	require.NoError(t, err)
	assert.Equal(t, "Changes", cols[len(cols)-1])
}

func TestAuditEventChanges(t *testing.T) {
	assert.Empty(t, auditEventChanges(nil))
	assert.Equal(t, `{"a":{"Title":{}},"b":null}`, auditEventChanges([]entity.AuditEventTarget{{TargetUID: "b", Changes: json.RawMessage{}}, {TargetUID: "a", Changes: []byte(`{"Title": {}}`)}}))
}
