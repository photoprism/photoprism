package activity

import (
	"maps"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/txt/clip"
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

const (
	// itemOverhead is the estimated memory an entry uses besides its path, message, data, and targets.
	itemOverhead = 4096
	// targetOverhead is the estimated memory a target uses besides its changes.
	targetOverhead = 160
	// maxItemBytes is the size above which the values of the changed fields are left out.
	maxItemBytes = 32 << 20
)

// item is an entry in the form in which it is stored.
type item struct {
	event   entity.AuditEvent
	targets []entity.AuditEventTarget
	fields  [][]string // Names of the changed fields of each target.
	size    int
	stored  bool // The entry was written, which only commitBatch reads and sets.

	obsolete func(tx *gorm.DB) bool // Reports in the transaction that the entry must not be written, if set.
}

// newItem converts an entry, so that the values it refers to can change once Record has returned. Every text is
// sanitized and fits its column, since a database that shortens it would invalidate the signature.
func newItem(e Entry) *item {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}

	if e.Severity == 0 {
		e.Severity = level.Info
	}

	it := &item{event: entity.AuditEvent{
		EventTime:    e.Time.UTC().Truncate(time.Second),
		UserUID:      cleanBytes(e.UserUID, 42),
		OwnerUID:     cleanBytes(e.OwnerUID, 42),
		UserName:     cleanText(e.UserName, 200),
		UserRole:     cleanText(e.UserRole, 64),
		ClientUID:    cleanBytes(e.ClientUID, 42),
		ClientName:   cleanText(e.ClientName, 200),
		AuthProvider: cleanBytes(e.AuthProvider, 128),
		AuthMethod:   cleanBytes(e.AuthMethod, 128),
		SessionRef:   cleanBytes(e.SessionRef, 16),
		Source:       cleanBytes(e.Source, 16),
		Endpoint:     cleanBytes(e.Endpoint, 255),
		ClientIP:     cleanText(e.ClientIP, 64),
		RemoteAddr:   cleanText(e.RemoteAddr, 64),
		ForwardedFor: cleanForwarded(e.ForwardedFor, 255),
		UserAgent:    cleanText(e.UserAgent, 512),
		Channel:      cleanBytes(string(e.Channel), 32),
		Action:       cleanBytes(string(e.Action), 32),
		Outcome:      cleanBytes(e.Outcome, 32),
		Status:       min(max(e.Status, 0), 999),
		Severity:     e.Severity,
		Path:         strings.Clone(clean.ClipMiddle(clean.Display(e.Path), 1024)),
		Message:      strings.Clone(clean.ClipMiddle(clean.Display(e.Message), 2048)),
		Data:         encodeData(e.Data, 4096),
	}}

	it.targets, it.fields = newTargets(e.Targets)

	if it.updateSize(); it.size > maxItemBytes {
		it.omitValues()
	}

	return it
}

// updateSize estimates the memory that the entry uses.
func (it *item) updateSize() {
	it.size = itemOverhead + len(it.event.Path) + len(it.event.Message) + len(it.event.Data)

	for _, t := range it.targets {
		it.size += targetOverhead + len(t.Changes)
	}
}

// omitValues keeps only the names of the changed fields where this saves memory.
func (it *item) omitValues() {
	for i := range it.targets {
		if names := encodeFields(it.fields[i]); len(names) < len(it.targets[i].Changes) {
			it.targets[i].Changes = names
		}
	}

	it.updateSize()
}

// newTargets converts the targets of an entry, merging those with the same UID, e.g. several files of a picture, and
// returns the names of the changed fields of each.
func newTargets(list []Target) (targets []entity.AuditEventTarget, fields [][]string) {
	if len(list) == 0 {
		return nil, nil
	}

	index := make(map[string]int, len(list))
	merged := make([]Target, 0, len(list))

	for _, t := range list {
		uid := cleanBytes(t.UID, 42)

		if uid == "" {
			continue
		} else if i, ok := index[uid]; ok {
			merged[i].Changes = mergeChanges(merged[i].Changes, t.Changes)
			continue
		}

		index[uid] = len(merged)
		merged = append(merged, Target{UID: uid, Changes: t.Changes})
	}

	targets = make([]entity.AuditEventTarget, len(merged))
	fields = make([][]string, len(merged))

	for i, t := range merged {
		targets[i] = entity.AuditEventTarget{TargetUID: t.UID, Changes: encodeChanges(t.Changes)}
		fields[i] = t.Changes.Fields()
	}

	return targets, fields
}

// mergeChanges returns the changes of a followed by those of b, without modifying either.
func mergeChanges(a, b changes.Changes) changes.Changes {
	if len(a) == 0 {
		return b
	} else if len(b) == 0 {
		return a
	}

	result := maps.Clone(a)

	for name, c := range b {
		if first, ok := result[name]; ok {
			c.Old, c.OldSrc, c.Secret = first.Old, first.OldSrc, c.Secret || first.Secret
		}

		result[name] = c
	}

	return result
}

// cleanText sanitizes a value for a column whose size is measured in characters. The result is a copy, as a part of a
// long value, such as a request header, would keep all of it in memory.
func cleanText(s string, size int) string {
	return strings.Clone(clean.DisplayRunes(s, size))
}

// cleanForwarded sanitizes a list of forwarded addresses. A long one keeps its end, where proxies add the address of
// the client that sent the request to them.
func cleanForwarded(s string, size int) string {
	return strings.Clone(strings.TrimSpace(clip.Middle(clean.Display(clip.Ends(s, 8*size)), size, 4*size/5)))
}

// cleanBytes sanitizes a value for a column whose size is measured in bytes.
func cleanBytes(s string, size int) string {
	return strings.Clone(clip.Bytes(clean.DisplayRunes(s, size), size))
}
