package commands

import (
	"testing"

	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

// commandActivity lists what the commands record, or why they do not.
var commandActivity = activitytest.ReadOnly(map[string]string{
	"start":                "audit/start, audit/stop, account/create, account/password",
	"stop":                 "exempt: signals the server, which records that it stops",
	"index":                "delete/delete, update/merge",
	"mv":                   "upload/import, update/merge",
	"cp":                   "upload/import, update/merge",
	"download":             "upload/import, update/merge",
	"purge":                "delete/delete",
	"cleanup":              "delete/delete",
	"reset":                "audit/reset, account/delete, account/create, account/password, delete/delete",
	"restore":              "audit/restore, album/update",
	"backup":               "config/backup",
	"database backup":      "config/backup",
	"database restore":     "audit/restore",
	"database transfer":    "config/backup",
	"migrations transfer":  "config/backup",
	"migrate":              "exempt: changes the schema, not the content",
	"migrations run":       "exempt: changes the schema, not the content",
	"optimize":             "update/merge",
	"moments":              "exempt: creates automatic albums",
	"places update":        "exempt: updates the names of places automatically",
	"convert":              "exempt: creates preview files",
	"thumbs":               "exempt: creates thumbnails",
	"videos trim":          "update/file, update/merge",
	"videos remux":         "update/file, update/merge",
	"videos transcode":     "exempt: creates files for playback",
	"vision run":           "exempt: changes by models are not recorded",
	"vision reset":         "update/batch",
	"vision save":          "config/options",
	"faces update":         "exempt: matches faces automatically",
	"faces index":          "update/merge",
	"faces optimize":       "exempt: merges clusters of the same person",
	"faces migrate":        "exempt: computes embeddings again",
	"faces audit":          "exempt: repairs conflicting matches automatically",
	"faces reset":          "subject/update, update/merge",
	"cameras add":          "camera/create",
	"cameras update":       "camera/update",
	"cameras rm":           "camera/delete, update/batch",
	"lenses add":           "lens/create",
	"lenses update":        "lens/update",
	"lenses rm":            "lens/delete, update/batch",
	"passwd":               "account/password",
	"users add":            "account/create, account/restore, account/password",
	"users mod":            "account/rename, account/role, account/update, account/password, account/passcode, account/restore",
	"users rm":             "account/delete",
	"users reset":          "account/delete",
	"clients add":          "account/client",
	"clients mod":          "account/client",
	"clients rm":           "account/client",
	"clients reset":        "account/client",
	"auth add":             "account/client",
	"auth rm":              "account/client, session/logout",
	"auth reset":           "account/client",
	"auth jwt issue":       "account/client",
	"auth jwt inspect":     "exempt: checks a token",
	"auth jwt keys rotate": "config/keys",
	"cluster nodes mod":    "account/client",
	"cluster nodes rm":     "account/client",
	"cluster nodes rotate": "account/client",
	"cluster register":     "config/options, config/keys",
	"cluster join-token":   "config/keys",
	"cluster theme pull":   "exempt: installs files of the web interface",
	"mcp serve":            "exempt: the tools only search and read",
	"connect":              "config/activate",
}, `
	status
	find
	vision ls
	vision status
	vision sources
	faces status
	faces ls
	faces markers
	faces subjects
	faces conflicts
	faces stats
	cameras ls
	lenses ls
	videos ls
	videos info
	migrations ls
	users ls
	users legacy
	users show
	clients ls
	clients show
	cluster summary
	cluster health
	cluster nodes ls
	cluster nodes show
	auth ls
	auth show
	auth jwt keys ls
	auth jwt status
	show config
	show config-options
	show config-yaml
	show search-filters
	show file-formats
	show scopes
	show sources
	show thumb-sizes
	show video-sizes
	show metadata
	show commands
	version
	edition
	config
`)

// TestCommandActivity fails if it is not known whether a command must be recorded.
func TestCommandActivity(t *testing.T) {
	activitytest.Classify(t, activitytest.CommandNames(PhotoPrism, nil), commandActivity)
}
