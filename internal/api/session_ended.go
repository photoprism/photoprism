package api

import (
	"cmp"
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/activity"
	"github.com/photoprism/photoprism/internal/auth/oauth"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// isAppPassword reports whether the session is an app password, and not a session that was signed in with one.
func isAppPassword(s *entity.Session) bool {
	return s.IsApplication() && s.GetMethod().IsNot(authn.MethodSession)
}

// SessionTokenType returns the name of the credential that authenticates the requests of the session: an app password or
// an access token.
func SessionTokenType(s *entity.Session) string {
	if isAppPassword(s) {
		return authn.AppPassword
	}

	return authn.AccessToken
}

// SessionEnded logs and records the end of a session, app password, or access token that was not a sign-out, or the error
// that kept it, with the HTTP status of the response. The caller is the session of the request, or nil if the token
// itself authorizes it.
func SessionEnded(c *gin.Context, caller, ended *entity.Session, err error, code int) {
	if err != nil {
		event.SessionErr(sessionEndedEvent(ClientIP(c), caller, ended, status.Error(err)))
	} else {
		event.SessionInfo(sessionEndedEvent(ClientIP(c), caller, ended, status.Succeeded))
	}

	recordSessionEnded(c, caller, ended, err, code)
}

// recordSessionEnded records the end of a session like SessionEnded, without logging it.
func recordSessionEnded(c *gin.Context, caller, ended *entity.Session, err error, code int) {
	if !activity.Enabled() {
		return
	}

	actor := caller

	if actor == nil {
		actor = ended
	}

	data := map[string]any{"name": ended.GetUserName(), "client": ended.GetClientName(), "session": ended.RefID}
	entry := activity.NewClientEntry(ActivityActor(c, actor), activity.ActionDelete, registeredUID(ended), data, ended.ClientUID)

	// Only an app password is an access of its own, while other tokens and sessions are sign-ins.
	if !isAppPassword(ended) {
		delete(entry.Data, "op")
		entry.Channel, entry.Action = activity.ChannelSession, activity.ActionLogout
	}

	recordResult(entry, err, code)
}

// GrantEnded logs and records that a connected app was disconnected, or the error that kept it, with the HTTP status of
// the response. The caller is the session of the request, or nil if the token itself authorizes it.
func GrantEnded(c *gin.Context, caller *entity.Session, grant *entity.Grant, err error, code int) {
	if err != nil {
		event.SessionErr(grantEndedEvent(ClientIP(c), caller, grant, status.Error(err)))
	} else {
		event.SessionInfo(grantEndedEvent(ClientIP(c), caller, grant, status.Succeeded))
	}

	recordGrantEnded(c, caller, grant, err, code)
}

// recordGrantEnded records the end of a grant like GrantEnded, without logging it. A refresh token that is used again
// also ends the grant, but does not prove who sent it.
func recordGrantEnded(c *gin.Context, caller *entity.Session, grant *entity.Grant, err error, code int) {
	if !activity.Enabled() {
		return
	}

	actor, data := ActivityActor(c, caller), grantData(grant)
	reused := errors.Is(err, oauth.ErrRefreshTokenReused)

	if caller == nil {
		actor.Source, actor.ClientName = activity.SourceOAuth, grant.ClientName
	}

	if reused {
		data["reason"], err = "refresh token reused", nil
	} else if caller == nil {
		// The app revokes its own access with its refresh token.
		actor.UserUID, actor.UserName = grant.UserUID, grant.UserName
	}

	recordResult(activity.NewClientEntry(actor, activity.ActionDelete, grant.UserUID, data, grant.GrantUID), err, code)
}

// grantData returns the values recorded with a connected app.
func grantData(grant *entity.Grant) map[string]any {
	return map[string]any{"name": grant.UserName, "client": grant.ClientName, "clientId": grant.ClientID, "scope": grant.Scope}
}

// recordResult records the entry as failed if there is an error, whose text can name other accounts.
func recordResult(e activity.Entry, err error, code int) {
	if e.Status = code; err != nil {
		e.Outcome, e.Severity = status.Failed, level.Error
	}

	activity.Record(e)
}

// registeredUID returns the account of the session, unless it belongs to a visitor.
func registeredUID(s *entity.Session) string {
	if s.IsVisitor() {
		return ""
	}

	return s.UserUID
}

// sessionEndedEvent describes the end of a session, app password, or access token that was not a sign-out. The caller
// is the session of the request, or nil if the token itself authorizes it.
func sessionEndedEvent(clientIp string, caller, ended *entity.Session, outcome string) event.SessionEvent {
	e := event.SessionEvent{ClientIP: clientIp, UserName: sessionName(ended), Action: event.SessionLogout, Outcome: outcome}

	if ended.IsApplication() && !isAppPassword(ended) {
		e.Client = ended.GetClientName()
	} else if ended.IsClient() || ended.IsOAuthApp() {
		e.Method, e.Client = SessionTokenType(ended), cmp.Or(ended.ClientUID, ended.GetClientName())
	}

	// The token of a connected app holds only the name the app has chosen.
	if ended.IsOAuthApp() {
		if grant := entity.FindGrant(ended.AuthID); grant != nil {
			e.Client = grant.ClientID
		}
	}

	return endedBy(e, caller, ended.RefID)
}

// grantEndedEvent describes the end of the access of a connected app, which is named by its client ID, since it chooses
// its name itself.
func grantEndedEvent(clientIp string, caller *entity.Session, grant *entity.Grant, outcome string) event.SessionEvent {
	e := event.SessionEvent{ClientIP: clientIp, Source: authn.SourceOAuth2, UserName: grant.UserName, Action: event.SessionLogout,
		Method: authn.AccessToken, Client: grant.ClientID, Outcome: outcome}

	return endedBy(e, caller, grant.GrantUID)
}

// endedBy adds the reference of the calling session and what it ended, as well as the account or client of the caller if
// it is not the affected one. Without a calling session, a session is named by its own reference.
func endedBy(e event.SessionEvent, caller *entity.Session, ended string) event.SessionEvent {
	if caller == nil && rnd.IsRefID(ended) {
		e.RefID = ended
		return e
	} else if caller == nil {
		e.Ended = ended
		return e
	}

	if e.RefID = caller.RefID; ended != caller.RefID {
		e.Ended = ended
	}

	if name := sessionName(caller); name != e.UserName {
		e.EndedBy = name
	}

	return e
}

// sessionName returns the account name of the session, or the client if it has no account.
func sessionName(s *entity.Session) string {
	return cmp.Or(s.GetUserName(), s.ClientUID, s.GetClientName())
}
