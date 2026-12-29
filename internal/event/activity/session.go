package activity

import (
	"cmp"
	"errors"

	"github.com/sirupsen/logrus"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// sessionActions maps the actions of session events.
var sessionActions = map[string]Action{
	event.SessionLogin:           ActionLogin,
	event.SessionLogout:          ActionLogout,
	event.SessionConfirmPassword: ActionConfirmPassword,
	event.SessionRemovePasscode:  ActionPasscode,
}

// sessionReasons contains the outcomes of refused sign-ins that may be recorded. Any other can hold details of the
// database, a directory, or another account.
var sessionReasons = newSessionReasons(
	authn.ErrAccountAlreadyExists, authn.ErrAccountDisabled, authn.ErrAuthenticationDisabled, authn.ErrFailedToCreateUploadPath,
	authn.ErrInsufficientScope, authn.ErrInvalidAuthID, authn.ErrInvalidClientSecret, authn.ErrInvalidCredentials,
	authn.ErrInvalidPasscode, authn.ErrInvalidPassword, authn.ErrInvalidUser, authn.ErrLocalAuthDisabled,
	authn.ErrPasscodeNotSetUp, authn.ErrPasscodeRequired, authn.ErrUnauthorized, authn.ErrUnsupportedMethod,
	authn.ErrWebDAVAccessDisabled, errors.New(status.Disabled),
)

// newSessionReasons returns the texts of the errors as they are written to the outcome of a session event.
func newSessionReasons(errs ...error) map[string]bool {
	result := make(map[string]bool, len(errs))

	for _, err := range errs {
		result[err.Error()] = true
	}

	return result
}

// recordSession records a session event of an existing account or client, see event.SetSessionRecorder.
func recordSession(e event.SessionEvent, lvl logrus.Level) {
	action, ok := sessionActions[e.Action]

	if !ok || e.Record.Empty() {
		return
	}

	entry := Entry{
		Actor:    SessionActor(e),
		OwnerUID: e.Record.UserUID,
		Channel:  ChannelSession,
		Action:   action,
		Outcome:  status.Succeeded,
		Status:   e.Record.Status,
		Severity: level.Logrus(lvl),
	}

	if action == ActionPasscode {
		entry.Channel, entry.Data = ChannelAccount, map[string]any{"name": e.Record.UserName, "reason": "recovery code used"}
		entry.Targets = []Target{{UID: e.Record.UserUID, Changes: changes.Changes{"Passcode": {Secret: true}}}}
	}

	// An admin who confirms the password of another account.
	if uid := e.Record.TargetUID; uid != "" && uid != e.Record.UserUID {
		entry.OwnerUID, entry.Targets = uid, []Target{{UID: uid}}
	}

	if lvl < logrus.InfoLevel {
		entry.Outcome = status.Failed
	} else if e.Outcome == authn.ErrPasscodeRequired.Error() {
		// The password was right, but the sign-in continues with another request.
		entry.Outcome = status.Denied
	}

	if entry.Outcome != status.Succeeded && sessionReasons[e.Outcome] {
		entry.Message = e.Outcome
	}

	Record(entry)
}

// SessionActor returns the account or client of a session event as the actor, e.g. of the account changes that a sign-in
// with a directory causes.
func SessionActor(e event.SessionEvent) Actor {
	r := e.Record

	a := Actor{
		UserUID: r.UserUID, UserName: r.UserName, UserRole: r.UserRole, ClientUID: r.ClientUID, ClientName: r.ClientName,
		AuthProvider: r.AuthProvider, AuthMethod: r.AuthMethod, Source: sessionSource(e),
		Endpoint: r.Endpoint, ClientIP: e.ClientIP, RemoteAddr: r.RemoteAddr, ForwardedFor: r.ForwardedFor, UserAgent: r.UserAgent,
	}

	if rnd.IsRefID(e.RefID) {
		a.SessionRef = e.RefID
	}

	return a
}

// sessionSource returns the kind of access of a session event.
func sessionSource(e event.SessionEvent) string {
	switch {
	case e.Source == authn.SourceWebDAV:
		return SourceWebDAV
	case e.Source == authn.SourceOAuth2:
		return SourceOAuth
	case e.Method == authn.AppPassword:
		return SourceApp
	default:
		return cmp.Or(e.Record.Source, SourceWeb)
	}
}
