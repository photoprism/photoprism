package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

// routeActivity lists what the routes of the API record, or why they do not.
var routeActivity = activitytest.ReadOnly(map[string]string{
	// Pictures and files.
	"PUT /photos/:uid":                             "update/photo, label/create",
	"POST /photos/:uid/approve":                    "update/photo, delete/restore",
	"POST /photos/:uid/files/:file_uid/primary":    "update/file",
	"POST /photos/:uid/files/:file_uid/unstack":    "update/file, update/merge",
	"PUT /photos/:uid/files/:file_uid/orientation": "update/file, update/merge",
	"DELETE /photos/:uid/files/:file_uid":          "delete/delete",
	"POST /photos/:uid/like":                       "update/photo",
	"DELETE /photos/:uid/like":                     "update/photo",
	"POST /photos/:uid/label":                      "update/photo, label/create",
	"DELETE /photos/:uid/label/:id":                "update/photo",
	"PUT /photos/:uid/label/:id":                   "update/photo, label/update",
	"POST /markers":                                "update/photo, subject/create",
	"PUT /markers/:marker_uid":                     "update/photo, update/batch, subject/create, subject/update",
	"DELETE /markers/:marker_uid/subject":          "update/photo, update/batch, subject/delete",
	"PUT /faces/:id":                               "subject/update, update/batch",
	"PUT /batch/photos/edit":                       "update/batch, album/create, label/create",
	"POST /batch/photos/edit":                      "update/batch, album/create, label/create",
	"POST /batch/photos/approve":                   "update/batch, delete/restore",
	"POST /batch/photos/private":                   "update/batch",
	"POST /batch/photos/archive":                   "delete/archive",
	"POST /batch/photos/restore":                   "delete/restore",
	"POST /batch/photos/delete":                    "delete/archive, delete/delete, delete/empty_archive",
	"POST /vision/labels":                          "exempt: returns the result of a model and stores nothing",
	"POST /vision/nsfw":                            "exempt: returns the result of a model and stores nothing",
	"POST /vision/face":                            "exempt: returns the result of a model and stores nothing",
	"POST /vision/caption":                         "exempt: returns the result of a model and stores nothing",

	// Albums, labels, people, cameras, and lenses.
	"POST /albums":                    "album/create",
	"PUT /albums/:uid":                "album/update",
	"DELETE /albums/:uid":             "album/delete, link/delete",
	"POST /albums/:uid/like":          "album/update",
	"DELETE /albums/:uid/like":        "album/update",
	"POST /albums/:uid/clone":         "album/update",
	"POST /albums/:uid/photos":        "album/update, update/batch, delete/restore",
	"DELETE /albums/:uid/photos":      "album/update",
	"POST /batch/albums/delete":       "album/delete, link/delete",
	"POST /albums/:uid/links":         "link/create",
	"PUT /albums/:uid/links/:link":    "link/update",
	"DELETE /albums/:uid/links/:link": "link/delete",
	"PUT /labels/:uid":                "label/update",
	"POST /labels/:uid/like":          "label/update",
	"DELETE /labels/:uid/like":        "label/update",
	"POST /batch/labels/delete":       "label/delete",
	"PUT /subjects/:uid":              "subject/update, subject/merge",
	"POST /subjects/:uid/like":        "subject/update",
	"DELETE /subjects/:uid/like":      "subject/update",
	"PUT /cameras/:id":                "camera/update",
	"PUT /lenses/:id":                 "lens/update",

	// Downloads, uploads, and services. Without a parameter, some of the downloads only show the content.
	"GET /dl/:file":                    "download/original, download/export",
	"GET /photos/:uid/dl":              "download/original, download/export",
	"GET /photos/:uid/yaml":            "download/export",
	"GET /t/:thumb/:token/:size":       "download/export",
	"GET /videos/:hash/:token/:format": "download/original, download/export",
	"GET /albums/:uid/dl":              "download/zip",
	"GET /files/:hash/:name":           "exempt: shows a document, and viewing is not recorded",
	"POST /zip":                        "download/zip",
	"GET /zip/:filename":               "download/zip",
	"POST /users/:uid/upload/:token":   "exempt: the files are recorded when they are processed",
	"PUT /users/:uid/upload/:token":    "upload/upload, album/create, update/merge",
	"POST /import/*path":               "upload/import, album/create, update/merge",
	"DELETE /import":                   "exempt: stops the import, which records what it has added",
	"POST /index":                      "delete/delete, update/merge",
	"DELETE /index":                    "exempt: stops the indexing and changes no picture",
	"POST /services":                   "config/service",
	"PUT /services/:id":                "config/service",
	"DELETE /services/:id":             "config/service",
	"POST /services/:id/upload":        "service/upload",

	// Sessions, accounts, and apps.
	"POST /session":                        "session/login, account/create, account/role, account/update, account/passcode",
	"POST /sessions":                       "session/login, account/create, account/role, account/update, account/passcode",
	"DELETE /session":                      "session/logout",
	"DELETE /session/:id":                  "session/logout, account/client",
	"DELETE /sessions/:id":                 "session/logout, account/client",
	"GET /oidc/login":                      "exempt: redirects to the identity provider",
	"GET /oidc/redirect":                   "session/login, account/create, account/role, account/update",
	"PUT /users/:uid":                      "account/role, account/update, account/restore",
	"PUT /users/:uid/password":             "account/password, session/confirm_password",
	"POST /users/:uid/passcode":            "account/passcode, session/confirm_password",
	"POST /users/:uid/passcode/confirm":    "account/passcode",
	"POST /users/:uid/passcode/activate":   "account/passcode",
	"POST /users/:uid/passcode/deactivate": "account/passcode, session/confirm_password",
	"POST /users/:uid/avatar":              "exempt: avatars are not part of the library",
	"DELETE /users/:uid/grants/:grant":     "account/client",
	"POST /oauth/token":                    "session/login, account/client",
	"POST /oauth/revoke":                   "session/logout, account/client",
	"GET /oauth/authorize":                 "session/login", // Refused sign-ins to an instance on a Portal.
	"POST /oauth/consent":                  "exempt: shows what the app requests",
	"POST /oauth/consent/approve":          "account/client",
	"POST /oauth/consent/deny":             "exempt: the app gets no access",
	"GET /oauth/logout":                    "session/logout",
	"POST /oauth/logout":                   "session/logout",
	"POST /oauth/userinfo":                 "exempt: only reads",

	// Cluster and configuration.
	"POST /cluster/nodes/register": "account/client",
	"PATCH /cluster/nodes/:uuid":   "account/client",
	"DELETE /cluster/nodes/:uuid":  "account/client",
	"GET /cluster/theme":           "exempt: sends the interface theme",
	"POST /config/options":         "config/options",
	"POST /settings":               "config/settings",
	"PUT /connect/:name":           "config/activate",
	"POST /server/stop":            "config/restart",
	"DELETE /errors":               "config/clear_log",
	"POST /mcp":                    "exempt: the tools only search and read",
	"GET /mcp":                     "exempt: the tools only search and read",
	"DELETE /mcp":                  "exempt: ends the protocol session in memory",
	"GET /ws":                      "exempt: sends events to the web interface",
	"OPTIONS /*any":                "exempt: answers preflight requests",
	"ANY /echo":                    "exempt: returns the request in debug mode",
}, `
GET /albums
GET /albums/:uid
GET /albums/:uid/links
GET /albums/:uid/t/:token/:size
GET /cameras
GET /cluster
GET /cluster/health
GET /cluster/metrics
GET /cluster/nodes
GET /cluster/nodes/:uuid
GET /config
GET /config/options
GET /errors
GET /faces
GET /faces/:id
GET /files/:hash
GET /folders/import
GET /folders/import/*path
GET /folders/originals
GET /folders/originals/*path
GET /folders/t/:uid/:token/:size
GET /geo
GET /geo/:format
GET /labels
GET /labels/:uid/t/:token/:size
GET /lenses
GET /metrics
GET /moments/time
GET /oauth/userinfo
GET /photos
GET /photos/:uid
GET /photos/view
GET /places/reverse
GET /places/search
GET /services
GET /services/:id
GET /services/:id/folders
GET /session
GET /session/:id
GET /sessions/:id
GET /settings
GET /status
GET /subjects
GET /subjects/:uid
GET /svg/album
GET /svg/broken
GET /svg/camera
GET /svg/cover
GET /svg/face
GET /svg/file
GET /svg/folder
GET /svg/label
GET /svg/photo
GET /svg/portrait
GET /svg/raw
GET /svg/uncached
GET /svg/user
GET /svg/video
GET /users/:uid/grants
GET /users/:uid/sessions
`)

// webDAVRoutes lists what the WebDAV methods record in addition to the sign-in, or why they do not.
var webDAVRoutes = map[string]string{
	"PUT":       "webdav/upload, update/photo, session/login",
	"LOCK":      "webdav/upload, session/login",
	"DELETE":    "webdav/delete, session/login",
	"MKCOL":     "webdav/mkcol, session/login",
	"MOVE":      "webdav/move, session/login",
	"COPY":      "webdav/copy, session/login",
	"PROPPATCH": "webdav/proppatch, session/login",
	"GET":       "webdav/download, session/login",
	"POST":      "webdav/download, session/login",
	"UNLOCK":    "session/login",
	"HEAD":      "session/login",
	"OPTIONS":   "session/login",
	"PROPFIND":  "session/login",
	"PATCH":     "session/login",
}

// webRoutes lists the other routes of the web server.
var webRoutes = activitytest.ReadOnly(map[string]string{
	"GET /s/:token":                 "exempt: opens the web interface, which signs in with the token",
	"GET /s/:token/:shared":         "exempt: opens the web interface, which signs in with the token",
	"GET /s/:token/:shared/preview": "exempt: shows an image of the shared pictures, and viewing is not recorded",
	"GET /.well-known/jwks.json":    "exempt: sends the public keys, the first of which is created automatically",
	"GET /":                         "exempt: redirects to the web interface",
	"ANY /library/*path":            "exempt: sends the web interface",
}, `
ANY /.well-known/oauth-authorization-server
GET /.well-known/oauth-protected-resource/api/v1/mcp
ANY /.well-known/openid-configuration
GET /_rainbow
GET /_splash
GET /favicon.ico
ANY /health
ANY /healthz
ANY /livez
ANY /manifest.json
ANY /readyz
ANY /robots.txt
GET /static/*filepath
GET /sw-scope-cleanup.js
GET /sw.js
GET /workbox-:hash
`)

// newTestRoutes returns a router with all routes of the server and the base path of the API.
func newTestRoutes(t *testing.T) (router *gin.Engine, base string) {
	t.Helper()

	conf := get.Config()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	// The routes of custom files and of the API documentation depend on the environment.
	customPath := conf.Options().CustomAssetsPath
	conf.Options().CustomAssetsPath = ""
	require.NoDirExists(t, conf.WebStoragePath())

	mode, api, docs := gin.Mode(), APIv1, registerAPIDocs
	registerAPIDocs = nil
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() {
		gin.SetMode(mode)
		APIv1, registerAPIDocs, conf.Options().CustomAssetsPath = api, docs, customPath
	})
	router = gin.New()
	base = conf.BaseUri(config.ApiUri)
	APIv1 = router.Group(base)
	registerRoutes(router, conf)
	registerHealthRoutes(router, conf)

	return router, base
}

// TestRouteActivity fails if it is not known whether a route must be recorded.
func TestRouteActivity(t *testing.T) {
	router, base := newTestRoutes(t)

	var apiRoutes, otherRoutes gin.RoutesInfo
	var methods []string

	for _, r := range router.Routes() {
		switch {
		case strings.HasPrefix(r.Path, base+"/"):
			apiRoutes = append(apiRoutes, r)
		case hasCollectionPath(r.Path, WebDAVOriginals), hasCollectionPath(r.Path, WebDAVImport):
			if !slices.Contains(methods, r.Method) {
				methods = append(methods, r.Method)
			}
		default:
			otherRoutes = append(otherRoutes, r)
		}
	}

	require.NotEmpty(t, apiRoutes)
	activitytest.Classify(t, activitytest.RouteNames(apiRoutes, base), routeActivity)
	activitytest.Classify(t, activitytest.RouteNames(otherRoutes, ""), webRoutes)
	activitytest.Classify(t, methods, webDAVRoutes)

	for method := range webDAVActions {
		require.Contains(t, methods, method)
	}
}
