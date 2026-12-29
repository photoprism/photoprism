package server

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/api"
	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// readOnlyRoutes lists the routes that a role which may only view the library is not refused by, although they are not
// classified as read only, and why.
var readOnlyRoutes = map[string]string{
	"GET /files/:hash/:name":               "shows a document",
	"GET /photos/:uid/yaml":                "shows the metadata, see TestAttachments in package api for the download",
	"GET /t/:thumb/:token/:size":           "shows a preview, see TestAttachments in package api for the download",
	"GET /videos/:hash/:token/:format":     "shows a video, see TestAttachments in package api for the download",
	"GET /ws":                              "sends the events that the role may receive",
	"OPTIONS /*any":                        "answers preflight requests",
	"ANY /echo":                            "returns the request in debug mode",
	"POST /settings":                       "saves the own preferences only",
	"PUT /users/:uid":                      "own account, without role and access",
	"POST /users/:uid/avatar":              "own account",
	"PUT /users/:uid/password":             "own account",
	"POST /users/:uid/passcode":            "own account",
	"POST /users/:uid/passcode/confirm":    "own account",
	"POST /users/:uid/passcode/activate":   "own account",
	"POST /users/:uid/passcode/deactivate": "own account",
	"DELETE /users/:uid/grants/:grant":     "own account",
	"POST /session":                        "sign-in",
	"POST /sessions":                       "sign-in",
	"DELETE /session":                      "sign-out",
	"GET /oidc/login":                      "sign-in",
	"GET /oidc/redirect":                   "sign-in",
	"POST /oauth/token":                    "requires credentials of its own, and a token has the role of the account",
	"GET /oauth/authorize":                 "connects an app, which has the role of the account",
	"POST /oauth/consent":                  "connects an app, which has the role of the account",
	"POST /oauth/consent/approve":          "connects an app, which has the role of the account",
	"POST /oauth/consent/deny":             "connects an app, which has the role of the account",
	"GET /oauth/logout":                    "sign-out",
	"POST /oauth/logout":                   "sign-out",
	"PUT /connect/:name":                   "refuses an invalid token first, and then everyone but super admins",
}

// uncontrolledRoutes lists the routes that are not requested as admin for comparison, and why.
var uncontrolledRoutes = map[string]string{
	"POST /server/stop":            "stops the server",
	"POST /cluster/nodes/register": "only on a Portal",
	"PATCH /cluster/nodes/:uuid":   "only on a Portal",
	"DELETE /cluster/nodes/:uuid":  "only on a Portal",
	"GET /cluster/theme":           "only on a Portal",
	"POST /oauth/revoke":           "requires the token that is revoked",
	"DELETE /session/:id":          "refuses an ID that is not that of the own session",
	"DELETE /sessions/:id":         "refuses an ID that is not that of the own session",
}

// routeParam matches a parameter in the path of a route.
var routeParam = regexp.MustCompile(`[:*]\w+`)

// setReadOnlyRole lets guests see the whole library without any other permission until the test ends.
func setReadOnlyRole(t *testing.T) {
	t.Helper()

	view := acl.Grant{acl.AccessAll: true, acl.AccessLibrary: true, acl.AccessShared: true, acl.AccessPrivate: true, acl.AccessArchived: true, acl.ActionSearch: true, acl.ActionView: true}

	for resource, roles := range acl.Rules {
		prev, found := roles[acl.RoleGuest]

		switch resource {
		case acl.ResourceFiles, acl.ResourceFolders, acl.ResourcePhotos, acl.ResourceVideos, acl.ResourceAlbums, acl.ResourceMoments,
			acl.ResourceCalendar, acl.ResourcePeople, acl.ResourcePlaces, acl.ResourceLabels, acl.ResourceCameras, acl.ResourceLenses:
			roles[acl.RoleGuest] = view
		case acl.ResourceSettings, acl.ResourceUsers, acl.ResourcePassword, acl.ResourcePasscode, acl.ResourceSessions, acl.ResourceConfig:
			// The own account.
			continue
		default:
			roles[acl.RoleGuest] = acl.GrantNone
		}

		t.Cleanup(func() {
			if found {
				roles[acl.RoleGuest] = prev
			} else {
				delete(roles, acl.RoleGuest)
			}
		})
	}
}

// TestRoutes_ReadOnlyRole checks that a role that may see the whole library, but has no other permission, is refused by
// every route that changes or hands out something, while an admin is not. A new route is checked automatically.
func TestRoutes_ReadOnlyRole(t *testing.T) {
	router, base := newTestRoutes(t)
	setReadOnlyRole(t)

	// request sends a request that has no valid content as the user, and returns the status code.
	request := func(name, userName string) int {
		user := entity.FindUserByName(userName)
		require.NotNil(t, user)

		// A request can end the session.
		sess := entity.NewSession(3600, 0).SetUser(user)
		require.NoError(t, sess.Create())
		defer func() { _ = sess.Delete() }()

		method, path, _ := strings.Cut(name, " ")

		if method == "ANY" {
			method = http.MethodPost
		}

		params := map[string]string{
			":uid": "ps6sg6be2lvl0y99", ":token": api.SessionPreviewToken(sess),
			":file": "3cad9168fa6acc5c5c2965ddf6ec465ca42fd899", ":hash": "3cad9168fa6acc5c5c2965ddf6ec465ca42fd899", ":thumb": "3cad9168fa6acc5c5c2965ddf6ec465ca42fd899",
		}

		// The unknown camera and lens have the ID 1.
		if strings.HasPrefix(path, "/cameras/") || strings.HasPrefix(path, "/lenses/") {
			params[":id"] = "1000000"
		}

		if strings.HasPrefix(path, "/users/") {
			params[":uid"] = user.UserUID
		}

		path = routeParam.ReplaceAllStringFunc(path, func(s string) string {
			if v, ok := params[s]; ok {
				return v
			}

			return "1"
		})

		req := httptest.NewRequest(method, base+path+"?t="+tokens.SignDownload(sess.ID), strings.NewReader("["))
		header.SetAuthorization(req, sess.AuthToken())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		return w.Code
	}

	checked := 0

	for _, name := range activitytest.RouteNames(router.Routes(), base) {
		if class, found := routeActivity[name]; !found || class == "exempt: only reads" {
			continue
		}

		code := request(name, "guest")

		if _, found := readOnlyRoutes[name]; found {
			assert.NotEqual(t, http.StatusForbidden, code, "%s is refused, remove it from the list", name)
			continue
		}

		assert.Equal(t, http.StatusForbidden, code, name)

		if _, found := uncontrolledRoutes[name]; found {
			continue
		}

		checked++
		assert.NotEqual(t, http.StatusForbidden, request(name, "alice"), "%s refuses admins as well", name)
	}

	assert.Greater(t, checked, 50)

	for _, list := range []map[string]string{readOnlyRoutes, uncontrolledRoutes} {
		for name := range list {
			assert.Contains(t, routeActivity, name)
		}
	}
}
