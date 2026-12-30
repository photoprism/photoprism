package api

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
)

// WebsocketTopics lists the event topics that are forwarded to connected websocket clients.
// Extensions may append additional topics before the server starts accepting websocket connections.
var WebsocketTopics = []string{
	"user.*.*.*",
	"session.*.*.*",
	"log.fatal",
	"log.error",
	"log.warning",
	"log.warn",
	"log.info",
	"notify.*",
	"index.*",
	"upload.*",
	"import.*",
	"config.*",
	"count.*",
	"photos.*",
	"cameras.*",
	"lenses.*",
	"countries.*",
	"albums.*",
	"labels.*",
	"subjects.*",
	"people.*",
	"sync.*",
}

// AppendWebsocketTopics adds the provided topics to the global websocket topic list.
func AppendWebsocketTopics(topics ...string) {
	if len(topics) == 0 {
		return
	}

	WebsocketTopics = append(WebsocketTopics, topics...)
}

// wsTopics returns the topics a connection subscribes to. Audit messages and the status of the recording require a sign-in,
// so there are none in public mode.
func wsTopics(public bool) []string {
	topics := append([]string(nil), WebsocketTopics...)

	if public {
		topics = slices.DeleteFunc(topics, func(topic string) bool {
			ch, _ := event.Topic(topic)
			return acl.ChannelAudit.Equal(ch) || acl.ChannelRecording.Equal(ch)
		})
	}

	return topics
}

// wsSendMessage sends a message to the WebSocket client.
func wsSendMessage(topic string, data any, ws *websocket.Conn, writeMutex *sync.Mutex) {
	if topic == "" || ws == nil || writeMutex == nil {
		return
	}

	writeMutex.Lock()
	defer writeMutex.Unlock()

	if err := ws.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return
	} else if err := ws.WriteJSON(gin.H{"event": topic, "data": data}); err != nil {
		return
	}
}

// wsRelease drops the principals and session identifiers a connection was holding.
func wsRelease(connId string) {
	wsAuth.mutex.Lock()
	defer wsAuth.mutex.Unlock()

	delete(wsAuth.sid, connId)
	delete(wsAuth.rid, connId)
	delete(wsAuth.user, connId)
	delete(wsAuth.client, connId)
	delete(wsAuth.scope, connId)
}

// wsSessionClient returns the client a session authenticates and its role, using the same predicate
// the REST handlers apply.
func wsSessionClient(s *entity.Session) wsClientRole {
	if s == nil || !s.IsClient() {
		return wsClientRole{}
	}

	return wsClientRole{Role: s.GetClientRole(), Present: true}
}

// wsSessionUser returns the account a session receives events for, or the unknown user if the account
// may not use the API, applying the account check authorizeSession applies to sessions of users.
func wsSessionUser(s *entity.Session) entity.User {
	if s == nil {
		return entity.UnknownUser
	}

	return wsAccount(s, s.GetUser())
}

// wsAccount returns the account of a session, or the unknown user if it is refused.
func wsAccount(s *entity.Session, u *entity.User) entity.User {
	if sessionUserDenied(s, u) {
		return entity.UnknownUser
	}

	return *u
}

// wsSessionScope returns the channels the session scope permits, or nil if the session has no scope.
func wsSessionScope(s *entity.Session) wsScope {
	if s == nil || !s.HasScope() {
		return nil
	}

	attr := acl.ScopeAttr(s.AuthScope)
	scope := make(wsScope, len(acl.ChannelScopes))

	for channel, channelScope := range acl.ChannelScopes {
		scope[channel] = channelScope.Permits(attr)
	}

	return scope
}

// Permits reports whether the scope permits events on the channel; a scope permits no channel it does not list.
func (scope wsScope) Permits(channel acl.Resource) bool {
	if scope == nil {
		return true
	}

	return scope[channel]
}

// wsDelivery returns the event name a connection receives for the topic, and reports whether the
// connection is authorized to receive it at all. A client session receives nothing, whatever its
// account may subscribe to: clients and agents read through the REST API.
func wsDelivery(topic, sid string, user entity.User, client wsClientRole, scope wsScope) (ev string, ok bool) {
	ch := strings.Split(topic, ".")
	ev = topic
	channel := acl.Resource(ch[0])

	if len(ch) == 4 {
		ev = strings.Join(ch[2:4], ".")
		channel = acl.Resource(ch[2])
	}

	if client.Present {
		return ev, false
	}

	// Refuse channels the session scope excludes, as the REST endpoints serving the same data do.
	if !scope.Permits(channel) {
		return ev, false
	}

	switch len(ch) {
	case 2, 3:
		// Two-part topics and three-part ones such as audit.log.info.
		res := acl.Resource(ch[0])

		return ev, acl.Events.AllowAll(res, user.AclRole(), wsSubscribePerms)
	case 4:
		switch {
		case acl.Events.AllowAll(acl.Resource(ch[2]), user.AclRole(), wsSubscribePerms):
			return ev, true
		case acl.ChannelUser.Equal(ch[0]) && ch[1] == user.GetUID():
			// Addressed to a matching user uid.
			return ev, true
		case acl.ChannelSession.Equal(ch[0]) && ch[1] == sid:
			// Addressed to a matching session id.
			return ev, true
		}
	}

	return ev, false
}

// wsActivityChannels lists the channels whose events report indexing, import and upload progress.
var wsActivityChannels = map[acl.Resource]bool{
	acl.ChannelIndex:  true,
	acl.ChannelImport: true,
	acl.ChannelUpload: true,
}

// wsUsageConfigs holds the client config of the last config.updated event for each role whose usage
// figures it restricts, so a restricted copy is normally built once per event and role.
var wsUsageConfigs = struct {
	sync.Mutex
	src    *config.ClientConfig
	byRole map[acl.Role]*config.ClientConfig
}{}

// wsConfigPayload returns the fields of a config event with the usage figures the role may see. A config
// it cannot read is withheld from roles whose usage figures are restricted.
func wsConfigPayload(role acl.Role, fields event.Data) event.Data {
	grants := acl.Grants{
		acl.ResourceUsers:  acl.Rules[acl.ResourceUsers][role],
		acl.ResourcePhotos: acl.Rules[acl.ResourcePhotos][role],
	}

	// A sample with every figure set shows whether the role's grants restrict any of them.
	sample := config.Usage{FilesTotal: 1, UsersUsedPct: 1}

	if sample.ForGrants(grants) == sample {
		return fields
	}

	cfg, ok := fields["config"].(*config.ClientConfig)

	if _, found := fields["config"]; found && (!ok || cfg == nil) {
		return event.Data{}
	} else if !found {
		return fields
	}

	usage := cfg.Usage.ForGrants(grants)

	if usage == cfg.Usage {
		return fields
	}

	wsUsageConfigs.Lock()
	defer wsUsageConfigs.Unlock()

	if wsUsageConfigs.src != cfg {
		wsUsageConfigs.src = cfg
		wsUsageConfigs.byRole = make(map[acl.Role]*config.ClientConfig)
	}

	restricted, found := wsUsageConfigs.byRole[role]

	if !found {
		copied := *cfg
		copied.Usage = usage
		restricted = &copied
		wsUsageConfigs.byRole[role] = restricted
	}

	return event.Data{"config": restricted}
}

// wsPayload returns the fields a recipient receives with the event. Progress events keep their fields
// only for roles with access to all files; other recipients receive the event name alone.
func wsPayload(topic string, user entity.User, fields event.Data) event.Data {
	ch := strings.Split(topic, ".")

	if acl.ChannelConfig.Equal(ch[0]) || len(ch) == 4 && acl.ChannelConfig.Equal(ch[2]) {
		return wsConfigPayload(user.AclRole(), fields)
	}

	progress := wsActivityChannels[acl.Resource(ch[0])] || len(ch) == 4 && wsActivityChannels[acl.Resource(ch[2])]

	if !progress || acl.Rules.Allow(acl.ResourceFiles, user.AclRole(), acl.AccessAll) {
		return fields
	}

	return event.Data{}
}

// wsOutgoing returns the event name and fields a connection receives for a message, and reports
// whether it receives the message at all.
func wsOutgoing(topic, sid string, user entity.User, client wsClientRole, scope wsScope, fields event.Data) (ev string, data event.Data, ok bool) {
	if ev, ok = wsDelivery(topic, sid, user, client, scope); !ok {
		return ev, nil, false
	}

	return ev, wsPayload(topic, user, fields), true
}

// wsSendRecording sends whether actions can be recorded to a connection that receives the changes of this status, since those
// before it was opened are not repeated.
func wsSendRecording(sid string, user entity.User, client wsClientRole, scope wsScope, ws *websocket.Conn, writeMutex *sync.Mutex) {
	if !audit.Enabled() || !slices.Contains(wsTopics(get.Config().Public()), audit.StatusEvent) {
		return
	}

	// A change that is sent meanwhile must not be followed by the previous status.
	for {
		recording := audit.CurrentStatus().Recording
		ev, data, ok := wsOutgoing(audit.StatusEvent, sid, user, client, scope, event.Data{"recording": recording})

		if !ok {
			return
		}

		wsSendMessage(ev, data, ws, writeMutex)

		if audit.CurrentStatus().Recording == recording {
			break
		}
	}

	// Finds out in the background if the last write was a while ago, and publishes a change.
	audit.Probe(0)
}

// wsWriter initializes a WebSocket writer for sending messages.
func wsWriter(ws *websocket.Conn, writeMutex *sync.Mutex, connId string) {
	pingTicker := time.NewTicker(time.Duration(wsPingInterval.Load()))
	sessionChecked := time.Now()

	// Subscribe to events.
	e := event.Subscribe(wsTopics(get.Config().Public())...)

	// Set once the connection is reported as narrowed by its client role.
	reported := false

	defer func() {
		pingTicker.Stop()
		event.Unsubscribe(e)
		_ = ws.Close()

		wsRelease(connId)
	}()

	for {
		select {
		case <-pingTicker.C:
			// Close the connection once the session it authenticated with has ended, and use the current account otherwise.
			if time.Since(sessionChecked) >= time.Duration(wsSessionCheckInterval.Load()) {
				sessionChecked = time.Now()

				if !wsSessionActive(connId) {
					wsClose(ws, writeMutex, websocket.ClosePolicyViolation, "session ended")
					return
				}

				wsRefreshUser(connId)
			}

			writeMutex.Lock()

			if err := ws.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil {
				writeMutex.Unlock()
				return
			} else if err := ws.WriteMessage(websocket.PingMessage, []byte{}); err != nil {
				writeMutex.Unlock()
				return
			}

			writeMutex.Unlock()
		case msg := <-e.Receiver:
			wsAuth.mutex.RLock()

			sid := wsAuth.sid[connId] // Session ID.
			// rid := wsAuth.rid[connId]  // Session RefID.
			user := entity.UnknownUser      // User.
			client := wsAuth.client[connId] // Client role, absent without a client.
			scope := wsAuth.scope[connId]   // Channels the session scope permits, nil if unrestricted.

			if hit, ok := wsAuth.user[connId]; ok {
				user = hit
			}

			wsAuth.mutex.RUnlock()

			// Send the message only to authorized recipients.
			if ev, data, ok := wsOutgoing(msg.Topic(), sid, user, client, scope, msg.Fields); ok {
				wsSendMessage(ev, data, ws, writeMutex)
			} else if !reported && client.Present {
				// Report once per connection when the client role is what narrows it, so an
				// integration that goes quiet has a reason to read.
				if _, byAccount := wsDelivery(msg.Topic(), sid, user, wsClientRole{}, scope); byAccount {
					reported = true
					log.Debugf("websocket: client role %s receives no %s", clean.LogQuote(client.Role.String()), clean.Log(msg.Topic()))
				}
			}
		}
	}
}
