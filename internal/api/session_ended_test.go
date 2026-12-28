package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newAppPasswordSession creates an app password of a fixture account for a test.
func newAppPasswordSession(t *testing.T, userName string) *entity.Session {
	t.Helper()

	user := entity.FindUserByName(userName)
	require.NotNil(t, user)

	sess, err := entity.AddClientSession("Test Phone", 3600, "*", authn.GrantPassword, user)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Delete() })

	return sess
}

func TestSessionEndedLines(t *testing.T) {
	// setup returns a router with the revoke and session routes and the token of the signed-in account.
	setup := func(t *testing.T, userName, password string) (request func(method, path, body, token string) int, token string) {
		t.Helper()

		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
		OAuthRevoke(router)
		DeleteSession(router)

		if userName != "" {
			token = AuthenticateUser(app, router, userName, password)
		}

		return func(method, path, body, token string) int {
			req, _ := http.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set(header.ContentType, header.ContentTypeJson)
			header.SetAuthorization(req, token)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)

			return w.Code
		}, token
	}

	t.Run("OwnAppPassword", func(t *testing.T) {
		request, token := setup(t, "alice", "Alice123!")
		sess := newAppPasswordSession(t, "alice")
		caller, err := entity.FindAnySession(rnd.SessionID(token))
		require.NoError(t, err)
		lines := captureSessionLines(t)

		assert.Equal(t, http.StatusOK, request(http.MethodPost, "/api/v1/oauth/revoke",
			form.AsJson(form.OAuthRevokeToken{Token: sess.RefID, TokenTypeHint: form.RefID}), token))
		hasLine(t, lines(), "info", " › session "+caller.RefID+" › logout as 'alice' › app password › client 'Test Phone' › reference "+sess.RefID+" › succeeded")
	})
	t.Run("TokenOnly", func(t *testing.T) {
		request, _ := setup(t, "", "")
		sess := newAppPasswordSession(t, "alice")
		lines := captureSessionLines(t)

		assert.Equal(t, http.StatusOK, request(http.MethodPost, "/api/v1/oauth/revoke",
			form.AsJson(form.OAuthRevokeToken{Token: sess.AuthToken()}), ""))
		hasLine(t, lines(), "info", " › session "+sess.RefID+" › logout as 'alice' › app password › client 'Test Phone' › succeeded")
		assert.NotContains(t, lines()[0], sess.AuthToken())
		assert.NotContains(t, lines()[0], sess.ID)
	})
	t.Run("ByAdmin", func(t *testing.T) {
		// Only the editions let an admin manage the sessions of other accounts.
		installGrant(t, acl.ResourceSessions, acl.RoleAdmin, acl.GrantFullAccess)
		request, token := setup(t, "admin", "photoprism")
		sess := newAppPasswordSession(t, "alice")
		lines := captureSessionLines(t)

		assert.Equal(t, http.StatusOK, request(http.MethodDelete, "/api/v1/sessions/"+sess.RefID, "", token))
		hasLine(t, lines(), "info", " › logout as 'alice' › app password › client 'Test Phone' › reference "+sess.RefID+" › ended by 'admin' › succeeded")
	})
	t.Run("RefreshToken", func(t *testing.T) {
		app, router, conf, client := prepareAppTokenTest(t)
		_, refreshToken := tokenPair(t, app, router, conf, client)
		lines := captureSessionLines(t)

		grant := entity.FindUserClientGrant(entity.Admin.UserUID, client.ClientUID)
		require.NotNil(t, grant)

		req, _ := http.NewRequest(http.MethodPost, "/api/v1/oauth/revoke", strings.NewReader(form.AsJson(form.OAuthRevokeToken{Token: refreshToken, TokenTypeHint: form.RefreshToken})))
		req.Header.Set(header.ContentType, header.ContentTypeJson)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		hasLine(t, lines(), "info", " › oauth2 › logout as 'admin' › access token › client "+clean.LogQuote(client.ClientUID)+" › reference "+grant.GrantUID+" › succeeded")
		assert.NotContains(t, lines()[0], refreshToken)
	})
	t.Run("AppAccessToken", func(t *testing.T) {
		app, router, conf, client := prepareAppTokenTest(t)
		accessToken, _ := tokenPair(t, app, router, conf, client)
		lines := captureSessionLines(t)

		w := AuthenticatedRequest(app, http.MethodPost, "/api/v1/oauth/revoke", accessToken)
		assert.Equal(t, http.StatusOK, w.Code)
		hasLine(t, lines(), "info", " › logout as 'admin' › access token › client "+clean.LogQuote(client.ClientUID)+" › succeeded")
	})
	t.Run("ConnectedAppByAdmin", func(t *testing.T) {
		installGrant(t, acl.ResourceSessions, acl.RoleAdmin, acl.GrantFullAccess)
		app, router, conf, client := prepareAppTokenTest(t)
		DeleteSession(router)
		accessToken, _ := tokenPair(t, app, router, conf, client)
		grant := entity.FindUserClientGrant(entity.Admin.UserUID, client.ClientUID)
		require.NotNil(t, grant)
		sess, err := entity.FindAnySession(rnd.SessionID(accessToken))
		require.NoError(t, err)
		token := signIn(app, "admin", "photoprism")

		// An edition with an audit log at info level writes the end once, besides the access check of every request.
		origAudit, origSystem := event.AuditLog, event.SystemLog
		t.Cleanup(func() { event.AuditLog, event.SystemLog = origAudit, origSystem })
		logger, hook := test.NewNullLogger()
		event.AuditLog, event.SystemLog = logger, logger

		assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodDelete, "/api/v1/sessions/"+sess.RefID, token).Code)

		var lines []string

		for _, e := range hook.AllEntries() {
			if strings.Contains(e.Message, " › delete ") || strings.Contains(e.Message, "logout") || strings.Contains(e.Message, "revoke") {
				lines = append(lines, e.Level.String()+" "+e.Message)
			}
		}

		hasLine(t, lines, "info", " › logout as 'admin' › access token › client "+clean.LogQuote(client.ClientUID)+" › reference "+grant.GrantUID+" › succeeded")
	})
}

func TestSessionTokenType(t *testing.T) {
	sess := &entity.Session{}
	assert.Equal(t, authn.AccessToken, SessionTokenType(sess))
	assert.Equal(t, authn.AppPassword, SessionTokenType(sess.SetProvider(authn.ProviderApplication)))
	assert.Equal(t, authn.AccessToken, SessionTokenType(sess.SetMethod(authn.MethodSession)), "a session signed in with an app password")
}

func TestSessionEndedEvent(t *testing.T) {
	admin := &entity.Session{UserUID: "uqxc08w3d0ej2283", UserName: "admin", RefID: "sessxbuq1iks"}
	bob := &entity.Session{UserUID: "uqxc08w3d0ej2111", UserName: "bob", RefID: "sessxbuq1ikt"}

	t.Run("WebSession", func(t *testing.T) {
		assert.Equal(t, event.SessionEvent{ClientIP: "192.0.2.1", RefID: admin.RefID, UserName: "bob", Action: event.SessionLogout, Ended: bob.RefID, EndedBy: "admin", Outcome: status.Failed},
			sessionEndedEvent("192.0.2.1", admin, bob, status.Failed))
	})
	t.Run("OwnSession", func(t *testing.T) {
		e := sessionEndedEvent("192.0.2.1", bob, bob, status.Succeeded)
		assert.Empty(t, e.EndedBy)
		assert.Empty(t, e.Ended)
	})
	t.Run("ClientWithoutUser", func(t *testing.T) {
		s := (&entity.Session{ClientUID: "cs5cpu17n6gj2qo5", ClientName: "Monitoring", RefID: "sessxbuq1iku"}).SetProvider(authn.ProviderClient)
		e := sessionEndedEvent("192.0.2.1", nil, s, status.Succeeded)
		assert.Equal(t, s.RefID, e.RefID)
		assert.Equal(t, "cs5cpu17n6gj2qo5", e.UserName)
		assert.Equal(t, authn.AccessToken, e.Method)
		assert.Equal(t, "cs5cpu17n6gj2qo5", e.Client)
		assert.Empty(t, e.EndedBy)

		other := &entity.Session{ClientUID: "cs5cpu17n6gj2qzz", RefID: "sessxbuq1iks"}
		assert.Equal(t, other.ClientUID, sessionEndedEvent("192.0.2.1", other, s, status.Succeeded).EndedBy)
	})
}

func TestGrantEndedEvent(t *testing.T) {
	grant := &entity.Grant{GrantUID: "gsxetse3cy5eo9z2", UserUID: "uqxc08w3d0ej2111", UserName: "bob", ClientID: "https://app.example.com/client", ClientName: "Example App"}

	t.Run("WithoutSession", func(t *testing.T) {
		assert.Equal(t, event.SessionEvent{ClientIP: "192.0.2.1", Source: authn.SourceOAuth2, UserName: "bob", Action: event.SessionLogout, Method: authn.AccessToken, Client: grant.ClientID, Ended: grant.GrantUID, Outcome: status.Succeeded},
			grantEndedEvent("192.0.2.1", nil, grant, status.Succeeded))
	})
	t.Run("ByAdmin", func(t *testing.T) {
		e := grantEndedEvent("192.0.2.1", &entity.Session{UserUID: "uqxc08w3d0ej2283", UserName: "admin", RefID: "sessxbuq1iks"}, grant, status.Succeeded)
		assert.Equal(t, "admin", e.EndedBy)
		assert.Equal(t, "sessxbuq1iks", e.RefID)
	})
}
