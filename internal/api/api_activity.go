package api

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// ActivityActor returns who performs the action of a request, and how. The session is nil for a static token. The
// result is empty while recording is off.
func ActivityActor(c *gin.Context, s *entity.Session) (a activity.Actor) {
	if !activity.Enabled() {
		return a
	}

	a = activity.Actor{
		Source:       activity.SourceToken,
		Endpoint:     header.Endpoint(c),
		ClientIP:     ClientIP(c),
		RemoteAddr:   header.RemoteIP(c),
		ForwardedFor: header.UnverifiedForwardedFor(c),
		UserAgent:    UserAgent(c),
	}

	if s == nil {
		return a
	}

	a.ClientUID, a.ClientName = s.ClientUID, s.GetClientName()
	a.AuthProvider, a.AuthMethod, a.SessionRef = s.AuthProvider, s.AuthMethod, s.RefID

	user := s.GetUser()

	switch {
	case s.IsApplication():
		a.Source = activity.SourceApp
	case s.IsOAuthApp(), s.IsClient(), s.HasClient():
		a.Source = activity.SourceOAuth
	case user.IsVisitor():
		a.Source = activity.SourceShare
	case s.ID == "":
		// A token told only the account, see exportSession.
		a.Source = activity.SourceToken
	default:
		a.Source = activity.SourceWeb
	}

	// A visitor has no account of their own.
	if user.IsRegistered() {
		a.UserUID, a.UserName, a.UserRole = user.UserUID, user.UserName, user.AclRole().String()
	} else if !user.IsVisitor() && rnd.IsUID(s.UserUID, entity.UserUID) && user.InvalidUID() {
		a.UserUID, a.UserName = s.UserUID, s.UserName
	}

	return a
}

// NewActivity returns an entry for an action of the session on library content. For a visitor, it names the share links
// and the account that created them, if it is the same for all.
func NewActivity(c *gin.Context, s *entity.Session, channel activity.Channel, action activity.Action) (e activity.Entry) {
	if !activity.Enabled() {
		return e
	}

	e = activity.Entry{Actor: ActivityActor(c, s), Channel: channel, Action: action, Data: map[string]any{}}

	if e.Source != activity.SourceShare {
		e.OwnerUID = e.UserUID
		return e
	}

	var links []map[string]any
	owners := make(map[string]string)

	for _, uid := range s.GetData().Links {
		link := entity.FindLink(uid)

		if link == nil {
			continue
		} else if _, found := owners[link.CreatedBy]; !found {
			owners[link.CreatedBy] = ""

			if owner := entity.FindUserByUID(link.CreatedBy); owner != nil {
				owners[link.CreatedBy] = owner.UserName
			}
		}

		e.OwnerUID = link.CreatedBy
		e.Targets = append(e.Targets, activity.Target{UID: link.LinkUID})
		links = append(links, map[string]any{"slug": link.ShareSlug, "owner": owners[link.CreatedBy]})
	}

	if len(owners) > 1 {
		e.OwnerUID = ""
	}

	if len(links) > 0 {
		e.Data["links"] = links
	}

	return e
}

// SessionRecord returns the account, client, and request of a session event for the audit records, with the HTTP status
// of the response.
func SessionRecord(c *gin.Context, s *entity.Session, code int) event.SessionRecord {
	if s == nil || !activity.Enabled() {
		return event.SessionRecord{}
	}

	a := ActivityActor(c, s)

	return event.SessionRecord{
		UserUID: a.UserUID, UserName: a.UserName, UserRole: a.UserRole, ClientUID: a.ClientUID, ClientName: a.ClientName,
		AuthProvider: a.AuthProvider, AuthMethod: a.AuthMethod, Source: a.Source, Endpoint: a.Endpoint,
		RemoteAddr: a.RemoteAddr, ForwardedFor: a.ForwardedFor, UserAgent: a.UserAgent,
		Status: code,
	}
}

// confirmRecord is SessionRecord for a password that was refused while the session changes the account of the user.
func confirmRecord(c *gin.Context, s *entity.Session, user *entity.User, code int) event.SessionRecord {
	r := SessionRecord(c, s, code)
	r.TargetUID = user.UserUID

	return r
}

// clientRecord returns the client, its account, and the request of a session event for the audit records, with the HTTP
// status of the response.
func clientRecord(c *gin.Context, client *entity.Client, code int) (r event.SessionRecord) {
	if client == nil || !activity.Enabled() {
		return r
	}

	r = entity.NewSessionRecord(c, client.User(), authn.Provider(client.AuthProvider))
	r.ClientUID, r.ClientName, r.Source, r.Status = client.ClientUID, client.ClientName, activity.SourceOAuth, code

	return r
}
