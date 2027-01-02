package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

// runAuditVerify runs the command and returns its output and exit code with the message.
func runAuditVerify(t *testing.T, args ...string) (output string, code int, msg string) {
	t.Helper()

	output, err := RunWithTestContext(AuditVerifyCommand, append([]string{"verify"}, args...))

	// The command closes the database when it ends.
	get.Config().RegisterDb()

	if err == nil {
		return output, 0, ""
	}

	var exit cli.ExitCoder
	require.ErrorAs(t, err, &exit)

	return output, exit.ExitCode(), err.Error()
}

func TestAuditVerifyCommand(t *testing.T) {
	record := func(n int) {
		for range n {
			activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete})
		}
	}

	t.Run("Success", func(t *testing.T) {
		activitytest.Start(t)
		record(3)

		output, code, _ := runAuditVerify(t, "--csv")

		assert.Zero(t, code)
		assert.Contains(t, output, "checked;3;")
		assert.NotContains(t, output, "break")
	})
	t.Run("Empty", func(t *testing.T) {
		activitytest.Start(t)

		_, code, msg := runAuditVerify(t, "--csv")

		assert.Equal(t, 2, code)
		assert.Contains(t, msg, "there are none")
	})
	t.Run("NewBreak", func(t *testing.T) {
		activitytest.Start(t)
		record(5)
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("id = 2").UpdateColumn("path", "changed").Error)
		require.NoError(t, entity.UnscopedDb().Where("id = 4").Delete(&entity.AuditEvent{}).Error)

		// The command changes nothing, so the same breaks are found again.
		for range 2 {
			output, code, msg := runAuditVerify(t, "--csv")

			assert.Equal(t, 1, code)
			assert.Contains(t, msg, "found 2 breaks")
			assert.Contains(t, output, "new break;1;2;2;changed")
			assert.Contains(t, output, "new break;1;4;4;missing")
		}
	})
	t.Run("RecordedBreak", func(t *testing.T) {
		activitytest.Start(t)
		record(3)
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("id = 2").UpdateColumn("path", "changed").Error)
		_, err := audit.Check(t.Context())
		require.NoError(t, err)

		output, code, msg := runAuditVerify(t, "--csv")

		assert.Equal(t, 1, code)
		assert.Contains(t, msg, "found 1 break ")
		assert.Contains(t, output, "recorded break;1;2;2;changed")
		assert.NotContains(t, output, "new break")
	})
	t.Run("NoKey", func(t *testing.T) {
		activitytest.Start(t)
		record(1)
		audit.Configure(audit.Options{KeysPath: t.TempDir()})

		_, code, msg := runAuditVerify(t)

		assert.Equal(t, 2, code)
		assert.Contains(t, msg, "could not be checked")
	})
	t.Run("Disabled", func(t *testing.T) {
		log := activitytest.Start(t)
		record(2)
		log.SetDisabled(true)
		record(1)

		output, code, _ := runAuditVerify(t, "--csv")

		assert.Zero(t, code)
		assert.Contains(t, output, "checked;2;")
	})
	t.Run("Off", func(t *testing.T) {
		audit.Disable()
		activity.SetRecorder(func(activity.Event) {})
		t.Cleanup(func() { activity.SetRecorder(nil) })

		output, code, msg := runAuditVerify(t)

		assert.Equal(t, 2, code)
		assert.Contains(t, msg, "activated license")
		assert.NotContains(t, output, "checked")
	})
	t.Run("NoConfig", func(t *testing.T) {
		// Without a database, nothing is known about the events.
		activitytest.Start(t)

		previous := InitConfig
		InitConfig = func(*cli.Context) (*config.Config, error) { return nil, cli.Exit("database not available", 1) }
		t.Cleanup(func() { InitConfig = previous })

		err := auditVerifyAction(NewTestContext([]string{"verify"}))

		var exit cli.ExitCoder
		require.ErrorAs(t, err, &exit)
		assert.Equal(t, 2, exit.ExitCode())
		assert.Contains(t, err.Error(), "database not available")
	})
	t.Run("Formats", func(t *testing.T) {
		_, code, _ := runAuditVerify(t, "--csv", "--json")
		assert.Equal(t, 2, code)
	})
}

func TestAuditVerifyReport(t *testing.T) {
	rows, cols := auditVerifyReport(audit.Result{
		Checked:  120,
		New:      []audit.Break{{First: 7, Last: 9, Reason: audit.ReasonMissing}, {Reason: audit.ReasonHead}},
		Recorded: []audit.Break{{First: 3, Last: 3, Reason: audit.ReasonChanged}},
		Restores: []audit.Break{{First: 20, Last: 29, Reason: "restore"}, {Reason: "reset"}},
		Unclean:  2,
		Lost:     7,
	})

	assert.Len(t, cols, 5)
	assert.Equal(t, [][]string{
		{"checked", "120", "", "", ""},
		{"new break", "3", "7", "9", "missing"},
		{"new break", "", "", "", "head"},
		{"recorded break", "1", "3", "3", "changed"},
		{"restore", "10", "20", "29", ""},
		{"reset", "", "", "", ""},
		{"lost", "7", "", "", ""},
		{"unclean shutdown", "2", "", "", ""},
	}, rows)
}
