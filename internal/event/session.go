package event

import (
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Session actions for SessionEvent; SessionConfirmPassword is a password re-entered by a signed-in session.
const (
	SessionLogin           = "login"
	SessionLogout          = "logout"
	SessionConfirmPassword = "confirm password"
	SessionRemovePasscode  = "remove passcode" // Only recorded, when a recovery code has disabled 2FA.
)

// SessionEvent describes a sign-in or sign-out, rendered as one line in a fixed order:
//
//	<ip> › session <ref> › <action> as '<name>' › [<method> ›] [provider '<provider>' ›] <outcome>
//
// The end of a session can also name what was ended by whom: [client '<name>' ›] [reference <ref> ›] [ended by '<name>' ›].
type SessionEvent struct {
	ClientIP string           // Client address, the first segment.
	RefID    string           // Session reference; left out unless it is a valid RefID.
	Source   authn.SourceType // Written instead of the session reference when there is none, e.g. authn.SourceWebDAV.
	UserName string           // Account or login name; quoted by the helper.
	Action   string           // SessionLogin or SessionLogout.
	Method   string           // Optional constant, e.g. authn.AppPassword or authn.ProviderLDAP.String().
	Provider string           // Optional stored provider of the account; quoted by the helper.
	Client   string           // Optional client ID or app password name whose access ended; quoted by the helper.
	Ended    string           // Optional reference of the ended session or grant; left out unless it is a valid RefID or UID.
	EndedBy  string           // Optional account that ended the session of UserName; quoted by the helper.
	Outcome  string           // Constant or status value, e.g. status.Succeeded or status.Error(err).
	Record   SessionRecord    // Values that are only recorded. Without an account or client, the event is only logged.
}

// segments returns the audit segments and arguments of the event. Every value except the client address, which
// Audit reads from the first segment, is an argument, so no value is read as a format verb; since the outcome is
// always one, the % doubled in the address is rendered once.
func (e SessionEvent) segments() (ev []string, args []any) {
	ev = []string{strings.ReplaceAll(e.ClientIP, "%", "%%")}

	// add appends a segment with the values, folding the separator in each one as Format does for segments.
	add := func(segment string, values ...string) {
		ev = append(ev, segment)

		for _, v := range values {
			args = append(args, formatSegments([]string{v})[0])
		}
	}

	if rnd.IsRefID(e.RefID) {
		add("session %s", e.RefID)
	} else if e.Source != "" {
		add("%s", e.Source.String())
	}

	if e.UserName != "" {
		ev, args = append(ev, "%s as %s"), append(args, formatSegments([]string{e.Action})[0], clean.LogQuote(e.UserName))
	} else {
		add("%s", e.Action)
	}

	if e.Method != "" {
		add("%s", e.Method)
	}

	if e.Provider != "" {
		ev, args = append(ev, "provider %s"), append(args, clean.LogQuote(e.Provider))
	}

	if e.Client != "" {
		ev, args = append(ev, "client %s"), append(args, clean.LogQuote(e.Client))
	}

	if rnd.IsRefID(e.Ended) || rnd.IsUID(e.Ended, 0) {
		add("reference %s", e.Ended)
	}

	if e.EndedBy != "" {
		ev, args = append(ev, "ended by %s"), append(args, clean.LogQuote(e.EndedBy))
	}

	add("%s", e.Outcome)

	return ev, args
}

// record records the event in the audit log, as Audit does in every edition, writes its line once, and passes it to the
// recorder if it has an account or client.
func (e SessionEvent) record(level logrus.Level) {
	ev, args := e.segments()
	auditOnce(true, level, ev, args...)
	RecordSession(e, level)
}

// RecordSession passes the event to the recorder if it has an account or client, without writing a line.
func RecordSession(e SessionEvent, level logrus.Level) {
	if r := sessionRecorder.Load(); r != nil && !e.Record.Empty() {
		(*r)(e, level)
	}
}

// SessionInfo records a successful sign-in or sign-out, or another step that is not a failure.
func SessionInfo(e SessionEvent) {
	e.record(logrus.InfoLevel)
}

// SessionWarn records a failed sign-in or sign-out attempt.
func SessionWarn(e SessionEvent) {
	e.record(logrus.WarnLevel)
}

// SessionErr records a failed sign-in or sign-out attempt that is reported as an error.
func SessionErr(e SessionEvent) {
	e.record(logrus.ErrorLevel)
}
