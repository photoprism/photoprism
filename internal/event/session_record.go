package event

import (
	"sync/atomic"

	"github.com/sirupsen/logrus"
)

// SessionRecord identifies the account, client, and request of a session event for the audit records, besides the
// values of its line. An event without an account and client is only logged.
type SessionRecord struct {
	UserUID, UserName, UserRole                   string // Existing account, never the name that was entered.
	ClientUID, ClientName                         string
	AuthProvider, AuthMethod, Source              string
	Endpoint, RemoteAddr, ForwardedFor, UserAgent string
	TargetUID                                     string // Affected account, if it is not the one that performs the action.
	Status                                        int    // HTTP status, if known.
}

// Empty reports whether the event has neither an account nor a client.
func (r SessionRecord) Empty() bool {
	return r.UserUID == "" && r.ClientUID == ""
}

// SessionRecorder records a session event of an existing account or client.
type SessionRecorder func(e SessionEvent, level logrus.Level)

// sessionRecorder holds the recorder of session events, if any.
var sessionRecorder atomic.Pointer[SessionRecorder]

// SetSessionRecorder sets the recorder of session events and returns the previous one. Passing nil removes it.
func SetSessionRecorder(r SessionRecorder) (prev SessionRecorder) {
	var old *SessionRecorder

	if r == nil {
		old = sessionRecorder.Swap(nil)
	} else {
		old = sessionRecorder.Swap(&r)
	}

	if old == nil {
		return nil
	}

	return *old
}

// SessionsRecorded reports whether session events are recorded, so that callers can skip looking up an account.
func SessionsRecorded() bool {
	return sessionRecorder.Load() != nil
}
