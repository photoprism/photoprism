package api

import (
	"cmp"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// SessionTokenType returns the name of the credential the session was started with, or that authenticates its
// requests: an app password or an access token.
func SessionTokenType(s *entity.Session) string {
	if s.IsApplication() {
		return authn.AppPassword
	}

	return authn.AccessToken
}

// sessionEndedEvent describes the end of a session, app password, or access token that was not a sign-out. The caller
// is the session of the request, or nil if the token itself authorizes it.
func sessionEndedEvent(clientIp string, caller, ended *entity.Session, outcome string) event.SessionEvent {
	e := event.SessionEvent{ClientIP: clientIp, UserName: sessionName(ended), Action: event.SessionLogout, Outcome: outcome}

	if ended.IsClient() || ended.IsOAuthApp() {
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

// GrantEndedEvent describes the end of the access of a connected app, which is named by its client ID, since it chooses
// its name itself.
func GrantEndedEvent(clientIp string, caller *entity.Session, grant *entity.Grant, outcome string) event.SessionEvent {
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
