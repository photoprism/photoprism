package activity

import (
	"maps"
	"time"

	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// Channel is a group of actions.
type Channel string

// Channels of recorded actions.
const (
	ChannelWebDAV   Channel = "webdav"
	ChannelUpload   Channel = "upload"
	ChannelDownload Channel = "download"
	ChannelService  Channel = "service"
	ChannelLink     Channel = "link"
	ChannelDelete   Channel = "delete"
	ChannelUpdate   Channel = "update"
	ChannelAlbum    Channel = "album"
	ChannelLabel    Channel = "label"
	ChannelSubject  Channel = "subject"
	ChannelCamera   Channel = "camera"
	ChannelLens     Channel = "lens"
	ChannelConfig   Channel = "config"
	ChannelSession  Channel = "session"
	ChannelAccount  Channel = "account"
	ChannelAudit    Channel = "audit"
)

// Channels lists the channels of recorded actions.
var Channels = []Channel{
	ChannelWebDAV, ChannelUpload, ChannelDownload, ChannelService, ChannelLink, ChannelDelete, ChannelUpdate, ChannelAlbum,
	ChannelLabel, ChannelSubject, ChannelCamera, ChannelLens, ChannelConfig, ChannelSession, ChannelAccount, ChannelAudit,
}

// Action is what was done, within a channel.
type Action string

// Actions of several channels.
const (
	ActionCreate   Action = "create"
	ActionUpdate   Action = "update"
	ActionDelete   Action = "delete"
	ActionRestore  Action = "restore"
	ActionMerge    Action = "merge"
	ActionUpload   Action = "upload"
	ActionPassword Action = "password"
)

// Actions of the webdav channel, besides ActionUpload and ActionDelete.
const (
	ActionMkcol     Action = "mkcol"
	ActionMove      Action = "move"
	ActionCopy      Action = "copy"
	ActionProppatch Action = "proppatch"
	ActionDownload  Action = "download"
)

// Actions of the upload and download channels.
const (
	ActionImport   Action = "import"
	ActionOriginal Action = "original"
	ActionExport   Action = "export"
	ActionZip      Action = "zip"
)

// Actions of the delete channel, besides ActionRestore and ActionDelete.
const (
	ActionArchive      Action = "archive"
	ActionEmptyArchive Action = "empty_archive"
)

// Actions of the update channel.
const (
	ActionPhoto Action = "photo"
	ActionFile  Action = "file"
	ActionBatch Action = "batch"
)

// Actions of the config channel.
const (
	ActionOptions  Action = "options"
	ActionSettings Action = "settings"
	ActionService  Action = "service"
	ActionActivate Action = "activate"
	ActionRestart  Action = "restart"
	ActionClearLog Action = "clear_log"
	ActionBackup   Action = "backup"
	ActionKeys     Action = "keys"
)

// Actions of the session channel.
const (
	ActionLogin           Action = "login"
	ActionLogout          Action = "logout"
	ActionConfirmPassword Action = "confirm_password"
)

// Actions of the account channel, besides those of several channels.
const (
	ActionRename   Action = "rename"
	ActionRole     Action = "role"
	ActionPasscode Action = "passcode"
	ActionClient   Action = "client"
)

// Actions of the audit channel, besides ActionRestore.
const (
	ActionStart      Action = "start"
	ActionStop       Action = "stop"
	ActionGap        Action = "gap"
	ActionBreak      Action = "break"
	ActionCheckpoint Action = "checkpoint"
	ActionReset      Action = "reset"
)

// Sources tell through which kind of access an action was performed.
const (
	SourceWeb    = "web"    // Session of the web interface, or of a script that signs in like it.
	SourceApp    = "app"    // App password.
	SourceOAuth  = "oauth"  // OAuth client.
	SourceWebDAV = "webdav" // WebDAV request.
	SourceShare  = "share"  // Visitor of a share link.
	SourceToken  = "token"  // Static download token, or a preview token that identifies only the account.
	SourceCLI    = "cli"    // Command.
	SourceWorker = "worker" // Background job.
	SourceSystem = "system" // The log itself, or the configuration that changes the initial admin.
)

// Sources lists the sources of recorded actions.
var Sources = []string{SourceWeb, SourceApp, SourceOAuth, SourceWebDAV, SourceShare, SourceToken, SourceCLI, SourceWorker, SourceSystem}

// Outcomes lists the outcomes of recorded actions.
var Outcomes = []string{status.Succeeded, status.Granted, status.Denied, status.Failed, status.Canceled}

// Entry describes one recorded action.
type Entry struct {
	Actor
	OwnerUID string
	Channel  Channel
	Action   Action
	Outcome  string // Token from pkg/log/status.
	Status   int
	Severity level.Severity // Info if it is not set.
	Path     string
	Message  string
	Data     map[string]any
	Targets  []Target
	Time     time.Time // Set by Record if it is zero.
}

// Target is an affected item and what changed about it.
type Target struct {
	UID     string
	Changes changes.Changes
}

// Actor identifies who caused an action, and how.
type Actor struct {
	UserUID, UserName, UserRole, ClientUID, ClientName string
	AuthProvider, AuthMethod, SessionRef, Source       string
	Endpoint                                           string // HTTP method and route pattern, never the URL.
	ClientIP, RemoteAddr, ForwardedFor, UserAgent      string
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

// Undetermined marks an entry about an item that may have been changed, but could not be read to compare it.
func Undetermined(e Entry) Entry {
	e.Outcome, e.Severity, e.Message = status.Failed, level.Warning, "changes could not be determined"

	return e
}
