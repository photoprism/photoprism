package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newWsTestServer returns a server whose connections check their session with every ping. Query callbacks must be
// registered before, and all connections are closed when the test ends.
func newWsTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	setWsDuration(t, wsPingInterval, 20*time.Millisecond)
	setWsDuration(t, wsSessionCheckInterval, 0)

	WebSocket(router)

	srv := httptest.NewServer(app)
	t.Cleanup(func() {
		srv.Close()
		assert.Eventually(t, func() bool {
			wsAuth.mutex.RLock()
			defer wsAuth.mutex.RUnlock()

			return len(wsAuth.user) == 0
		}, wsWait, wsTick)
	})

	return srv
}

// wsListener receives the messages of a connection that has authenticated with a session.
type wsListener struct {
	t        *testing.T
	sid      string
	messages chan string
	closed   chan error
}

// wsListen starts to receive the messages of a connection.
func wsListen(t *testing.T, conn *websocket.Conn, sess *entity.Session) *wsListener {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Time{}))

	l := &wsListener{t: t, sid: sess.ID, messages: make(chan string, 10000), closed: make(chan error, 1)}

	go func() {
		for {
			_, m, err := conn.ReadMessage()

			if err != nil {
				l.closed <- err
				return
			}

			l.messages <- string(m)
		}
	}()

	return l
}

// receives publishes an event and reports whether the connection receives it before the next one, which is addressed to
// its session and therefore always arrives.
func (l *wsListener) receives(topic string) (received bool) {
	marker, control := rnd.Base36(12), rnd.Base36(12)
	event.Publish(topic, event.Data{"name": marker})
	event.Publish("session."+l.sid+".notify.info", event.Data{"name": control})

	for timeout := time.After(wsWait); ; {
		select {
		case m := <-l.messages:
			if strings.Contains(m, control) {
				return received
			} else if strings.Contains(m, marker) {
				received = true
			}
		case <-timeout:
			l.t.Error("the connection receives no events")
			return false
		}
	}
}

// onQuery calls f before each query of the table until the test ends.
func onQuery(t *testing.T, table string, f func(db *gorm.DB)) {
	t.Helper()

	name := "test:on_query_" + rnd.Base36(8)
	require.NoError(t, entity.Db().Callback().Query().Before("gorm:query").Register(name, func(db *gorm.DB) {
		if db.Statement.Table == table {
			f(db)
		}
	}))
	t.Cleanup(func() { _ = entity.Db().Callback().Query().Remove(name) })
}

// countWsChecks returns the number of times that accounts are read, as for sessions that are not cached.
func countWsChecks(t *testing.T) *atomic.Int32 {
	n := &atomic.Int32{}
	onQuery(t, entity.User{}.TableName(), func(*gorm.DB) { n.Add(1) })

	return n
}

// storedSession returns the session as it is stored.
func storedSession(t *testing.T, sess *entity.Session) (s entity.Session) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().First(&s, "id = ?", sess.ID).Error)

	return s
}

const wsWait, wsTick = 5 * time.Second, 10 * time.Millisecond

// TestWebSocket_SessionTimeout checks that an open connection does not extend its session.
func TestWebSocket_SessionTimeout(t *testing.T) {
	for name, cached := range map[string]bool{"Cached": true, "Stored": false} {
		t.Run(name, func(t *testing.T) {
			checks, srv := countWsChecks(t), newWsTestServer(t)
			sess := newWsTestSession(t, "bob")
			sess.SetExpiresIn(-1).SetTimeout(1800)
			require.NoError(t, sess.Save())

			listener := wsListen(t, wsConnect(t, srv, sess.AuthToken()), sess)
			lastActive := time.Now().Unix() - 900
			require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("id = ?", sess.ID).UpdateColumn("last_active", lastActive).Error)
			entity.FlushSessionCache()

			if cached {
				s, err := entity.FindSession(sess.ID)
				require.NoError(t, err)
				lastActive = s.LastActive
			}

			before := storedSession(t, sess)
			checks.Store(0)

			if cached {
				require.True(t, listener.receives("log.info"))
				time.Sleep(200 * time.Millisecond)
				assert.Zero(t, checks.Load())
			} else {
				require.Eventually(t, func() bool { return checks.Load() > 5 }, wsWait, wsTick)
			}

			assert.Equal(t, before, storedSession(t, sess))
			assert.Equal(t, lastActive, before.LastActive)

			// The timeout has passed.
			require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("id = ?", sess.ID).UpdateColumn("last_active", time.Now().Unix()-1801).Error)
			entity.FlushSessionCache()

			select {
			case err := <-listener.closed:
				assert.True(t, websocket.IsCloseError(err, websocket.ClosePolicyViolation), err)
			case <-time.After(wsWait):
				t.Fatal("the connection is still open")
			}
		})
	}
}

// TestWebSocket_RoleRaised checks that a connection receives additional events after its account got another role, and
// that it loses and regains them with the permission to sign in.
func TestWebSocket_RoleRaised(t *testing.T) {
	srv := newWsTestServer(t)
	setTestUserRole(t, "bob", acl.RoleGuest)
	sess := newWsTestSession(t, "bob")
	listener := wsListen(t, wsConnect(t, srv, sess.AuthToken()), sess)

	require.False(t, listener.receives("log.info"))
	setTestUserRole(t, "bob", acl.RoleAdmin)
	require.Eventually(t, func() bool { return listener.receives("log.info") }, wsWait, wsTick)

	canLogin := func(allowed bool) {
		require.NoError(t, entity.UnscopedDb().Model(&entity.User{}).Where("user_name = 'bob'").UpdateColumn("can_login", allowed).Error)
		entity.FlushSessionCache()
	}

	t.Cleanup(func() { canLogin(true) })
	canLogin(false)
	require.Eventually(t, func() bool { return !listener.receives("log.info") }, wsWait, wsTick)
	assert.False(t, listener.receives("user."+sess.UserUID+".notify.info"))
	canLogin(true)
	require.Eventually(t, func() bool { return listener.receives("log.info") }, wsWait, wsTick)
	assert.Empty(t, listener.closed)
}

// TestWebSocket_Addressed checks that events for the own account and session arrive whatever the role is.
func TestWebSocket_Addressed(t *testing.T) {
	srv := newWsTestServer(t)
	sess := newWsTestSession(t, "bob")
	listener := wsListen(t, wsConnect(t, srv, sess.AuthToken()), sess)

	check := func() {
		assert.True(t, listener.receives("user."+sess.UserUID+".notify.info"))
		assert.True(t, listener.receives("session."+sess.ID+".notify.info"))
	}

	check()
	setTestUserRole(t, "bob", acl.RoleGuest)
	require.Eventually(t, func() bool { return !listener.receives("log.info") }, wsWait, wsTick)
	check()
	assert.False(t, listener.receives("user."+rnd.GenerateUID(entity.UserUID)+".notify.info"))
	assert.False(t, listener.receives("session."+rnd.SessionID(rnd.AuthToken())+".notify.info"))
}

// TestWebSocket_Unavailable checks that connections and their accounts are kept while the database cannot be read.
func TestWebSocket_Unavailable(t *testing.T) {
	for name, tables := range map[string][]string{
		"All": {entity.Session{}.TableName(), entity.User{}.TableName()}, "Accounts": {entity.User{}.TableName()},
	} {
		t.Run(name, func(t *testing.T) {
			var failing atomic.Bool
			var failed atomic.Int32

			for _, table := range tables {
				onQuery(t, table, func(db *gorm.DB) {
					if failing.Load() {
						failed.Add(1)
						_ = db.AddError(errors.New("unavailable"))
					}
				})
			}

			srv := newWsTestServer(t)
			sess := newWsTestSession(t, "bob")
			listener := wsListen(t, wsConnect(t, srv, sess.AuthToken()), sess)

			failing.Store(true)
			entity.FlushSessionCache()
			require.Eventually(t, func() bool { return failed.Load() > 5 }, wsWait, wsTick)
			assert.True(t, listener.receives("log.info"))
			assert.Empty(t, listener.closed)

			// The connection follows changes again.
			failing.Store(false)
			setTestUserRole(t, "bob", acl.RoleGuest)
			require.Eventually(t, func() bool { return !listener.receives("log.info") }, wsWait, wsTick)
			assert.Empty(t, listener.closed)
		})
	}
}

// TestWebSocket_SessionExpired checks that a connection is closed when its session has reached the maximum age.
func TestWebSocket_SessionExpired(t *testing.T) {
	checks, srv := countWsChecks(t), newWsTestServer(t)
	sess := newWsTestSession(t, "bob")
	listener := wsListen(t, wsConnect(t, srv, sess.AuthToken()), sess)
	expires := storedSession(t, sess).SessExpires

	checks.Store(0)
	entity.FlushSessionCache()
	require.Eventually(t, func() bool { return checks.Load() > 5 }, wsWait, wsTick)
	assert.Equal(t, expires, storedSession(t, sess).SessExpires)

	require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("id = ?", sess.ID).UpdateColumn("sess_expires", time.Now().Unix()-1).Error)

	select {
	case err := <-listener.closed:
		assert.True(t, websocket.IsCloseError(err, websocket.ClosePolicyViolation), err)
	case <-time.After(wsWait):
		t.Fatal("the connection is still open")
	}
}

func TestWsAccount(t *testing.T) {
	sess, user := newWsTestSession(t, "bob"), entity.FindUserByName("bob")

	assert.Equal(t, user.UserUID, wsAccount(sess, user).UserUID)
	assert.Equal(t, entity.UnknownUser.UserUID, wsAccount(sess, &entity.User{}).UserUID)
}

// wsState holds what a connection may receive.
type wsState struct {
	sid, uid string
	role     acl.Role
	client   wsClientRole
	scope    wsScope
}

// wsCurrentState returns what the connection may receive.
func wsCurrentState(connId string) wsState {
	wsAuth.mutex.RLock()
	defer wsAuth.mutex.RUnlock()

	user := wsAuth.user[connId]

	return wsState{sid: wsAuth.sid[connId], uid: user.UserUID, role: user.AclRole(), client: wsAuth.client[connId], scope: wsAuth.scope[connId]}
}

// wsBind binds a connection to a session like the handshake.
func wsBind(connId string, sess *entity.Session) {
	user, client, scope := wsSessionUser(sess), wsSessionClient(sess), wsSessionScope(sess)

	wsAuth.mutex.Lock()
	defer wsAuth.mutex.Unlock()

	wsAuth.sid[connId], wsAuth.rid[connId], wsAuth.user[connId], wsAuth.client[connId], wsAuth.scope[connId] = sess.ID, sess.RefID, user, client, scope
}

// TestWsRefreshUser_Unchanged checks that connections of all kinds keep what they may receive.
func TestWsRefreshUser_Unchanged(t *testing.T) {
	conf := get.Config()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	connId := "test-" + rnd.Base36(8)
	t.Cleanup(func() { wsRelease(connId) })

	create := func(t *testing.T, sess *entity.Session) *entity.Session {
		require.NoError(t, sess.Create())
		t.Cleanup(func() { _ = sess.Delete() })
		return sess
	}

	for name, newSession := range map[string]func(t *testing.T) *entity.Session{
		"User": func(t *testing.T) *entity.Session { return newWsTestSession(t, "bob") },
		"Scope": func(t *testing.T) *entity.Session {
			sess := newWsTestSession(t, "alice")
			sess.AuthScope = "photos albums"
			require.NoError(t, sess.Save())
			return sess
		},
		"Visitor": func(t *testing.T) *entity.Session {
			sess := entity.NewSession(3600, 0).SetUser(&entity.Visitor).SetProvider(authn.ProviderLink)
			return create(t, sess)
		},
		"NoAccount": func(t *testing.T) *entity.Session { return create(t, entity.NewSession(3600, 0)) },
		"AppPassword": func(t *testing.T) *entity.Session {
			sess, err := entity.AddClientSession("ws-refresh", 3600, "*", authn.GrantPassword, entity.FindUserByName("alice"))
			require.NoError(t, err)
			t.Cleanup(func() { _ = sess.Delete() })
			return sess
		},
		"Client": func(t *testing.T) *entity.Session {
			sess, err := entity.AddClientSession("ws-refresh", 3600, "metrics", authn.GrantClientCredentials, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = sess.Delete() })
			return sess
		},
	} {
		t.Run(name, func(t *testing.T) {
			sess := newSession(t)
			wsBind(connId, sess)
			before := wsCurrentState(connId)
			require.Equal(t, sess.ID, before.sid)
			wsRefreshUser(connId)
			assert.Equal(t, before, wsCurrentState(connId), "cached")
			entity.FlushSessionCache()
			wsRefreshUser(connId)
			assert.Equal(t, before, wsCurrentState(connId), "stored")
		})
	}

	t.Run("NotAuthenticated", func(t *testing.T) {
		wsRelease(connId)
		wsRefreshUser(connId)
		assert.Equal(t, wsState{role: acl.RoleNone}, wsCurrentState(connId))
		wsAuth.mutex.RLock()
		assert.NotContains(t, wsAuth.user, connId)
		wsAuth.mutex.RUnlock()
	})
	t.Run("Public", func(t *testing.T) {
		wsBind(connId, newWsTestSession(t, "bob"))
		before := wsCurrentState(connId)
		setTestUserRole(t, "bob", acl.RoleGuest)
		conf.SetAuthMode(config.AuthModePublic)
		defer conf.SetAuthMode(config.AuthModePasswd)
		wsRefreshUser(connId)
		assert.Equal(t, before, wsCurrentState(connId))
	})
}

// TestWsRefreshUser_Concurrent checks that an account is not replaced if the connection changes while it is read.
func TestWsRefreshUser_Concurrent(t *testing.T) {
	conf := get.Config()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	connId := "test-" + rnd.Base36(8)
	t.Cleanup(func() { wsRelease(connId) })

	// refresh calls change while the account of the connection is read.
	refresh := func(t *testing.T, change func()) {
		var once atomic.Bool

		wsBind(connId, newWsTestSession(t, "bob"))
		entity.FlushSessionCache()
		onQuery(t, entity.User{}.TableName(), func(*gorm.DB) {
			if once.CompareAndSwap(false, true) {
				change()
			}
		})
		wsRefreshUser(connId)
		require.True(t, once.Load())
	}

	t.Run("OtherSession", func(t *testing.T) {
		var other wsState

		sess := newWsTestSession(t, "alice")
		refresh(t, func() { wsBind(connId, sess); other = wsCurrentState(connId) })
		assert.Equal(t, sess.ID, other.sid)
		assert.Equal(t, sess.UserUID, other.uid)
		assert.Equal(t, other, wsCurrentState(connId))
	})
	t.Run("ClientBefore", func(t *testing.T) {
		// A connection that has changed from a client to a user session is refreshed again.
		client, err := entity.AddClientSession("ws-refresh", 3600, "metrics", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Delete() })
		wsBind(connId, client)
		wsBind(connId, newWsTestSession(t, "bob"))
		setTestUserRole(t, "bob", acl.RoleGuest)
		wsRefreshUser(connId)
		assert.Equal(t, acl.RoleGuest, wsCurrentState(connId).role)
	})
	t.Run("Released", func(t *testing.T) {
		refresh(t, func() { wsRelease(connId) })
		wsAuth.mutex.RLock()
		defer wsAuth.mutex.RUnlock()
		assert.NotContains(t, wsAuth.user, connId)
	})
}

// TestWebSocket_SignInRole checks that an open connection follows the role that an identity provider assigns when the
// same account signs in elsewhere.
func TestWebSocket_SignInRole(t *testing.T) {
	conf := useOidcTestConfig(t)
	srv := newWsTestServer(t)
	conf.SetAuthMode(config.AuthModePasswd)
	app := newOidcTestApp(conf)

	require.Equal(t, http.StatusOK, oidcLogin(t, app, "olivia").Code)
	sess := newWsTestSession(t, findOidcTestUser("sub00000002").UserName)
	listener := wsListen(t, wsConnect(t, srv, sess.AuthToken()), sess)
	require.False(t, listener.receives("log.info"))

	// The cached session is still used.
	conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}
	require.Equal(t, http.StatusOK, oidcLogin(t, app, "olivia").Code)
	require.Eventually(t, func() bool { return listener.receives("log.info") }, wsWait, wsTick)

	conf.Options().OIDCGroupRole = []string{"photoprism-admin=guest"}
	require.Equal(t, http.StatusOK, oidcLogin(t, app, "olivia").Code)
	require.Eventually(t, func() bool { return !listener.receives("log.info") }, wsWait, wsTick)

	assert.Empty(t, listener.closed)
	assert.NotZero(t, storedSession(t, sess).ID, "the session is kept")
}
