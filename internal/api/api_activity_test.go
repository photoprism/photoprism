package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// activityContext returns the context of a request with a secret in its URL.
func activityContext(t *testing.T) *gin.Context {
	t.Helper()

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/dl/hash?t=secret", nil)
	c.Request.Header.Set("User-Agent", "Test")

	return c
}

// visitorSession returns the session of a visitor who redeemed links of the specified accounts.
func visitorSession(t *testing.T, owners ...string) (sess *entity.Session, links []string) {
	t.Helper()

	data := entity.NewSessionData()

	for _, owner := range owners {
		link := entity.Link{ShareUID: rnd.GenerateUID(entity.AlbumUID), ShareSlug: "holiday", LinkUID: rnd.GenerateUID(entity.LinkUID), LinkToken: rnd.Base36(10), CreatedBy: owner}
		require.NoError(t, entity.UnscopedDb().Create(&link).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Link{}, "link_uid = ?", link.LinkUID) })
		data.Links = append(data.Links, link.LinkUID)
		links = append(links, link.LinkUID)
	}

	sess = entity.NewSession(3600, 0).SetProvider(authn.ProviderLink).SetUser(&entity.Visitor).SetData(data)
	sess.RefID = "sessxbuq1iks"

	return sess, links
}

func TestActivityActor(t *testing.T) {
	alice := entity.FindUserByName("alice")
	require.NotNil(t, alice)

	t.Run("Off", func(t *testing.T) {
		assert.Equal(t, activity.Actor{}, ActivityActor(activityContext(t), entity.NewSession(1, 1).SetUser(alice)))
		assert.Equal(t, activity.Entry{}, NewActivity(activityContext(t), nil, activity.ChannelDownload, activity.ActionZip))
	})

	activitytest.Start(t)

	t.Run("WebSession", func(t *testing.T) {
		sess := entity.NewSession(3600, 0).SetProvider(authn.ProviderLocal).SetMethod(authn.Method2FA).SetUser(alice)
		assert.Equal(t, activity.Actor{
			UserUID: alice.UserUID, UserName: "alice", UserRole: "admin", AuthProvider: "local", AuthMethod: "2fa", SessionRef: sess.RefID,
			Source: "web", Endpoint: "GET", ClientIP: "192.0.2.1", RemoteAddr: "192.0.2.1", UserAgent: "Test",
		}, ActivityActor(activityContext(t), sess))
	})
	t.Run("TrustedProxy", func(t *testing.T) {
		c := activityContext(t)
		c.Request.RemoteAddr = "127.0.0.1:1234"
		c.Request.Header.Set(header.XForwardedFor, "198.51.100.7")
		a := ActivityActor(c, nil)
		assert.Equal(t, []string{"198.51.100.7", "127.0.0.1", ""}, []string{a.ClientIP, a.RemoteAddr, a.ForwardedFor})
	})
	t.Run("AppPassword", func(t *testing.T) {
		a := ActivityActor(activityContext(t), entity.NewClientSession("Phone", 3600, "*", authn.GrantPassword, alice))
		assert.Equal(t, []string{alice.UserUID, "alice", "app", "Phone", ""}, []string{a.UserUID, a.UserName, a.Source, a.ClientName, a.ClientUID})
	})
	t.Run("OAuthClient", func(t *testing.T) {
		client := entity.ClientFixtures.Get("metrics")
		a := ActivityActor(activityContext(t), client.NewSession(activityContext(t), authn.GrantClientCredentials))
		assert.Equal(t, []string{"", "", "oauth", client.ClientName, client.ClientUID}, []string{a.UserUID, a.UserName, a.Source, a.ClientName, a.ClientUID})
	})
	t.Run("StaticToken", func(t *testing.T) {
		assert.Equal(t, activity.Actor{Source: "token", Endpoint: "GET", ClientIP: "192.0.2.1", RemoteAddr: "192.0.2.1", UserAgent: "Test"},
			ActivityActor(activityContext(t), nil))
	})
	t.Run("DeletedRow", func(t *testing.T) {
		// The session still names an account whose row is gone.
		sess := &entity.Session{UserUID: rnd.GenerateUID(entity.UserUID), UserName: "gone", RefID: "sessxbuq1iks"}
		a := ActivityActor(activityContext(t), sess)
		assert.Equal(t, []string{sess.UserUID, "gone", ""}, []string{a.UserUID, a.UserName, a.UserRole})
	})
}

func TestNewActivity(t *testing.T) {
	activitytest.Start(t)
	alice, bob := entity.FindUserByName("alice"), entity.FindUserByName("bob")

	t.Run("Account", func(t *testing.T) {
		e := NewActivity(activityContext(t), entity.NewSession(3600, 0).SetUser(alice), activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, alice.UserUID, e.OwnerUID)
		assert.Empty(t, e.Targets)
	})
	t.Run("OneOwner", func(t *testing.T) {
		sess, links := visitorSession(t, alice.UserUID, alice.UserUID)
		e := NewActivity(activityContext(t), sess, activity.ChannelDownload, activity.ActionZip)
		assert.Equal(t, []string{"", "", "share", alice.UserUID}, []string{e.UserUID, e.UserName, e.Source, e.OwnerUID})
		assert.Equal(t, []activity.Target{{UID: links[0]}, {UID: links[1]}}, e.Targets)
		assert.Equal(t, []map[string]any{{"slug": "holiday", "owner": "alice"}, {"slug": "holiday", "owner": "alice"}}, e.Data["links"])
	})
	t.Run("TwoOwners", func(t *testing.T) {
		sess, links := visitorSession(t, alice.UserUID, bob.UserUID)
		e := NewActivity(activityContext(t), sess, activity.ChannelDownload, activity.ActionZip)
		assert.Empty(t, e.OwnerUID)
		assert.Len(t, e.Targets, len(links))
	})
}

func TestSessionRecord(t *testing.T) {
	assert.Equal(t, event.SessionRecord{}, SessionRecord(activityContext(t), nil, 200))
	activitytest.Start(t)

	r := SessionRecord(activityContext(t), entity.NewSession(3600, 0).SetProvider(authn.ProviderLocal).SetUser(entity.FindUserByName("alice")), http.StatusOK)
	assert.Equal(t, http.StatusOK, r.Status)
	assert.Equal(t, []string{"alice", "admin", "local", "web", "GET", "192.0.2.1", "Test"}, []string{r.UserName, r.UserRole, r.AuthProvider, r.Source, r.Endpoint, r.RemoteAddr, r.UserAgent})

	visitor, _ := visitorSession(t, entity.Admin.UserUID)
	assert.True(t, SessionRecord(activityContext(t), visitor, 200).Empty(), "a visitor has no account")
}

func TestClientRecord(t *testing.T) {
	activitytest.Start(t)

	client := entity.ClientFixtures.Get("alice")
	r := clientRecord(activityContext(t), &client, http.StatusOK)
	assert.Equal(t, []string{client.ClientUID, client.ClientName, client.UserUID, "alice", "admin", "oauth"}, []string{r.ClientUID, r.ClientName, r.UserUID, r.UserName, r.UserRole, r.Source})
	assert.True(t, clientRecord(activityContext(t), nil, 200).Empty())
}

// TestSessionActivity checks what sign-ins and sign-outs through the API record.
func TestSessionActivity(t *testing.T) {
	alice := entity.FindUserByName("alice")
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	CreateSession(router)
	DeleteSession(router)
	OAuthRevoke(router)
	OAuthToken(router)
	log := activitytest.Start(t)

	login := func(f form.Login) int {
		return PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(f)).Code
	}

	t.Run("Failed", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, login(form.Login{Username: "alice", Password: "wrong-password"}))

		e := log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{alice.UserUID, "alice", "failed", "invalid password", "web"}, []string{e.UserUID, e.UserName, e.Outcome, e.Message, e.Source})
		assert.Equal(t, http.StatusUnauthorized, e.Status)
		assert.NotContains(t, e.JSON(), "wrong-password")
	})
	t.Run("UnknownName", func(t *testing.T) {
		login(form.Login{Username: "nobody-here", Password: "wrong-password"})
		assert.Empty(t, log.Events())
	})
	t.Run("PasscodeRequired", func(t *testing.T) {
		login(form.Login{Username: "2fa", Password: "2fa-123!"})
		e := log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{"2fa", "denied", "passcode required", "2fa"}, []string{e.UserName, e.Outcome, e.Message, e.AuthMethod})
	})
	t.Run("WithAppPassword", func(t *testing.T) {
		sess := newAppPasswordSession(t, "alice")
		assert.Equal(t, http.StatusOK, login(form.Login{Username: "alice", Password: sess.AuthToken()}))
		e := log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{"alice", "succeeded", "app", "Test Phone"}, []string{e.UserName, e.Outcome, e.Source, e.ClientName})
		assert.Equal(t, http.StatusOK, e.Status)

		// A request without credentials continues the session.
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/session", "{}", gjson.Get(PerformRequestWithBody(app, http.MethodPost, "/api/v1/session",
			form.AsJson(form.Login{Username: "alice", Password: sess.AuthToken()})).Body.String(), "access_token").String())
		assert.Equal(t, http.StatusOK, w.Code)
		log.One(activity.ChannelSession, activity.ActionLogin)

		conf.Settings().Features.AppPasswords = false
		t.Cleanup(func() { conf.Settings().Features.AppPasswords = true })
		assert.Equal(t, http.StatusForbidden, login(form.Login{Username: "alice", Password: sess.AuthToken()}))
		e = log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{"alice", "failed", "disabled"}, []string{e.UserName, e.Outcome, e.Message})
		assert.Equal(t, http.StatusForbidden, e.Status)
	})
	t.Run("AppPasswordOfOtherAccount", func(t *testing.T) {
		sess := newAppPasswordSession(t, "bob")
		assert.Equal(t, http.StatusUnauthorized, login(form.Login{Username: "alice", Password: sess.AuthToken()}))
		e := log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{"alice", "failed", "invalid user", ""}, []string{e.UserName, e.Outcome, e.Message, e.ClientName})
		assert.NotContains(t, e.JSON(), "Test Phone")
	})
	t.Run("DeleteAppPassword", func(t *testing.T) {
		// An app password that ends itself is removed, unlike a session signed in with one.
		sess := newAppPasswordSession(t, "alice")
		assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodDelete, "/api/v1/session", sess.AuthToken()).Code)
		e := log.One(activity.ChannelAccount, activity.ActionClient)
		assert.Equal(t, "delete", e.Values["op"])
	})
	t.Run("LoginAndLogout", func(t *testing.T) {
		token := signIn(app, "alice", "Alice123!")
		e := log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{"alice", "admin", "succeeded", "local", "POST /api/v1/session"}, []string{e.UserName, e.UserRole, e.Outcome, e.AuthProvider, e.Endpoint})
		assert.NotEmpty(t, e.SessionRef)

		assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodDelete, "/api/v1/session", token).Code)
		out := log.One(activity.ChannelSession, activity.ActionLogout)
		assert.Equal(t, e.SessionRef, out.SessionRef)
		assert.Equal(t, alice.UserUID, out.UserUID)
		assert.Equal(t, []int{http.StatusOK, http.StatusOK}, []int{e.Status, out.Status})
		assert.NotContains(t, e.JSON()+out.JSON(), token)
	})
	t.Run("CreateAppPassword", func(t *testing.T) {
		token := signIn(app, "alice", "Alice123!")
		log.Events()
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader("grant_type=password&client_name=Activity+Phone&username=alice&password=Alice123!&scope=webdav"))
		req.Header.Set(header.ContentType, header.ContentTypeForm)
		req.Header.Set(header.XAuthToken, token)
		app.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)

		e := log.One(activity.ChannelAccount, activity.ActionClient)
		assert.Equal(t, []any{"alice", "web", "create", "Activity Phone", "webdav"}, []any{e.UserName, e.Source, e.Values["op"], e.Values["client"], e.Values["scope"]})
		assert.NotContains(t, e.JSON(), gjson.Get(w.Body.String(), "access_token").String())
		assert.NotContains(t, e.JSON(), "Alice123!")
	})
	t.Run("RevokeAppPassword", func(t *testing.T) {
		sess := newAppPasswordSession(t, "alice")
		w := AuthenticatedRequest(app, http.MethodPost, "/api/v1/oauth/revoke", sess.AuthToken())
		assert.Equal(t, http.StatusOK, w.Code)

		e := log.One(activity.ChannelAccount, activity.ActionClient)
		assert.Equal(t, []string{"alice", "app", "Test Phone", alice.UserUID}, []string{e.UserName, e.Source, e.ClientName, e.OwnerUID})
		assert.Equal(t, map[string]any{"op": "delete", "name": "alice", "client": "Test Phone", "session": sess.RefID}, e.Values)
		assert.Contains(t, e.Targets, alice.UserUID)
		assert.NotContains(t, e.JSON(), sess.AuthToken())
		assert.NotContains(t, e.JSON(), sess.ID)
	})
	t.Run("ClientCredentials", func(t *testing.T) {
		for secret, outcome := range map[string]string{"xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0X": "failed", "xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e": "succeeded"} {
			postTokenForm(app, "/api/v1/oauth/token", map[string][]string{"grant_type": {"client_credentials"}, "client_id": {"cs5cpu17n6gj2qo5"}, "client_secret": {secret}, "scope": {"metrics"}}, "", "")

			e := log.One(activity.ChannelSession, activity.ActionLogin)
			assert.Equal(t, []string{"cs5cpu17n6gj2qo5", "oauth", outcome}, []string{e.ClientUID, e.Source, e.Outcome})
			assert.NotContains(t, e.JSON(), secret)
		}
	})
}

// TestSessionActivity_EndedByAdmin checks that the admin is the actor and the account of the session the target.
func TestSessionActivity_EndedByAdmin(t *testing.T) {
	allowSessionManagement(t)
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	DeleteSession(router)
	token := AuthenticateAdmin(app, router)
	alice := entity.FindUserByName("alice")
	sess := entity.NewSession(3600, 0).SetProvider(authn.ProviderLocal).SetUser(alice)
	require.NoError(t, sess.Create())
	log := activitytest.Start(t)

	assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodDelete, "/api/v1/sessions/"+sess.RefID, token).Code)

	e := log.One(activity.ChannelSession, activity.ActionLogout)
	assert.Equal(t, []string{"admin", "web", alice.UserUID, "succeeded"}, []string{e.UserName, e.Source, e.OwnerUID, e.Outcome})
	assert.NotEqual(t, sess.RefID, e.SessionRef)
	assert.Equal(t, sess.RefID, e.Values["session"])
	assert.Contains(t, e.Targets, alice.UserUID)

	// The app password that a session was signed in with still works.
	derived := entity.NewSession(3600, 0).SetProvider(authn.ProviderApplication).SetMethod(authn.MethodSession).SetUser(alice)
	require.NoError(t, derived.Create())
	assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodDelete, "/api/v1/sessions/"+derived.RefID, token).Code)
	log.One(activity.ChannelSession, activity.ActionLogout)
}

// TestSessionActivity_ConfirmPassword checks that a refused password names the account that was to be changed.
func TestSessionActivity_ConfirmPassword(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	installGrant(t, acl.ResourceUsers, acl.RoleAdmin, acl.GrantFullAccess)
	UpdateUserPassword(router)
	CreateUserPasscode(router)
	token := AuthenticateAdmin(app, router)
	alice := entity.FindUserByName("alice")
	log := activitytest.Start(t)

	r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+alice.UserUID+"/password", form.AsJson(form.ChangePassword{OldPassword: "wrong-password", NewPassword: "photoprism"}), token)
	assert.Equal(t, http.StatusBadRequest, r.Code)
	e := log.One(activity.ChannelSession, activity.ActionConfirmPassword)
	assert.Equal(t, []string{"admin", alice.UserUID, "failed", "invalid password"}, []string{e.UserName, e.OwnerUID, e.Outcome, e.Message})
	assert.Contains(t, e.Targets, alice.UserUID)
	assert.Equal(t, r.Code, e.Status)
	assert.NotContains(t, e.JSON(), "wrong-password")

	r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/passcode", form.AsJson(form.Passcode{Type: "totp", Password: "wrong-password"}), token)
	assert.Equal(t, http.StatusForbidden, r.Code)
	e = log.One(activity.ChannelSession, activity.ActionConfirmPassword)
	assert.Equal(t, r.Code, e.Status)
	assert.Equal(t, []string{"admin", entity.Admin.UserUID}, []string{e.UserName, e.OwnerUID})
}

// TestGrantActivity checks that connecting and disconnecting an app is recorded.
func TestGrantActivity(t *testing.T) {
	app, router, conf, client := prepareAppTokenTest(t)
	log := activitytest.Start(t)
	accessToken, refreshToken := tokenPair(t, app, router, conf, client)
	grant := entity.FindUserClientGrant(entity.Admin.UserUID, client.ClientUID)
	require.NotNil(t, grant)

	var events []activitytest.Event

	approved := 0

	for _, e := range log.Events() {
		if e.ClientName != "" {
			events = append(events, e)
		} else if e.Channel == string(activity.ChannelAccount) {
			// The user has approved the app before.
			assert.Equal(t, []any{"client", "admin", "create", client.ClientUID}, []any{e.Action, e.UserName, e.Values["op"], e.Values["clientId"]})
			approved++
		}
	}

	assert.Equal(t, 1, approved)

	require.Len(t, events, 1)
	e := events[0]
	assert.Equal(t, []string{"session", "login", "admin", "oauth", client.ClientName}, []string{e.Channel, e.Action, e.UserName, e.Source, e.ClientName})
	assert.Contains(t, e.Targets, grant.GrantUID)
	assert.NotContains(t, e.JSON(), accessToken)
	assert.NotContains(t, e.JSON(), refreshToken)

	w := postTokenForm(app, "/api/v1/oauth/revoke", map[string][]string{"token": {refreshToken}, "token_type_hint": {form.RefreshToken}}, "", "")
	assert.Equal(t, http.StatusOK, w.Code)
	e = log.One(activity.ChannelAccount, activity.ActionClient)
	assert.Equal(t, []string{"admin", "oauth", client.ClientName, entity.Admin.UserUID}, []string{e.UserName, e.Source, e.ClientName, e.OwnerUID})
	assert.Equal(t, "delete", e.Values["op"])
	assert.Contains(t, e.Targets, grant.GrantUID)
	assert.NotContains(t, e.JSON(), refreshToken)
}

// TestGrantActivity_Reused checks that a refresh token which is used twice is recorded, without naming who sent it.
func TestGrantActivity_Reused(t *testing.T) {
	app, router, conf, client := prepareAppTokenTest(t)
	_, refreshToken := tokenPair(t, app, router, conf, client)
	log := activitytest.Start(t)

	assert.Equal(t, http.StatusOK, postTokenForm(app, "/api/v1/oauth/token", refreshForm(client.ClientUID, refreshToken), "", "").Code)
	assert.Empty(t, log.Events(), "a refreshed token continues the connection")
	assert.Equal(t, http.StatusBadRequest, postTokenForm(app, "/api/v1/oauth/token", refreshForm(client.ClientUID, refreshToken), "", "").Code)

	e := log.One(activity.ChannelAccount, activity.ActionClient)
	assert.Equal(t, []string{"", "oauth", client.ClientName, entity.Admin.UserUID, "succeeded"}, []string{e.UserUID, e.Source, e.ClientName, e.OwnerUID, e.Outcome})
	assert.Equal(t, http.StatusBadRequest, e.Status)
	assert.Equal(t, []any{"delete", "refresh token reused"}, []any{e.Values["op"], e.Values["reason"]})
}

func TestRecordResult(t *testing.T) {
	log := activitytest.Start(t)
	recordResult(activity.Entry{Channel: activity.ChannelAccount, Action: activity.ActionClient, Outcome: status.Succeeded}, errors.New("duplicate entry bob@example.com"), http.StatusNotFound)
	e := log.One(activity.ChannelAccount, activity.ActionClient)
	assert.Equal(t, []any{"failed", http.StatusNotFound, level.Error}, []any{e.Outcome, e.Status, e.Severity})
	assert.NotContains(t, e.JSON(), "bob@example.com")
}
