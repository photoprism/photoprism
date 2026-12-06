package api

import (
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
)

// wsTimeout specifies the timeout duration for WebSocket connections.
var wsTimeout = 90 * time.Second

// wsPingInterval specifies how often a ping is sent to an open WebSocket connection, in nanoseconds.
var wsPingInterval = wsDuration(15 * time.Second)

// wsSessionCheckInterval specifies the minimum time between two session checks of an open connection, in
// nanoseconds; the check runs with the next ping after it has passed.
var wsSessionCheckInterval = wsDuration(time.Minute)

// wsDuration returns a duration that can be read and changed while connections are open.
func wsDuration(d time.Duration) *atomic.Int64 {
	v := &atomic.Int64{}
	v.Store(int64(d))

	return v
}

// wsSubPerm specifies the permissions required to subscribe to a channel.
var wsSubscribePerms = acl.Permissions{acl.ActionSubscribe}

// wsClientRole is the role of the API client a session authenticates. Present distinguishes a session
// that authenticates none from one whose role is acl.RoleNone, which Client.AclRole also returns for a
// role the running edition does not list.
type wsClientRole struct {
	Role    acl.Role
	Present bool
}

// wsScope holds whether a session scope permits each channel in acl.ChannelScopes; nil permits all channels.
type wsScope map[acl.Resource]bool

// wsAuth maps connection IDs to the principals of a session and its session IDs. Roles are stored as
// resolved values, so the delivery loop holds no entity another request may be mutating.
var wsAuth = struct {
	sid    map[string]string
	rid    map[string]string
	user   map[string]entity.User
	client map[string]wsClientRole
	scope  map[string]wsScope
	mutex  sync.RWMutex
}{
	sid:    make(map[string]string),
	rid:    make(map[string]string),
	user:   make(map[string]entity.User),
	client: make(map[string]wsClientRole),
	scope:  make(map[string]wsScope),
}

// wsConnection upgrades the HTTP server connection to the WebSocket protocol.
var wsConnection = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// wsClient represents information about the WebSocket client.
type wsClient struct {
	AuthToken string `json:"session"` //nolint:gosec // API payload field used for websocket auth handshake.
	CssUri    string `json:"css"`
	JsUri     string `json:"js"`
	Version   string `json:"version"`
}
