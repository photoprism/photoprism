package activity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

func TestRecordSession(t *testing.T) {
	resetLog(t)
	Configure(testOptions(t))
	t.Cleanup(Disable)

	account := event.SessionRecord{
		UserUID: "uqxetse3cy5eo9z2", UserName: "alice", UserRole: "admin", AuthProvider: "local", AuthMethod: "2fa",
		Endpoint: "POST /api/v1/session", RemoteAddr: "192.0.2.20", ForwardedFor: "198.51.100.7", UserAgent: "Test", Status: 200,
	}

	tests := []struct {
		name                     string
		event                    event.SessionEvent
		record                   func(event.SessionEvent)
		action, outcome, message string
		severity                 level.Severity
		source                   string
	}{
		{"Login", event.SessionEvent{Action: event.SessionLogin, Outcome: status.Succeeded}, event.SessionInfo, "login", "succeeded", "", level.Info, "web"},
		{"Logout", event.SessionEvent{Action: event.SessionLogout, Outcome: status.Succeeded}, event.SessionInfo, "logout", "succeeded", "", level.Info, "web"},
		{"InvalidPassword", event.SessionEvent{Action: event.SessionLogin, Outcome: authn.ErrInvalidPassword.Error()}, event.SessionErr, "login", "failed", "invalid password", level.Error, "web"},
		{"ConfirmPassword", event.SessionEvent{Action: event.SessionConfirmPassword, Outcome: status.Error(authn.ErrInvalidPassword)}, event.SessionWarn, "confirm_password", "failed", "invalid password", level.Warning, "web"},
		{"PasscodeRequired", event.SessionEvent{Action: event.SessionLogin, Outcome: status.Error(authn.ErrPasscodeRequired)}, event.SessionInfo, "login", "denied", "passcode required", level.Info, "web"},
		{"ErrorText", event.SessionEvent{Action: event.SessionLogin, Outcome: "failed to update account: duplicate entry bob@example.com"}, event.SessionErr, "login", "failed", "", level.Error, "web"},
		{"AppPassword", event.SessionEvent{Action: event.SessionLogin, Method: authn.AppPassword, Outcome: status.Succeeded}, event.SessionInfo, "login", "succeeded", "", level.Info, "app"},
		{"WebDAV", event.SessionEvent{Action: event.SessionLogin, Method: authn.AppPassword, Source: authn.SourceWebDAV, Outcome: status.Succeeded}, event.SessionInfo, "login", "succeeded", "", level.Info, "webdav"},
		{"OAuth", event.SessionEvent{Action: event.SessionLogin, Source: authn.SourceOAuth2, Outcome: status.Created}, event.SessionInfo, "login", "succeeded", "", level.Info, "oauth"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := tc.event
			e.ClientIP, e.RefID, e.UserName, e.Record = "192.0.2.10", "sessxbuq1iks", "Alice typed", account
			tc.record(e)

			events := findEvents(t)
			require.NotEmpty(t, events)
			got := events[len(events)-1]

			assert.Equal(t, []string{"session", tc.action, tc.outcome, tc.message, tc.source}, []string{got.Channel, got.Action, got.Outcome, got.Message, got.Source})
			assert.Equal(t, tc.severity, got.Severity)
			assert.Equal(t, []string{"uqxetse3cy5eo9z2", "uqxetse3cy5eo9z2", "alice", "admin", "local", "2fa", "sessxbuq1iks", "POST /api/v1/session", "192.0.2.10", "192.0.2.20", "198.51.100.7", "Test"},
				[]string{got.UserUID, got.OwnerUID, got.UserName, got.UserRole, got.AuthProvider, got.AuthMethod, got.SessionRef, got.Endpoint, got.ClientIP, got.RemoteAddr, got.ForwardedFor, got.UserAgent})
			assert.Equal(t, 200, got.Status)
		})
	}

	n := len(findEvents(t))

	t.Run("NotRecorded", func(t *testing.T) {
		// Unknown names, unknown actions, and events after recording was switched off.
		event.SessionWarn(event.SessionEvent{Action: event.SessionLogin, UserName: "nobody"})
		event.SessionWarn(event.SessionEvent{Action: "other", Record: account})
		Disable()
		event.SessionInfo(event.SessionEvent{Action: event.SessionLogin, Record: account})
		assert.Len(t, findEvents(t), n)
	})
	t.Run("OtherAccount", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		admin := account
		admin.TargetUID = "uqxetse3cy5eo111"
		event.SessionWarn(event.SessionEvent{Action: event.SessionConfirmPassword, Outcome: authn.ErrInvalidPassword.Error(), Record: admin})
		events := findEvents(t)
		require.Len(t, events, 1)
		assert.Equal(t, []string{account.UserUID, admin.TargetUID}, []string{events[0].UserUID, events[0].OwnerUID})
		targets := findTargets(t, events[0].ID)
		require.Len(t, targets, 1)
		assert.Equal(t, admin.TargetUID, targets[0].TargetUID)
	})
	t.Run("SessionID", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		event.SessionInfo(event.SessionEvent{Action: event.SessionLogin, RefID: "a3cbd3d1a57c8e1a3c3d3e0d2f9b9a3c", Record: account})
		events := findEvents(t)
		require.Len(t, events, 1)
		assert.Empty(t, events[0].SessionRef)
	})
}
