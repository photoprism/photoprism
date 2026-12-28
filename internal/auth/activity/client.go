package activity

import (
	"cmp"
	"errors"
	"maps"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// clientFields tells how the fields of entity.Client are compared. Only the names of changed fields are recorded.
var clientFields = changes.FieldMap{
	"ClientUID":    {Ignore: "identifies the client"},
	"NodeUUID":     {Secret: true},
	"UserUID":      {Secret: true},
	"UserName":     {Ignore: "follows the account"},
	"AppName":      {Ignore: "reported by the instance"},
	"AppVersion":   {Ignore: "reported by the instance"},
	"ClientName":   {Secret: true},
	"DisplayName":  {Secret: true},
	"NameSrc":      {Ignore: "source of the name"},
	"ClientRole":   {Secret: true},
	"ClientType":   {Secret: true},
	"ClientURL":    {Secret: true},
	"AuthProvider": {Secret: true},
	"AuthMethod":   {Secret: true},
	"AuthScope":    {Secret: true},
	"AuthExpires":  {Secret: true},
	"AuthTokens":   {Secret: true},
	"AuthEnabled":  {Secret: true},
	"RefreshToken": {Secret: true},
	"IdToken":      {Secret: true},
	"DataJSON":     {Ignore: "compared as clientDataFields"},
	"LastActive":   {Ignore: "not a change of a user"},
	"CreatedAt":    {Ignore: "set automatically"},
	"UpdatedAt":    {Ignore: "set automatically"},
	"DeletedAt":    {Ignore: "recorded as delete or restore"},
}

// clientDataFields tells how the fields of entity.ClientData are compared. The groups that have access to an instance
// are recorded with their values, as they decide who can sign in with which role.
var clientDataFields = changes.FieldMap{
	"labels":          {Secret: true},
	"database":        {Secret: true},
	"theme":           {Ignore: "version the instance has installed"},
	"rotatedAt":       {Ignore: "time of a changed secret"},
	"siteUrl":         {Secret: true},
	"clusterUUID":     {Secret: true},
	"serviceKind":     {Secret: true},
	"serviceFeatures": {Secret: true},
	"allowGroups":     {},
	"allowGroupRoles": {},
	"groupsFullView":  {},
	"groupsSrc":       {Ignore: "source of the groups"},
	"redirectUris":    {Secret: true},
}

// Client compares the stored state of an OAuth client or cluster node before and after an action, whatever part of it
// was carried out. It is nil while recording is off, which all methods accept.
type Client struct {
	actor   Actor
	uid     string
	name    string // Name of the client, or the UUID of the node, if it could not be read.
	before  clientState
	unknown bool // The client could not be read, so a comparison is not possible.
	data    map[string]any
}

// clientState is what a client has stored, where the secret is only compared.
type clientState struct {
	exists, deleted bool
	client          entity.Client
	data            entity.ClientData
	secret          string
}

// TrackClient reads the stored state of the client, so that Record can tell what the action has changed. A client that
// does not exist yet is recorded as created.
func TrackClient(actor Actor, uid string) *Client {
	if !Enabled() || rnd.InvalidUID(uid, entity.ClientUID) {
		return nil
	}

	before, err := readClient(uid)

	if err != nil {
		event.SystemError([]string{"audit", "read client %s", status.Error(err)}, clean.Log(uid))
	}

	return &Client{actor: actor, uid: uid, before: before, unknown: err != nil}
}

// RecordNewClient records that the client was created.
func RecordNewClient(actor Actor, uid string, httpStatus int) {
	if Enabled() && rnd.IsUID(uid, entity.ClientUID) {
		(&Client{actor: actor, uid: uid}).Record(httpStatus)
	}
}

// Record reads the client again and records what was changed since TrackClient.
func (m *Client) Record(httpStatus int) {
	if m == nil {
		return
	}

	after, err := readClient(m.uid)

	if err != nil {
		event.SystemError([]string{"audit", "read client %s", status.Error(err)}, clean.Log(m.uid))
	}

	if m.unknown || err != nil {
		e := NewClientEntry(m.actor, ActionUpdate, m.before.client.UserUID, map[string]any{"client": cmp.Or(m.before.client.ClientName, after.client.ClientName, m.name)}, m.uid)
		maps.Copy(e.Data, m.data)
		e.Status = httpStatus
		Record(Undetermined(e))
		return
	}

	existed, exists := m.before.exists && !m.before.deleted, after.exists && !after.deleted

	var op Action

	switch {
	case m.before.exists && !after.exists, existed && !exists:
		op, after = ActionDelete, m.before
	case !exists && len(m.data) == 0:
		return
	case !exists:
		// Something else was changed about a client that was deleted before.
		op = ActionUpdate
	case !m.before.exists:
		op = ActionCreate
	case !existed:
		op = ActionRestore
	default:
		op = ActionUpdate
	}

	c, err := after.compare(m.before)

	if err != nil {
		event.SystemError([]string{"audit", "compare client %s", status.Error(err)}, clean.Log(m.uid))
	}

	if op == ActionUpdate && len(c) == 0 && len(m.data) == 0 {
		return
	}

	e := NewClientEntry(m.actor, op, after.client.UserUID, map[string]any{"name": after.client.UserName, "client": after.client.ClientName})
	maps.Copy(e.Data, m.data)
	e.Status = httpStatus
	e.Targets = append(e.Targets, Target{UID: m.uid, Changes: c})

	Record(e)
}

// compare returns the changes since an earlier state.
func (s clientState) compare(before clientState) (changes.Changes, error) {
	c, err := changes.Compare(before.client, s.client, clientFields)
	data, dataErr := changes.Compare(before.data, s.data, clientDataFields)

	if c == nil {
		c = make(changes.Changes)
	}

	maps.Copy(c, data)

	if before.secret != s.secret {
		c["ClientSecret"] = changes.Change{Secret: true}
	}

	return c, errors.Join(err, dataErr)
}

// readClient returns the stored state of a client, which does not exist if there is no error.
func readClient(uid string) (result clientState, err error) {
	var clients []entity.Client
	var secrets []entity.Password

	if err = entity.UnscopedDb().Where("client_uid = ?", uid).Limit(1).Find(&clients).Error; err != nil || len(clients) == 0 {
		return result, err
	} else if err = entity.UnscopedDb().Where("uid = ?", uid).Limit(1).Find(&secrets).Error; err != nil {
		return result, err
	}

	result.client = clients[0]
	result.exists, result.deleted, result.data = true, result.client.Deleted(), *result.client.GetData()

	if len(secrets) > 0 {
		result.secret = secrets[0].Hash
	}

	return result, nil
}

// Clients are the tracked records of a cluster node, which can have more than one.
type Clients []*Client

// TrackNode reads the stored state of all clients that hold the node UUID, like TrackClient.
func TrackNode(actor Actor, nodeUUID string) (result Clients) {
	if !Enabled() || nodeUUID == "" {
		return nil
	}

	var clients []entity.Client

	if err := entity.UnscopedDb().Where("node_uuid = ?", nodeUUID).Order("client_uid").Find(&clients).Error; err != nil {
		event.SystemError([]string{"audit", "read node %s", status.Error(err)}, clean.Log(nodeUUID))
		return Clients{{actor: actor, name: nodeUUID, unknown: true}}
	}

	for i := range clients {
		if m := TrackClient(actor, clients[i].ClientUID); m != nil {
			result = append(result, m)
		}
	}

	return result
}

// Set adds a value about something that the stored client with the UID does not show, which is then recorded in any case.
func (m Clients) Set(uid, name string, value any) {
	for _, client := range m {
		// The clients of a node that could not be read have no UID.
		if client.uid != uid && client.uid != "" {
			continue
		} else if client.data == nil {
			client.data = make(map[string]any)
		}

		client.data[name] = value
	}
}

// Record records the changes of each client.
func (m Clients) Record(httpStatus int) {
	for _, client := range m {
		client.Record(httpStatus)
	}
}

// NewSessionEndedEntry returns an entry about the end of a session, app password, or access token that was not a
// sign-out. Only an app password is an access of its own, while other tokens and sessions are sign-ins.
func NewSessionEndedEntry(actor Actor, ended *entity.Session) Entry {
	userUID := ended.UserUID

	// A visitor has no account of their own.
	if ended.IsVisitor() {
		userUID = ""
	}

	e := NewClientEntry(actor, ActionDelete, userUID, map[string]any{"name": ended.GetUserName(), "client": ended.GetClientName(), "session": ended.RefID}, ended.ClientUID)

	if !ended.IsAppPassword() {
		delete(e.Data, "op")
		e.Channel, e.Action = ChannelSession, ActionLogout
	}

	return e
}

// NewAppPasswordEntry returns an entry about a new app password or access token, without its value.
func NewAppPasswordEntry(actor Actor, sess *entity.Session) Entry {
	return NewClientEntry(actor, ActionCreate, sess.UserUID, map[string]any{
		"name": sess.GetUserName(), "client": sess.GetClientName(), "scope": sess.Scope(), "expires": sess.SessExpires, "session": sess.RefID,
	})
}

// NewClientEntry returns an entry about an app password, connected app, or client that was created, updated, or deleted,
// which the operation tells. The account it belongs to and the UIDs that are not empty become its targets.
func NewClientEntry(actor Actor, op Action, userUID string, data map[string]any, uids ...string) Entry {
	e := Entry{Actor: actor, OwnerUID: userUID, Channel: ChannelAccount, Action: ActionClient, Outcome: status.Succeeded, Data: map[string]any{"op": string(op)}}

	maps.Copy(e.Data, data)

	for _, uid := range append([]string{userUID}, uids...) {
		if uid != "" {
			e.Targets = append(e.Targets, Target{UID: uid})
		}
	}

	return e
}
