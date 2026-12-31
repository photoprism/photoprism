package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

func TestOidcTimeZone(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		assert.Equal(t, "Europe/Berlin", oidcTimeZone("Europe/Berlin"))
		assert.Equal(t, "UTC", oidcTimeZone("Etc/UTC"))
		assert.Equal(t, "UTC+2", oidcTimeZone("+02:00"))
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, zone := range []string{"", "Europe/Berlin\x00", "Europe/\x1bBerlin", "UTC+99", "Europe//Berlin"} {
			assert.Equal(t, "", oidcTimeZone(zone), "%q", zone)
		}
	})
}

func TestSetOidcLocation(t *testing.T) {
	for _, tc := range []struct{ name, locality, country, wantLocation, wantCountry string }{
		{"Both", "Hamburg", "NL", "Hamburg", "nl"},
		{"None", "", "", "Berlin", "de"},
		{"OnlyLocation", "Hamburg", "", "Hamburg", "de"},
		{"OnlyCountry", "", "nl", "Berlin", "nl"},
		{"CountryName", "Hamburg", "Netherlands", "Hamburg", "nl"},
		{"AlternativeName", "Hamburg", " HOLLAND ", "Hamburg", "nl"},
		{"NameWithAccent", "Saint-Denis", "R\u00e9union", "Saint-Denis", "re"},
		{"UnknownCountry", "Hamburg", "Atlantis", "Hamburg", "de"},
		{"UnknownCode", "Hamburg", "zz", "Hamburg", "de"},
		{"Placeholder", "Hamburg", "-", "Hamburg", "de"},
		{"Spaces", "  ", "\t ", "Berlin", "de"},
		{"NoValidCharacters", "<>{}\x00", "\u65e5\u672c", "Berlin", "de"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			details := &entity.UserDetails{UserLocation: "Berlin", UserCountry: "de"}
			setOidcLocation(details, tc.locality, tc.country)
			assert.Equal(t, tc.wantLocation, details.UserLocation)
			assert.Equal(t, tc.wantCountry, details.UserCountry)
		})
	}
}

// TestOidcLocale checks how locale claims from the identity provider are normalized for the user settings.
func TestOidcLocale(t *testing.T) {
	cases := map[string]string{
		`{}`:                   "de",
		`{"locale":""}`:        "de",
		`{"locale":"zz"}`:      "de",
		`{"locale":"und"}`:     "de",
		`{"locale":"pt-BR"}`:   "pt_BR",
		`{"locale":"deu"}`:     "de",
		`{"locale":"fil-PH"}`:  "fil_PH",
		`{"locale":"ckb"}`:     "ckb",
		`{"locale":"zh-Hant"}`: "de",
	}

	for claims, expected := range cases {
		var userInfo oidc.UserInfo
		require.NoError(t, json.Unmarshal([]byte(claims), &userInfo), claims)
		assert.Equal(t, expected, clean.Locale(userInfo.Locale.String(), "de"), claims)
	}
}

func TestOidcReconcileHint(t *testing.T) {
	t.Run("LocalProvider", func(t *testing.T) {
		hint := oidcReconcileHint("alice", "local", "us12345")
		assert.Contains(t, hint, "account 'alice'")
		assert.Contains(t, hint, "'local' authentication")
		assert.Contains(t, hint, "photoprism users mod alice --auth oidc --auth-id us12345")
		assert.Contains(t, hint, "sign in locally")
	})
	t.Run("EmptyProviderDefaults", func(t *testing.T) {
		hint := oidcReconcileHint("admin", "", "us67890")
		assert.Contains(t, hint, "'default' authentication")
		assert.Contains(t, hint, "photoprism users mod admin --auth oidc --auth-id us67890")
	})
}

func TestOIDCRedirect(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()

		OIDCRedirect(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect")
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
	})
	t.Run("OIDCNotEnabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)

		OIDCRedirect(router)

		r := AuthenticatedRequest(app, "GET", "/api/v1/oidc/redirect", "xxx")
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
	})
	t.Run("AuthCodeRequired", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		require.True(t, conf.OIDCEnabled())
		app := newOidcTestApp(conf)

		for _, query := range []string{"", "?state=s1", "?code=c1", "?state=s1&code=" + strings.Repeat("c", MaxOIDCCodeLength+1)} {
			r := PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect"+query)
			assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
			assert.Equal(t, conf.LoginUri(), r.Header().Get("Location"))
		}
	})
	t.Run("CodeAtLengthLimit", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		// A code of the maximum length is passed on to the exchange.
		r := PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect?state=s1&code="+strings.Repeat("c", MaxOIDCCodeLength))
		assert.NotEqual(t, conf.LoginUri(), r.Header().Get("Location"))
	})
	t.Run("AuthTemplatePreservesSessionStoragePreference", func(t *testing.T) {
		app := gin.New()
		conf := config.TestConfig()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		app.GET("/oidc-auth-template", func(c *gin.Context) {
			c.HTML(http.StatusOK, "auth.gohtml", gin.H{
				"status":       StatusSuccess,
				"session_id":   "sess1example",
				"access_token": "token1example",
				"provider":     "oidc",
				"user": gin.H{
					"ID":          1,
					"Name":        "alice",
					"DisplayName": "Alice",
				},
				"config": conf.ClientPublic(),
			})
		})

		r := PerformRequest(app, http.MethodGet, "/oidc-auth-template")
		require.Equal(t, http.StatusOK, r.Code)

		body := r.Body.String()
		sessionDataKeys := extractTemplateList(t, body, "const sessionDataKeys = [", "];")
		assert.Contains(t, sessionDataKeys, `"session.token"`)
		assert.NotContains(t, sessionDataKeys, `"session"`)
		assert.Contains(t, body, `localStorage.getItem(namespacedKey("session")) === "true"`)
	})
	t.Run("ClearsEveryKeyTheAppAdopts", func(t *testing.T) {
		app := gin.New()
		conf := config.TestConfig()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		app.GET("/oidc-auth-template", func(c *gin.Context) {
			c.HTML(http.StatusOK, "auth.gohtml", gin.H{
				"status":       StatusSuccess,
				"session_id":   "sess1example",
				"access_token": "token1example",
				"config":       conf.ClientPublic(),
			})
		})

		r := PerformRequest(app, http.MethodGet, "/oidc-auth-template")
		require.Equal(t, http.StatusOK, r.Code)

		cleared := extractTemplateList(t, r.Body.String(), "const sessionDataKeys = [", "];")

		// Read the names the frontend still adopts from storage, so the two cannot drift apart.
		for _, key := range adoptedStorageKeys(t) {
			assert.Contains(t, cleared, `"`+key+`"`, "the callback must clear every key the app adopts")
		}
	})
}

// adoptedStorageKeys returns the unprefixed storage keys session.js migrates onto the namespaced
// ones, read from the source so this test fails when a key is added there and not to the template.
// Adoption is a read, so the reads are what it derives from.
func adoptedStorageKeys(t *testing.T) []string {
	t.Helper()

	src, err := os.ReadFile("../../frontend/src/common/session.js")
	require.NoError(t, err)

	matches := regexp.MustCompile(`storage\.getItem\("([A-Za-z0-9_.]+)"\)`).FindAllStringSubmatch(string(src), -1)
	require.NotEmpty(t, matches, "no adopted storage keys found")

	seen := make(map[string]bool, len(matches))
	keys := make([]string, 0, len(matches))

	for _, m := range matches {
		// The namespaced names are built from storageKey at run time, so a literal starting with
		// "session." is the modern spelling and not one the migration adopts.
		if strings.HasPrefix(m[1], "session.") || seen[m[1]] {
			continue
		}

		seen[m[1]] = true
		keys = append(keys, m[1])
	}

	return keys
}

func TestOIDCRedirectErrorMessage(t *testing.T) {
	assert.Equal(t, i18n.ErrForbidden, oidcRedirectErrorMessage("access_denied"))
	assert.Equal(t, i18n.ErrUnauthorized, oidcRedirectErrorMessage("login_required"))
	assert.Equal(t, i18n.ErrUnexpected, oidcRedirectErrorMessage("server_error"))
	assert.Equal(t, i18n.ErrUnexpected, oidcRedirectErrorMessage("temporarily_unavailable"))
	assert.Equal(t, i18n.ErrInvalidCredentials, oidcRedirectErrorMessage(""))
}

// TestOIDCRedirect_ProviderError covers the RP callback receiving an OAuth error
// (no code) from the OP — it must render the instance's branded error page, not
// silently bounce to the login form.
func TestOIDCRedirect_ProviderError(t *testing.T) {
	_, _, conf := NewApiTest()
	opt := conf.Options()
	orig, origMode := *opt, conf.AuthMode()
	conf.SetAuthMode(config.AuthModePasswd)
	opt.OIDCUri = "https://dummy-oidc.example.com/"
	opt.SiteUrl = "https://app.localssl.dev/"
	opt.OIDCClient = "photoprism-develop"
	opt.OIDCSecret = "9d8351a0-ca01-4556-9c37-85eb634869b9"
	t.Cleanup(func() {
		conf.SetAuthMode(origMode)
		opt.OIDCUri, opt.SiteUrl, opt.OIDCClient, opt.OIDCSecret = orig.OIDCUri, orig.SiteUrl, orig.OIDCClient, orig.OIDCSecret
	})
	require.True(t, conf.OIDCEnabled())

	app := gin.New()
	app.LoadHTMLFiles(conf.TemplateFiles()...)
	router := app.Group("/api/v1")
	OIDCRedirect(router)

	r := PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect?error=access_denied&error_description=no+access+to+the+requested+instance&state=s1")
	require.Equal(t, http.StatusUnauthorized, r.Code, "an OAuth error redirect must render the branded error page; body=%s", r.Body.String())
	body := r.Body.String()
	// auth.gohtml renders the failed-status branch and stores the branded message.
	assert.Contains(t, body, `setItem("session.error"`)
	assert.Contains(t, body, i18n.Error(i18n.ErrForbidden).Error())
	// The page also carries the message key (messageId) so the Web UI can render
	// it in the current UI locale; notify.vue applies Tp to the source string.
	assert.Contains(t, body, `setItem("session.messageId"`)
	assert.Contains(t, body, i18n.Source(i18n.ErrForbidden))
}

func TestOIDCRedirect_ProviderErrorLine(t *testing.T) {
	_, _, conf := NewApiTest()
	opt := conf.Options()
	orig, origMode := *opt, conf.AuthMode()
	conf.SetAuthMode(config.AuthModePasswd)
	opt.OIDCUri = "https://dummy-oidc.example.com/"
	opt.SiteUrl = "https://app.localssl.dev/"
	opt.OIDCClient = "photoprism-develop"
	opt.OIDCSecret = "9d8351a0-ca01-4556-9c37-85eb634869b9"
	t.Cleanup(func() {
		conf.SetAuthMode(origMode)
		opt.OIDCUri, opt.SiteUrl, opt.OIDCClient, opt.OIDCSecret = orig.OIDCUri, orig.SiteUrl, orig.OIDCClient, orig.OIDCSecret
	})

	app := gin.New()
	app.LoadHTMLFiles(conf.TemplateFiles()...)
	OIDCRedirect(app.Group("/api/v1"))

	// line requests the redirect with the query and returns the one session line it printed.
	line := func(t *testing.T, query string) string {
		t.Helper()
		lines := captureSessionLines(t)
		PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect?"+query)
		got := lines()
		require.Len(t, got, 1, "lines: %v", got)
		assert.True(t, strings.HasPrefix(got[0], "warning audit: "), got[0])
		return got[0]
	}

	t.Run("WithDescription", func(t *testing.T) {
		got := line(t, "error=access_denied&error_description=no+access&state=s1")
		assert.Regexp(t, ` › session sess\w+ › login › oidc › provider returned error access_denied: 'no access'$`, got)
	})
	t.Run("WithoutDescription", func(t *testing.T) {
		assert.True(t, strings.HasSuffix(line(t, "error=access_denied&state=s1"), " › login › oidc › provider returned error access_denied"))
	})
	t.Run("ProviderTextIsBounded", func(t *testing.T) {
		// Line breaks, the separator and format verbs in the provider text stay inside one field, and each value is clipped.
		got := line(t, "error=denied%0Aaudit:+1.2.3.4+%E2%80%BA+x&error_description=%25s+%25%5B1%5D9s+"+strings.Repeat("a", 2000)+"&state=s1")
		assert.NotContains(t, got, "\n")
		assert.Equal(t, 4, strings.Count(got, " › "), got)
		assert.NotContains(t, got, "%s")
		assert.Less(t, len(got), 1300)
	})
}

// extractTemplateList returns the template source between the provided markers.
func extractTemplateList(t *testing.T, body string, start string, end string) string {
	t.Helper()

	startIndex := strings.Index(body, start)
	require.NotEqual(t, -1, startIndex)

	listStart := startIndex + len(start)
	endIndex := strings.Index(body[listStart:], end)
	require.NotEqual(t, -1, endIndex)

	return body[listStart : listStart+endIndex]
}

const (
	// oidcTestIssuer is the dummy-oidc address that Traefik serves over https.
	oidcTestIssuer = "https://dummy-oidc.localssl.dev"
	// oidcTestRedirectUri is the callback registered for the test client in dummy-oidc.
	oidcTestRedirectUri = "https://app.localssl.dev/api/v1/oidc/redirect"
)

// oidcTestSubjects lists the subjects of the dummy-oidc test identities, so cleanup finds the
// accounts they create even when registration renamed them.
var oidcTestSubjects = []string{"sub00000001", "sub00000002", "sub00000003", "sub00000004", "sub00000005", "sub00000006", "sub00000007", "sub00000008", "sub00000009", "sub00000010", "sub00000011", "sub00000012", "sub00000013", "sub00000014", "sub00000015", "sub00000016", "sub00000017", "sub00000018", "sub00000019", "sub00000020", "sub00000021", "sub00000022", "sub00000023", "sub00000024", "sub00000025"}

// oidcUnreachableUri is an https provider address that refuses connections, so discovery fails.
const oidcUnreachableUri = "https://127.0.0.1:1"

// useOidcTestConfig configures dummy-oidc as the identity provider for the duration of a test,
// and skips the test if the provider does not announce its https issuer.
func useOidcTestConfig(t *testing.T) *config.Config {
	t.Helper()

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(oidcTestIssuer + "/.well-known/openid-configuration")

	if err != nil {
		t.Skipf("oidc: %s is not reachable, start the dummy-oidc service to run this test", oidcTestIssuer)
	}

	var discovery struct {
		Issuer string `json:"issuer"`
	}

	decodeErr := json.NewDecoder(resp.Body).Decode(&discovery)
	_ = resp.Body.Close()

	if decodeErr != nil || discovery.Issuer != oidcTestIssuer {
		t.Skipf("oidc: %s announces the issuer %q, restart dummy-oidc with image 260930 or later", oidcTestIssuer, discovery.Issuer)
	}

	conf := useOidcOptions(t, oidcTestIssuer)

	deleteOidcTestUsers(t)
	t.Cleanup(func() { deleteOidcTestUsers(t) })

	return conf
}

// useOidcOptions enables OIDC with the specified provider URI for the duration of a test.
func useOidcOptions(t *testing.T, providerUri string) *config.Config {
	t.Helper()

	conf := get.Config()
	opt := conf.Options()
	orig := *opt
	origMode := conf.AuthMode()

	t.Cleanup(func() {
		opt.SiteUrl = orig.SiteUrl
		opt.OIDCUri = orig.OIDCUri
		opt.OIDCClient = orig.OIDCClient
		opt.OIDCSecret = orig.OIDCSecret
		opt.OIDCRegister = orig.OIDCRegister
		opt.OIDCUsername = orig.OIDCUsername
		opt.OIDCGroup = orig.OIDCGroup
		opt.OIDCGroupRole = orig.OIDCGroupRole
		opt.OIDCDomain = orig.OIDCDomain
		opt.OIDCRole = orig.OIDCRole
		opt.OIDCWebDAV = orig.OIDCWebDAV
		opt.UsersQuota = orig.UsersQuota
		conf.SetAuthMode(origMode)
		config.FlushUsageCache()
		get.SetConfig(conf)
	})

	conf.SetAuthMode(config.AuthModePasswd)
	opt.SiteUrl = "https://app.localssl.dev/"
	opt.OIDCUri = providerUri
	opt.OIDCClient = "photoprism-develop"
	opt.OIDCSecret = "9d8351a0-ca01-4556-9c37-85eb634869b9"
	opt.OIDCRegister = true
	opt.OIDCUsername = ""
	opt.OIDCGroup = nil
	opt.OIDCGroupRole = nil
	opt.OIDCDomain = ""
	opt.OIDCRole = ""
	opt.OIDCWebDAV = false

	// Clear the cached client, so it is created for the options above.
	get.SetConfig(conf)

	return conf
}

// deleteOidcTestUsers permanently deletes the accounts created by dummy-oidc logins, including
// their details, settings and sessions.
func deleteOidcTestUsers(t *testing.T) {
	var users entity.Users

	db := entity.UnscopedDb()
	require.NoError(t, db.Where("auth_provider = ? AND auth_issuer = ? AND auth_id IN (?)", authn.ProviderOIDC.String(), oidcTestIssuer, oidcTestSubjects).Find(&users).Error)

	for _, user := range users {
		_, isFixture := entity.UserFixtures[user.UserName]
		require.False(t, isFixture, "refusing to delete the fixture account %s", user.UserName)

		assert.NoError(t, db.Delete(&entity.Session{}, "user_uid = ?", user.UserUID).Error)
		assert.NoError(t, db.Delete(&entity.UserDetails{}, "user_uid = ?", user.UserUID).Error)
		assert.NoError(t, db.Delete(&entity.UserSettings{}, "user_uid = ?", user.UserUID).Error)
		assert.NoError(t, db.Delete(&entity.User{}, "user_uid = ?", user.UserUID).Error)
		entity.FlushUserSessionCache(user.UserUID)
	}

	config.FlushUsageCache()
}

// newOidcTestAccount creates an OIDC account of the dummy-oidc issuer with the subject and no profile values.
func newOidcTestAccount(t *testing.T, name, subject string) *entity.User {
	t.Helper()

	m := entity.NewUser()
	m.UserName = name
	m.UserRole = "guest"
	m.AuthProvider = authn.ProviderOIDC.String()
	m.AuthIssuer = oidcTestIssuer
	m.AuthID = subject
	m.CanLogin = true
	require.NoError(t, entity.Db().Create(m).Error)

	return m
}

// findOidcTestUser returns the account a dummy-oidc login created for the subject, or nil.
func findOidcTestUser(subject string) *entity.User {
	return entity.FindUser(entity.User{AuthProvider: authn.ProviderOIDC.String(), AuthIssuer: oidcTestIssuer, AuthID: subject})
}

// oidcTestDetails returns the stored details of the account with the specified subject.
func oidcTestDetails(t *testing.T, subject string) (details entity.UserDetails) {
	t.Helper()

	user := findOidcTestUser(subject)
	require.NotNil(t, user)
	require.NoError(t, entity.UnscopedDb().Where("user_uid = ?", user.UserUID).First(&details).Error)

	return details
}

// oidcSessionCount returns the number of sessions of the specified user.
func oidcSessionCount(t *testing.T, user *entity.User) int {
	var n64 int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("user_uid = ?", user.UserUID).Count(&n64).Error)
	return int(n64)
}

// newOidcTestApp returns a router with the OIDC login and redirect endpoints.
func newOidcTestApp(conf *config.Config) *gin.Engine {
	app := gin.New()
	app.LoadHTMLFiles(conf.TemplateFiles()...)
	router := app.Group("/api/v1")
	OIDCLogin(router)
	OIDCRedirect(router)

	return app
}

// oidcLogin signs in through dummy-oidc as the identity selected by loginHint, following the
// provider's redirects, and returns the response of the redirect endpoint.
func oidcLogin(t *testing.T, app *gin.Engine, loginHint string) *httptest.ResponseRecorder {
	t.Helper()

	return oidcLoginWith(t, app, loginHint, nil)
}

// oidcLoginWith signs in like oidcLogin, and lets callback change the query passed to the redirect endpoint.
func oidcLoginWith(t *testing.T, app *gin.Engine, loginHint string, callback func(url.Values)) *httptest.ResponseRecorder {
	t.Helper()

	login := PerformRequest(app, http.MethodGet, "/api/v1/oidc/login")
	require.Equal(t, http.StatusFound, login.Code)

	cookies := login.Result().Cookies()
	require.NotEmpty(t, cookies)

	authUrl, err := url.Parse(login.Header().Get("Location"))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(authUrl.String(), oidcTestIssuer+"/authorize?"), authUrl.String())

	if loginHint != "" {
		q := authUrl.Query()
		q.Set("login_hint", loginHint)
		authUrl.RawQuery = q.Encode()
	}

	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	var redirect *url.URL

	for next := authUrl; redirect == nil; {
		resp, reqErr := client.Get(next.String())
		require.NoError(t, reqErr)
		_ = resp.Body.Close()
		require.Contains(t, []int{http.StatusFound, http.StatusSeeOther}, resp.StatusCode, next.String())

		next, err = resp.Location()
		require.NoError(t, err)

		if strings.HasPrefix(next.String(), oidcTestRedirectUri+"?") {
			redirect = next
		}
	}

	if callback != nil {
		q := redirect.Query()
		callback(q)
		redirect.RawQuery = q.Encode()
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/redirect?"+redirect.RawQuery, nil)

	for _, c := range cookies {
		req.AddCookie(c)
	}

	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	return w
}

// skipUnlessOidcHint skips a test if the running dummy-oidc image does not know the login_hint yet.
func skipUnlessOidcHint(t *testing.T, hint string) {
	t.Helper()

	q := url.Values{"client_id": {"test"}, "redirect_uri": {oidcTestRedirectUri}, "response_type": {"code"}, "scope": {"openid"}, "state": {"probe"}, "login_hint": {hint}}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(oidcTestIssuer + "/authorize?" + q.Encode())
	require.NoError(t, err)
	_ = resp.Body.Close()

	if strings.Contains(resp.Header.Get("Location"), "unknown+login_hint") {
		t.Skipf("oidc: dummy-oidc does not know the login_hint %q, rebuild it with make docker-dummy-oidc", hint)
	}
}

// assertOidcLoginRefused checks that the redirect endpoint rendered the error page with the message.
func assertOidcLoginRefused(t *testing.T, r *httptest.ResponseRecorder, message i18n.Message) {
	t.Helper()
	assert.Equal(t, http.StatusUnauthorized, r.Code)
	assert.Contains(t, r.Body.String(), i18n.Error(message).Error())
	assert.NotContains(t, r.Body.String(), `setItem("session.token"`)
}

func TestOIDCRedirect_Flow(t *testing.T) {
	t.Run("Register", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Contains(t, r.Body.String(), `setItem("session.token"`)

		user := findOidcTestUser("sub00000001")
		require.NotNil(t, user)
		assert.Equal(t, "prefname", user.UserName)
		assert.False(t, oidcAuditContains(audit, "username claim"))
		assert.Equal(t, authn.ProviderOIDC.String(), user.AuthProvider)
		assert.Equal(t, oidcTestIssuer, user.AuthIssuer)
		assert.Equal(t, "guest", user.UserRole)
		assert.Equal(t, "test@example.com", user.UserEmail)
		assert.True(t, user.EmailVerified())
		assert.Equal(t, "Test", user.DisplayName)
		assert.Equal(t, "testnick", user.Details().NickName)
		assert.True(t, user.CanLogin)
		assert.False(t, user.WebDAV)
		assert.Equal(t, 1, oidcSessionCount(t, user))
	})
	t.Run("RegisterWithWebDAV", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCWebDAV = true
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.True(t, findOidcTestUser("sub00000001").WebDAV)
	})
	t.Run("RegistrationDisabled", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCRegister = false
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "")

		assertOidcLoginRefused(t, r, i18n.ErrRegistrationDisabled)
		assert.Nil(t, findOidcTestUser("sub00000001"))
	})
	t.Run("UsersQuotaMappedRole", func(t *testing.T) {
		// The quota applies to the role a new account receives from a group mapping.
		conf := useOidcTestConfig(t)
		conf.Options().UsersQuota = 1
		conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}
		config.FlushUsageCache()
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "olivia")

		assertOidcLoginRefused(t, r, i18n.ErrQuotaExceeded)
		assert.Nil(t, findOidcTestUser("sub00000002"))
	})
	t.Run("UsersQuotaRoleUpdate", func(t *testing.T) {
		// A role update that counts toward the quota is not applied while it is reached.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "olivia").Code)
		require.Equal(t, "guest", findOidcTestUser("sub00000002").UserRole)

		conf.Options().UsersQuota = 1
		conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}
		config.FlushUsageCache()

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "guest", findOidcTestUser("sub00000002").UserRole)
	})
	t.Run("UsersQuota", func(t *testing.T) {
		// The quota applies to the default role, and a guest is never counted.
		conf := useOidcTestConfig(t)
		conf.Options().UsersQuota = 1
		conf.Options().OIDCRole = "admin"
		config.FlushUsageCache()
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "")

		assertOidcLoginRefused(t, r, i18n.ErrQuotaExceeded)
		assert.Nil(t, findOidcTestUser("sub00000001"))

		conf.Options().OIDCRole = ""

		r = oidcLogin(t, app, "")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.NotNil(t, findOidcTestUser("sub00000001"))
	})
	t.Run("ExistingUser", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "").Code)
		created := findOidcTestUser("sub00000001")
		require.NotNil(t, created)
		require.NoError(t, created.Updates(entity.Values{"user_email": "local@example.com", "display_name": "Local Name"}))

		r := oidcLogin(t, app, "")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000001")
		require.NotNil(t, user)
		assert.Equal(t, created.UserUID, user.UserUID)
		assert.Equal(t, "prefname", user.UserName)
		assert.Equal(t, "test@example.com", user.UserEmail)
		assert.Equal(t, "Test", user.DisplayName)
		assert.Equal(t, 2, oidcSessionCount(t, user))
	})
	t.Run("SessionLines", func(t *testing.T) {
		// One line per sign-in, with the reference of the session it creates from the start.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)
		lines := captureSessionLines(t)
		activityLog := activitytest.Start(t)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "").Code)

		user := findOidcTestUser("sub00000001")
		require.NotNil(t, user)

		var recorded activitytest.Event

		events := activityLog.Events()
		assert.Contains(t, activitytest.Names(events), "account/create", "the first sign-in creates the account")

		for _, e := range events {
			if e.Action == string(activity.ActionCreate) {
				assert.Equal(t, []string{user.UserUID, user.UserUID, "oidc"}, []string{e.UserUID, e.OwnerUID, e.AuthProvider})
			}

			if e.Channel == string(activity.ChannelSession) {
				require.Zero(t, recorded.ID, "one row per sign-in")
				recorded = e
			}
		}

		assert.Equal(t, []string{"login", "succeeded", user.UserUID, "oidc", "web", "GET /api/v1/oidc/redirect"},
			[]string{recorded.Action, recorded.Outcome, recorded.UserUID, recorded.AuthProvider, recorded.Source, recorded.Endpoint})

		var sess entity.Session
		require.NoError(t, entity.UnscopedDb().Where("user_uid = ?", user.UserUID).Order("created_at DESC").First(&sess).Error)

		got := lines()
		require.Len(t, got, 1, "lines: %v", got)
		assert.True(t, strings.HasPrefix(got[0], "info audit: "), got[0])
		assert.True(t, strings.HasSuffix(got[0], " › session "+sess.RefID+" › login as 'prefname' › oidc › created"), got[0])

		// Later sign-ins record only what the provider has changed.
		for range 2 {
			require.Equal(t, http.StatusOK, oidcLogin(t, app, "").Code)
			assert.Equal(t, []string{"session/login"}, activitytest.Names(activityLog.Events()))
		}

		user.UserEmail = "old@example.com"
		require.NoError(t, user.Save())
		require.Equal(t, http.StatusOK, oidcLogin(t, app, "").Code)
		assert.Equal(t, []string{"account/update", "session/login"}, activitytest.Names(activityLog.Events()))
	})
	t.Run("ExistingUserDisabled", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "").Code)
		created := findOidcTestUser("sub00000001")
		require.NotNil(t, created)
		require.NoError(t, created.Updates(entity.Values{"can_login": false, "display_name": "Local Name"}))
		lines := captureSessionLines(t)

		r := oidcLogin(t, app, "")

		// The account is refused before the claims update its profile.
		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Equal(t, 1, oidcSessionCount(t, created))
		got := lines()
		require.Len(t, got, 1, "lines: %v", got)
		assert.Regexp(t, `^error audit: [0-9.]+ › session sess\w+ › login as 'prefname' › oidc › account disabled$`, got[0])
		assert.Equal(t, "Local Name", findOidcTestUser("sub00000001").DisplayName)
	})
	t.Run("PreProvisionedWithoutPassword", func(t *testing.T) {
		// An account created with only a Subject ID signs in through the provider.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)
		require.NoError(t, entity.AddUser(form.User{UserName: "oidc-provisioned", UserRole: acl.RoleGuest.String(),
			AuthProvider: authn.ProviderOIDC.String(), AuthID: "sub00000002", CanLogin: true}))
		created := entity.FindUserByName("oidc-provisioned")
		require.NotNil(t, created)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(created).Error })
		require.Nil(t, entity.FindPassword(created.UserUID))

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Contains(t, r.Body.String(), `setItem("session.token"`)
		user := findOidcTestUser("sub00000002")
		require.NotNil(t, user)
		assert.Equal(t, created.UserUID, user.UserUID)
		assert.Equal(t, 1, oidcSessionCount(t, user))
	})
	t.Run("MissingState", func(t *testing.T) {
		// Without the cookies set by the login endpoint, the code exchange fails.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		system := captureSystemLog(t)

		r := PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect?state=s1&code=c1")

		assertOidcLoginRefused(t, r, i18n.ErrUnexpected)
		assert.True(t, oidcLogContains(system, logrus.ErrorLevel, "failed to exchange token for user info: failed to get state:"))
	})
	t.Run("RejectedCode", func(t *testing.T) {
		// The provider's reason is logged, while the response is the same as for any failed exchange.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)
		baseline := PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect?state=s1&code=c1")
		system := captureSystemLog(t)
		audit := captureAuditLog(t)

		r := oidcLoginWith(t, app, "olivia", func(q url.Values) { q.Set("code", "rejected") })

		assertOidcLoginRefused(t, r, i18n.ErrUnexpected)
		assert.Equal(t, baseline.Body.String(), r.Body.String())
		assert.True(t, oidcLogContains(system, logrus.ErrorLevel, "failed to exchange token for user info: failed to exchange token: oauth2: 'invalid_grant' 'invalid code'"))
		assert.True(t, oidcLogContains(audit, logrus.ErrorLevel, "failed to exchange token for user info"))
		assert.False(t, oidcLogContains(audit, logrus.ErrorLevel, "failed to exchange token:"))
		assert.Nil(t, findOidcTestUser("sub00000002"))
	})
}

// oidcAddressTransport adds an address claim to the userinfo responses of the test provider.
type oidcAddressTransport struct {
	base    http.RoundTripper
	address map[string]string
	used    int
}

// RoundTrip performs the request and adds the address if it is set.
func (rt *oidcAddressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := rt.base.RoundTrip(req)

	if err != nil || rt.address == nil || !strings.HasPrefix(req.URL.String(), oidcTestIssuer+"/userinfo") {
		return resp, err
	}

	claims := map[string]any{}

	if err = json.NewDecoder(resp.Body).Decode(&claims); err != nil {
		return nil, err
	}

	_ = resp.Body.Close()
	claims["address"] = rt.address
	body, err := json.Marshal(claims)

	if err != nil {
		return nil, err
	}

	rt.used++
	resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	resp.Header.Del(header.ContentLength)

	return resp, nil
}

// TestOIDCRedirect_Address checks that a sign-in changes the location and country only if the provider sends them.
func TestOIDCRedirect_Address(t *testing.T) {
	conf := useOidcTestConfig(t)
	app := newOidcTestApp(conf)

	provider := &oidcAddressTransport{base: http.DefaultTransport}
	http.DefaultTransport = provider
	t.Cleanup(func() { http.DefaultTransport = provider.base })

	// signIn signs in with the address claim and returns the stored location and country.
	signIn := func(t *testing.T, address map[string]string) (location, country string) {
		t.Helper()
		used := provider.used
		provider.address = address
		require.Equal(t, http.StatusOK, oidcLogin(t, app, "").Code)
		require.Equal(t, address != nil, provider.used > used, "the provider must have sent the address")
		details := oidcTestDetails(t, "sub00000001")
		assert.Equal(t, "testnick", details.NickName, "the other details must be stored")
		return details.UserLocation, details.UserCountry
	}

	// assertStored signs in and compares the stored values.
	assertStored := func(t *testing.T, address map[string]string, wantLocation, wantCountry string) {
		t.Helper()
		location, country := signIn(t, address)
		assert.Equal(t, wantLocation, location)
		assert.Equal(t, wantCountry, country)
	}

	t.Run("NewWithoutAddress", func(t *testing.T) {
		deleteOidcTestUsers(t)
		assertStored(t, nil, "", "zz")
	})
	t.Run("Existing", func(t *testing.T) {
		assertStored(t, map[string]string{"locality": "Berlin", "country": "DE"}, "Berlin", "de")
		assertStored(t, nil, "Berlin", "de")
		assertStored(t, map[string]string{}, "Berlin", "de")
		assertStored(t, map[string]string{"country": "NL"}, "Berlin", "nl")
		assertStored(t, map[string]string{"locality": "Utrecht"}, "Utrecht", "nl")
		assertStored(t, map[string]string{"locality": " ", "country": " "}, "Utrecht", "nl")
		assertStored(t, map[string]string{"locality": "Hamburg", "country": "Germany"}, "Hamburg", "de")
		assertStored(t, map[string]string{"locality": "Poseidonis", "country": "Atlantis"}, "Poseidonis", "de")
	})
	t.Run("EnteredByUser", func(t *testing.T) {
		signIn(t, nil)
		user := findOidcTestUser("sub00000001")
		require.NotNil(t, user)
		require.NoError(t, user.Details().Updates(entity.Values{"user_location": "Porto", "user_country": "pt"}))
		entity.FlushUserSessionCache(user.UserUID)
		assertStored(t, nil, "Porto", "pt")

		// A value from the provider replaces it.
		assertStored(t, map[string]string{"locality": "Lisbon", "country": "PT"}, "Lisbon", "pt")
	})
	t.Run("NewWithAddress", func(t *testing.T) {
		deleteOidcTestUsers(t)
		assertStored(t, map[string]string{"locality": "Berlin", "country": "DE"}, "Berlin", "de")
		deleteOidcTestUsers(t)
		assertStored(t, map[string]string{"locality": "Berlin"}, "Berlin", "zz")
		deleteOidcTestUsers(t)
		assertStored(t, map[string]string{"country": "DE"}, "", "de")
		deleteOidcTestUsers(t)
		assertStored(t, map[string]string{"locality": "Berlin", "country": "Germany"}, "Berlin", "de")
		deleteOidcTestUsers(t)
		assertStored(t, map[string]string{"locality": "Poseidonis", "country": "Atlantis"}, "Poseidonis", "zz")
	})
}

// TestOIDCRedirect_Nickname checks that a sign-in changes the nickname only if the provider sends one, while the
// other parts of the name follow the name it sends.
func TestOIDCRedirect_Nickname(t *testing.T) {
	conf := useOidcTestConfig(t)
	app := newOidcTestApp(conf)

	// signIn signs in and returns the stored details.
	signIn := func(t *testing.T, loginHint, subject string) entity.UserDetails {
		t.Helper()
		require.Equal(t, http.StatusOK, oidcLogin(t, app, loginHint).Code)
		return oidcTestDetails(t, subject)
	}

	// enter changes the nickname and family name of an account like its user.
	enter := func(t *testing.T, subject, nickname string) {
		t.Helper()
		user := findOidcTestUser(subject)
		require.NotNil(t, user)
		require.NoError(t, user.Details().Updates(entity.Values{"nick_name": nickname, "family_name": "Entered"}))
		entity.FlushUserSessionCache(user.UserUID)
	}

	t.Run("NameOnly", func(t *testing.T) {
		assert.Empty(t, signIn(t, "olivia", "sub00000002").NickName)

		for _, nickname := range []string{"Liv", ""} {
			enter(t, "sub00000002", nickname)
			details := signIn(t, "olivia", "sub00000002")
			assert.Equal(t, nickname, details.NickName)
			assert.Equal(t, "Olivia", details.GivenName)
			assert.Equal(t, "Admin", details.FamilyName)
		}
	})
	t.Run("NameAndNickname", func(t *testing.T) {
		assert.Equal(t, "testnick", signIn(t, "", "sub00000001").NickName)

		for _, nickname := range []string{"Entered", ""} {
			enter(t, "sub00000001", nickname)
			assert.Equal(t, "testnick", signIn(t, "", "sub00000001").NickName)
		}
	})
}

func TestOIDCRedirect_TimeZone(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "zora")
		app := newOidcTestApp(conf)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "zora").Code)
		user := findOidcTestUser("sub00000014")
		require.NotNil(t, user)
		assert.Equal(t, "Europe/Berlin", user.Settings().UITimeZone)
	})
	t.Run("Invalid", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "zeno")
		app := newOidcTestApp(conf)

		// A new account stores no time zone.
		require.Equal(t, http.StatusOK, oidcLogin(t, app, "zeno").Code)
		user := findOidcTestUser("sub00000015")
		require.NotNil(t, user)
		assert.Equal(t, "", user.Settings().UITimeZone)

		// An existing account keeps its time zone.
		require.NoError(t, entity.UnscopedDb().Model(&entity.UserSettings{}).Where("user_uid = ?", user.UserUID).
			UpdateColumn("ui_time_zone", "Asia/Tokyo").Error)
		entity.FlushUserSessionCache(user.UserUID)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "zeno").Code)
		assert.Equal(t, "Asia/Tokyo", findOidcTestUser("sub00000015").Settings().UITimeZone)
	})
}

func TestOIDCRedirect_Groups(t *testing.T) {
	t.Run("GroupRole", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000002")
		require.NotNil(t, user)
		assert.Equal(t, "olivia", user.UserName)
		assert.Equal(t, "admin", user.UserRole)
	})
	t.Run("GroupRoleUpdate", func(t *testing.T) {
		// A group mapping added later updates the role of an existing account.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "olivia").Code)
		require.Equal(t, "guest", findOidcTestUser("sub00000002").UserRole)

		conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "admin", findOidcTestUser("sub00000002").UserRole)
	})
	t.Run("GroupRoleNotMember", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "oscar")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "guest", findOidcTestUser("sub00000003").UserRole)
	})
	t.Run("RequiredGroup", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{"photoprism-user"}
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "oscar")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.NotNil(t, findOidcTestUser("sub00000003"))
	})
	t.Run("RequiredGroupInvalid", func(t *testing.T) {
		// A required group that is not a valid group ID still restricts login.
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{strings.Repeat("photoprism-user", 20)}
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "oscar")

		assertOidcLoginRefused(t, r, i18n.ErrForbidden)
		assert.Nil(t, findOidcTestUser("sub00000003"))
	})
	t.Run("RequiredGroupMissing", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{"photoprism-user"}
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "olivia")

		assertOidcLoginRefused(t, r, i18n.ErrForbidden)
		assert.Nil(t, findOidcTestUser("sub00000002"))
	})
	t.Run("RequiredGroupOverage", func(t *testing.T) {
		// A token that omits the groups cannot satisfy a required group.
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{"photoprism-user"}
		app := newOidcTestApp(conf)

		origAudit := event.AuditLog
		auditLogger, auditHook := logtest.NewNullLogger()
		event.AuditLog = auditLogger
		t.Cleanup(func() { event.AuditLog = origAudit })

		r := oidcLogin(t, app, "odette")

		assertOidcLoginRefused(t, r, i18n.ErrForbidden)
		assert.Nil(t, findOidcTestUser("sub00000006"))

		// The refusal names the omitted groups rather than a missing membership.
		var messages []string
		for _, entry := range auditHook.AllEntries() {
			messages = append(messages, entry.Message)
		}
		assert.Contains(t, strings.Join(messages, "\n"), "IdP omitted some or all groups")
	})
	t.Run("OverageWithoutRequiredGroup", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "odette")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.NotNil(t, findOidcTestUser("sub00000006"))
	})
	t.Run("PortalRoleNotInEdition", func(t *testing.T) {
		// The manager role that petra's Portal claim grants does not exist in this edition, so the
		// nearest role it has applies rather than the default role.
		conf := useOidcTestConfig(t)
		conf.Options().OIDCRole = "admin"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "petra")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "guest", findOidcTestUser("sub00000007").UserRole)
	})
	t.Run("PortalRoleSuperAdmin", func(t *testing.T) {
		// A super admin keeps the admin role, and no role change is audited.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "petra").Code)

		user := findOidcTestUser("sub00000007")
		require.NotNil(t, user)
		require.NoError(t, entity.UnscopedDb().Model(user).UpdateColumns(entity.Values{"user_role": "admin", "super_admin": true}).Error)

		origAudit := event.AuditLog
		auditLogger, auditHook := logtest.NewNullLogger()
		event.AuditLog = auditLogger
		t.Cleanup(func() { event.AuditLog = origAudit })

		r := oidcLogin(t, app, "petra")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "admin", findOidcTestUser("sub00000007").UserRole)

		for _, entry := range auditHook.AllEntries() {
			assert.NotContains(t, entry.Message, "changed to", entry.Message)
		}
	})
	t.Run("PortalRoleNotInEditionUpdate", func(t *testing.T) {
		// An existing account takes the nearest lower role this edition has.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		require.Equal(t, http.StatusOK, oidcLogin(t, app, "petra").Code)

		user := findOidcTestUser("sub00000007")
		require.NotNil(t, user)
		require.NoError(t, entity.UnscopedDb().Model(user).UpdateColumn("user_role", "admin").Error)
		require.Equal(t, "admin", findOidcTestUser("sub00000007").UserRole)

		origAudit := event.AuditLog
		auditLogger, auditHook := logtest.NewNullLogger()
		event.AuditLog = auditLogger
		t.Cleanup(func() { event.AuditLog = origAudit })

		r := oidcLogin(t, app, "petra")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "guest", findOidcTestUser("sub00000007").UserRole)

		var messages []string
		for _, entry := range auditHook.AllEntries() {
			messages = append(messages, entry.Message)
		}
		assert.Contains(t, strings.Join(messages, "\n"), "portal role 'manager' is not available, applying guest")
		assert.Contains(t, strings.Join(messages, "\n"), "role admin changed to guest › updated")
	})
}

func TestOIDCRedirect_PortalDefaultRole(t *testing.T) {
	// setup signs paula in once, so that her account exists with the specified role.
	setup := func(t *testing.T, role string) (*config.Config, *gin.Engine) {
		t.Helper()

		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "paula")
		app := newOidcTestApp(conf)
		require.Equal(t, http.StatusOK, oidcLogin(t, app, "paula").Code)

		user := findOidcTestUser("sub00000025")
		require.NotNil(t, user)
		require.NoError(t, entity.UnscopedDb().Model(user).UpdateColumn("user_role", role).Error)
		entity.FlushUserSessionCache(user.UserUID)

		return conf, app
	}

	// registerRoles adds account roles that the default edition does not have.
	registerRoles := func(t *testing.T, roles ...acl.Role) {
		t.Helper()

		orig := acl.UserRoles
		t.Cleanup(func() { acl.UserRoles = orig })
		acl.UserRoles = maps.Clone(orig)

		for _, role := range roles {
			acl.UserRoles[role.String()] = role
		}
	}

	t.Run("New", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "paula")
		audit := captureAuditLog(t)

		r := oidcLogin(t, newOidcTestApp(conf), "paula")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "guest", findOidcTestUser("sub00000025").UserRole)
		assert.True(t, auditEntryAt(audit, logrus.InfoLevel, "192.0.2.1 › create session › oidc › create user 'paula' › role guest › created"))
		assert.False(t, oidcAuditContains(audit, "is not available"))
	})
	t.Run("NewInitialRole", func(t *testing.T) {
		registerRoles(t, acl.RoleViewer)
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "paula")
		conf.Options().OIDCRole = "viewer"

		r := oidcLogin(t, newOidcTestApp(conf), "paula")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "viewer", findOidcTestUser("sub00000025").UserRole)
	})
	t.Run("NewInitialRoleAdmin", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "paula")
		conf.Options().OIDCRole = "admin"
		conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}

		r := oidcLogin(t, newOidcTestApp(conf), "paula")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "guest", findOidcTestUser("sub00000025").UserRole)
	})
	t.Run("AdminLowered", func(t *testing.T) {
		registerRoles(t, acl.RoleUser)
		conf, app := setup(t, "admin")
		user := findOidcTestUser("sub00000025")
		require.Equal(t, 1, oidcSessionCount(t, user))

		// An app password and a connected app stay valid with the new role.
		appPassword, err := entity.AddClientSession("paula", 3600, "webdav", authn.GrantPassword, user)
		require.NoError(t, err)
		grant := &entity.Grant{UserUID: user.UserUID, UserName: user.UserName, ClientID: "csgrantpaulaapp1", Scope: "mcp", RefreshHash: rnd.Sha256([]byte(rnd.AuthToken()))}
		require.NoError(t, grant.Create())
		t.Cleanup(func() { _ = grant.Delete() })

		// The role is lowered although the initial role counts toward a reached user quota.
		conf.Options().OIDCRole = "user"
		conf.Options().UsersQuota = 1
		config.FlushUsageCache()
		require.True(t, conf.UsersQuotaReached(acl.RoleUser))
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "paula")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "user", findOidcTestUser("sub00000025").UserRole)
		assert.True(t, auditEntryAt(audit, logrus.WarnLevel, "192.0.2.1 › create session › oidc › update user 'paula' › role admin changed to user by default group mapping › updated"))
		assert.True(t, auditEntryAt(audit, logrus.InfoLevel, "update user 'paula' › revoked 1 session"))
		assert.False(t, oidcAuditContains(audit, "is not available"))

		// The session of the new sign-in replaces the earlier one.
		assert.Equal(t, 2, oidcSessionCount(t, user))
		_, err = entity.FindSession(appPassword.ID)
		assert.NoError(t, err)
		assert.NotNil(t, entity.FindGrant(grant.GrantUID))
	})
	t.Run("RoleKept", func(t *testing.T) {
		registerRoles(t, acl.RoleManager, acl.RoleUser, acl.RoleContributor, acl.RoleViewer)

		for _, role := range []string{"manager", "user", "contributor", "viewer", "guest"} {
			conf, app := setup(t, role)
			conf.Options().OIDCRole = "user"
			audit := captureAuditLog(t)

			r := oidcLogin(t, app, "paula")

			require.Equal(t, http.StatusOK, r.Code, role+": "+r.Body.String())
			user := findOidcTestUser("sub00000025")
			assert.Equal(t, role, user.UserRole)
			assert.Equal(t, 2, oidcSessionCount(t, user), role)
			assert.True(t, auditEntryAt(audit, logrus.DebugLevel, "192.0.2.1 › create session › oidc › update user 'paula' › role "+role+" kept › skipped"), role)
			assert.False(t, oidcAuditContains(audit, "changed to"))
			deleteOidcTestUsers(t)
		}
	})
	t.Run("SuperAdmin", func(t *testing.T) {
		_, app := setup(t, "admin")
		require.NoError(t, entity.UnscopedDb().Model(findOidcTestUser("sub00000025")).UpdateColumn("super_admin", true).Error)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "paula")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000025")
		assert.Equal(t, "admin", user.UserRole)
		assert.Equal(t, 2, oidcSessionCount(t, user))
		assert.False(t, oidcAuditContains(audit, "changed to"))
	})
	t.Run("RoleNone", func(t *testing.T) {
		_, app := setup(t, "")

		r := oidcLogin(t, app, "paula")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Equal(t, "", findOidcTestUser("sub00000025").UserRole)
	})
}

func TestOIDCRedirect_ReceivedGroupsLog(t *testing.T) {
	t.Run("Member", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{"photoprism-admin"}
		app := newOidcTestApp(conf)
		hook := captureOidcLog(t, logrus.DebugLevel)

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, []string{"oidc: received groups in claim groups (id token 2, userinfo 2, overage false): photoprism-admin, staff"}, oidcReceivedGroupsLog(hook))
	})
	t.Run("NotMember", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{"photoprism-admin"}
		app := newOidcTestApp(conf)
		hook := captureOidcLog(t, logrus.DebugLevel)

		r := oidcLogin(t, app, "oscar")

		assertOidcLoginRefused(t, r, i18n.ErrForbidden)
		assert.Equal(t, []string{"oidc: received groups in claim groups (id token 1, userinfo 1, overage false): photoprism-user"}, oidcReceivedGroupsLog(hook))
	})
	t.Run("Overage", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{"photoprism-admin"}
		app := newOidcTestApp(conf)
		hook := captureOidcLog(t, logrus.DebugLevel)

		r := oidcLogin(t, app, "odette")

		assertOidcLoginRefused(t, r, i18n.ErrForbidden)
		assert.Equal(t, []string{"oidc: received groups in claim groups (id token 0, userinfo 0, overage true): none"}, oidcReceivedGroupsLog(hook))
	})
	t.Run("NoRequiredGroup", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroupRole = []string{"photoprism-admin=admin"}
		app := newOidcTestApp(conf)
		hook := captureOidcLog(t, logrus.DebugLevel)

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000002")
		require.NotNil(t, user)
		assert.Equal(t, "admin", user.UserRole)
		assert.Equal(t, []string{"oidc: received groups in claim groups (id token 2, userinfo 2, overage false): photoprism-admin, staff"}, oidcReceivedGroupsLog(hook))
	})
	t.Run("CustomClaim", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		origClaim := conf.Options().OIDCGroupClaim
		t.Cleanup(func() { conf.Options().OIDCGroupClaim = origClaim })
		conf.Options().OIDCGroupClaim = "roles"
		app := newOidcTestApp(conf)
		hook := captureOidcLog(t, logrus.DebugLevel)

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, []string{"oidc: received groups in claim roles (id token 0, userinfo 0, overage false): none"}, oidcReceivedGroupsLog(hook))
	})
	t.Run("InfoLevel", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCGroup = []string{"photoprism-admin"}
		app := newOidcTestApp(conf)
		hook := captureOidcLog(t, logrus.InfoLevel)

		r := oidcLogin(t, app, "oscar")

		assertOidcLoginRefused(t, r, i18n.ErrForbidden)
		assert.Empty(t, oidcReceivedGroupsLog(hook))
	})
}

// captureOidcLog replaces the package logger for the duration of a test, logging at the specified level.
func captureOidcLog(t *testing.T, level logrus.Level) *logtest.Hook {
	t.Helper()

	hook := captureLog(t)
	logger, ok := log.(*logrus.Logger)
	require.True(t, ok)
	logger.SetLevel(level)

	return hook
}

// oidcReceivedGroupsLog returns the received groups messages logged at any level.
func oidcReceivedGroupsLog(hook *logtest.Hook) []string {
	var messages []string

	for _, entry := range hook.AllEntries() {
		if strings.HasPrefix(entry.Message, "oidc: received groups") {
			messages = append(messages, entry.Message)
		}
	}

	return messages
}

func TestOIDCRedirect_Email(t *testing.T) {
	t.Run("Domain", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCDomain = "example.com"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.NotNil(t, findOidcTestUser("sub00000001"))
	})
	t.Run("DomainMismatch", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCDomain = "example.com"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "ola")

		assertOidcLoginRefused(t, r, i18n.ErrForbidden)
		assert.Nil(t, findOidcTestUser("sub00000005"))
	})
	t.Run("DomainUnverified", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCDomain = "example.com"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "otto")

		assertOidcLoginRefused(t, r, i18n.ErrVerifiedEmailRequired)
		assert.Nil(t, findOidcTestUser("sub00000004"))
	})
	t.Run("DomainNotASCII", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "kate")
		conf.Options().OIDCDomain = "example.com"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "kate")

		assertOidcLoginRefused(t, r, i18n.ErrVerifiedEmailRequired)
		assert.Nil(t, findOidcTestUser("sub00000013"))
	})
	t.Run("NotASCII", func(t *testing.T) {
		// A verified address with characters other than ASCII is not stored.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "kate")
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "kate")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000013")
		require.NotNil(t, user)
		assert.Equal(t, "kate", user.UserName)
		assert.Equal(t, "", user.UserEmail)
		assert.False(t, user.EmailVerified())
	})
	t.Run("NotASCIIExistingAccount", func(t *testing.T) {
		// An existing account keeps its stored email address.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "kate")
		app := newOidcTestApp(conf)

		m := entity.NewUser()
		m.UserName = "kate"
		m.UserEmail = "kate.smith@example.com"
		m.UserRole = "guest"
		m.AuthProvider = authn.ProviderOIDC.String()
		m.AuthIssuer = oidcTestIssuer
		m.AuthID = "sub00000013"
		m.CanLogin = true
		require.NoError(t, entity.Db().Create(m).Error)

		r := oidcLogin(t, app, "kate")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000013")
		require.NotNil(t, user)
		assert.Equal(t, m.UserUID, user.UserUID)
		assert.Equal(t, "kate.smith@example.com", user.UserEmail)
	})
	t.Run("Unverified", func(t *testing.T) {
		// Without a domain requirement the account is created, and an unverified email is not stored.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "otto")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000004")
		require.NotNil(t, user)
		assert.Equal(t, "", user.UserEmail)
		assert.False(t, user.EmailVerified())
	})
	t.Run("InUse", func(t *testing.T) {
		// An email another account also holds is stored and marked verified like any other.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		other := entity.NewUser()
		other.UserName = "zz-oidc-email"
		other.UserEmail = "oscar@example.com"
		other.SetProvider(authn.ProviderLocal)
		require.NoError(t, other.Create())
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", other.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", other.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(other).Error)
		})

		audit := captureAuditLog(t)
		r := oidcLogin(t, app, "oscar")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000003")
		require.NotNil(t, user)
		assert.Equal(t, "oscar@example.com", user.UserEmail)
		assert.True(t, user.EmailVerified())

		var reported bool

		for _, entry := range audit.AllEntries() {
			if strings.Contains(entry.Message, "email is also assigned to 1 other account") {
				reported = entry.Level == logrus.WarnLevel
			}
		}

		assert.True(t, reported, "registering an account with a shared email address is reported")
	})
	t.Run("UpdateInUse", func(t *testing.T) {
		// A verified address that changes on a later login is reported if another account also holds it.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "oscar")
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000003")
		require.NotNil(t, user)
		require.NoError(t, entity.UnscopedDb().Model(user).Update("UserEmail", "oscar-old@example.com").Error)

		other := entity.NewUser()
		other.UserName = "zz-oidc-email-update"
		other.UserEmail = "oscar@example.com"
		other.SetProvider(authn.ProviderLocal)
		require.NoError(t, other.Create())
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", other.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", other.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(other).Error)
		})

		system := captureSystemLog(t)
		r = oidcLogin(t, app, "oscar")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "oscar@example.com", findOidcTestUser("sub00000003").UserEmail)

		var reported bool

		for _, entry := range system.AllEntries() {
			if strings.HasSuffix(entry.Message, "› email is also assigned to 1 other account") {
				reported = true
			}
		}

		assert.True(t, reported, "an updated address another account holds is reported")
	})
}

func TestOIDCRedirect_Username(t *testing.T) {
	t.Run("Required", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "nobody")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Nil(t, findOidcTestUser("sub00000009"))
	})
	t.Run("LocalAccountName", func(t *testing.T) {
		// An identity is matched by its subject, never by name, so a login whose name belongs to a
		// local account registers a separate account with a numeric suffix.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)
		local := entity.FindUserByName("alice")
		require.NotNil(t, local)

		r := oidcLogin(t, app, "alice")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000008")
		require.NotNil(t, user)
		assert.NotEqual(t, local.UserUID, user.UserUID)
		assert.Regexp(t, `^alice[0-9]{6}$`, user.UserName)

		alice := entity.FindUserByName("alice")
		require.NotNil(t, alice)
		assert.Equal(t, local.AuthProvider, alice.AuthProvider)
		assert.Equal(t, local.AuthID, alice.AuthID)
	})
}

func TestOIDCRedirect_NotASCII(t *testing.T) {
	t.Run("EmailHandle", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "jose")
		app := newOidcTestApp(conf)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "jose")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000010")
		require.NotNil(t, user)
		assert.Equal(t, "jose", user.UserName)
		assert.Equal(t, "José García", user.DisplayName)
		assert.Equal(t, "jose@example.com", user.UserEmail)
		assert.True(t, oidcAuditContains(audit, "create user › username claim › username may only contain ASCII characters › skipped"))
	})
	t.Run("EmailHandleTaken", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "jose")
		app := newOidcTestApp(conf)

		holder := entity.NewUser()
		holder.UserName = "jose"
		holder.UserRole = "guest"
		require.NoError(t, holder.Create())
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", holder.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", holder.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", holder.UserUID).Error)
		})

		r := oidcLogin(t, app, "jose")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000010")
		require.NotNil(t, user)
		assert.Regexp(t, `^jose[0-9]{6}$`, user.UserName)
		assert.NotEqual(t, "jose", user.Handle())
	})
	t.Run("EmailHandleHeldDeleted", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "jose")
		app := newOidcTestApp(conf)

		holder := entity.NewUser()
		holder.UserName = "jose"
		holder.UserRole = "guest"
		require.NoError(t, holder.Create())
		require.NoError(t, holder.Delete())
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", holder.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", holder.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", holder.UserUID).Error)
		})

		r := oidcLogin(t, app, "jose")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000010")
		require.NotNil(t, user)
		assert.Regexp(t, `^jose[0-9]{6}$`, user.UserName)

		stored := entity.FindUser(entity.User{UserUID: holder.UserUID})
		require.NotNil(t, stored)
		assert.True(t, stored.IsDeleted())
		assert.Equal(t, "", stored.AuthID)
	})
	t.Run("NextClaim", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "josefa")
		app := newOidcTestApp(conf)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "josefa")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000011")
		require.NotNil(t, user)
		assert.Equal(t, "josefa.nunez", user.UserName)
		assert.True(t, oidcAuditContains(audit, "create user › username claim › username may only contain ASCII characters › skipped"))
	})
	t.Run("NoASCIIClaim", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "jesus")
		app := newOidcTestApp(conf)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "jesus")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Nil(t, findOidcTestUser("sub00000012"))
		assert.True(t, oidcAuditContains(audit, "create user › username claim › username may only contain ASCII characters › skipped"))
	})
	t.Run("RegistrationDisabled", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "jesus")
		conf.Options().OIDCRegister = false
		app := newOidcTestApp(conf)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "jesus")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Nil(t, findOidcTestUser("sub00000012"))
		assert.False(t, oidcAuditContains(audit, "username claim"))
	})
	t.Run("ExistingAccount", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "jesus")
		app := newOidcTestApp(conf)

		m := entity.NewUser()
		m.UserName = "jesús"
		m.UserRole = "guest"
		m.AuthProvider = authn.ProviderOIDC.String()
		m.AuthIssuer = oidcTestIssuer
		m.AuthID = "sub00000012"
		m.CanLogin = true
		require.NoError(t, entity.Db().Create(m).Error)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "jesus")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000012")
		require.NotNil(t, user)
		assert.Equal(t, m.UserUID, user.UserUID)
		assert.Equal(t, "jesús", user.UserName)
		assert.False(t, oidcAuditContains(audit, "username claim"))
	})
}

// TestOIDCRedirect_IDTokenUsername checks the username of accounts whose userinfo has no username claim, as
// with Microsoft Entra ID, while their ID token has one.
func TestOIDCRedirect_IDTokenUsername(t *testing.T) {
	t.Run("NewAccount", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "soren")
		app := newOidcTestApp(conf)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "soren")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000016")
		require.NotNil(t, user)
		assert.Equal(t, "soren.moller", user.UserName)
		assert.Equal(t, "Søren Møller", user.DisplayName)
		assert.False(t, oidcAuditContains(audit, "username claim"))
	})
	t.Run("ExistingAccount", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "soren")
		app := newOidcTestApp(conf)

		m := entity.NewUser()
		m.UserName = "smoller"
		m.UserRole = "guest"
		m.AuthProvider = authn.ProviderOIDC.String()
		m.AuthIssuer = oidcTestIssuer
		m.AuthID = "sub00000016"
		m.CanLogin = true
		require.NoError(t, entity.Db().Create(m).Error)

		// An account with the name the ID token suggests is not the one that matches.
		other := entity.NewUser()
		other.UserName = "soren.moller"
		other.UserRole = "guest"
		require.NoError(t, other.Create())
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", other.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", other.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", other.UserUID).Error)
		})

		r := oidcLogin(t, app, "soren")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000016")
		require.NotNil(t, user)
		assert.Equal(t, m.UserUID, user.UserUID)
		assert.Equal(t, "smoller", user.UserName)
		assert.Equal(t, 0, oidcSessionCount(t, other))
	})
	t.Run("NotASCII", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "sigrid")
		app := newOidcTestApp(conf)
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "sigrid")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Nil(t, findOidcTestUser("sub00000017"))
		assert.True(t, oidcAuditContains(audit, "create user › username claim › username may only contain ASCII characters › skipped"))
	})
	t.Run("EmailUsername", func(t *testing.T) {
		// With the email claim, an address only the ID token verifies is the username and the stored address.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "erik")
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "erik")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000019")
		require.NotNil(t, user)
		assert.Equal(t, "erik@example.com", user.UserName)
		assert.Equal(t, "erik@example.com", user.UserEmail)
	})
	t.Run("EmailUsernameHeld", func(t *testing.T) {
		// The address the username is made of must not belong to another account.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "erik")
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)
		holder := newOidcEmailHolder(t, "erik.holder", "erik@example.com")
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "erik")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Nil(t, findOidcTestUser("sub00000019"))
		assert.Equal(t, "erik@example.com", entity.FindUserByUID(holder.UserUID).UserEmail)
		assert.True(t, oidcAuditContains(audit, authn.ErrEmailAlreadyExists.Error()))
	})
	t.Run("EmailVerifiedOtherClaim", func(t *testing.T) {
		// Without a name claim, the handle of an address the ID token verifies is the username.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "nils")
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "nils")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000020")
		require.NotNil(t, user)
		assert.Equal(t, "nils", user.UserName)
		assert.Equal(t, "nils@example.com", user.UserEmail)
	})
	t.Run("EmailVerifiedEmailClaim", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "nils")
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "nils")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000020")
		require.NotNil(t, user)
		assert.Equal(t, "nils@example.com", user.UserName)
	})
	t.Run("ProfileFromIDToken", func(t *testing.T) {
		// An existing account gets the name and nickname that only the ID token has.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "tove")
		app := newOidcTestApp(conf)
		m := newOidcTestAccount(t, "tove", "sub00000021")

		r := oidcLogin(t, app, "tove")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000021")
		require.NotNil(t, user)
		assert.Equal(t, m.UserUID, user.UserUID)
		assert.Equal(t, "Tove Berg", user.DisplayName)
		assert.Equal(t, "Tovi", user.Details().NickName)
	})
	t.Run("EmailFromIDTokenExistingAccount", func(t *testing.T) {
		// An existing account stores the address that only the ID token verifies.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "erik")
		app := newOidcTestApp(conf)
		m := newOidcTestAccount(t, "erik", "sub00000019")

		r := oidcLogin(t, app, "erik")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000019")
		require.NotNil(t, user)
		assert.Equal(t, m.UserUID, user.UserUID)
		assert.Equal(t, "erik@example.com", user.UserEmail)
		assert.NotNil(t, user.VerifiedAt)
	})
	t.Run("ProfileFromUserInfo", func(t *testing.T) {
		// Values the userinfo has are kept when the ID token has others.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "ulla")
		app := newOidcTestApp(conf)
		newOidcTestAccount(t, "ulla", "sub00000022")

		r := oidcLogin(t, app, "ulla")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000022")
		require.NotNil(t, user)
		assert.Equal(t, "Ulla Lund", user.DisplayName)
		assert.Equal(t, "Ulli", user.Details().NickName)
	})
	t.Run("DomainVerifiedByIDToken", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "erik")
		conf.Options().OIDCDomain = "example.com"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "erik")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		require.NotNil(t, findOidcTestUser("sub00000019"))
	})
	t.Run("DomainOtherAddress", func(t *testing.T) {
		// The ID token's verification of another address does not count.
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "vera")
		conf.Options().OIDCDomain = "example.com"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "vera")

		assertOidcLoginRefused(t, r, i18n.ErrVerifiedEmailRequired)
		assert.Nil(t, findOidcTestUser("sub00000023"))
	})
	t.Run("DomainNotBoolean", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "wanda")
		conf.Options().OIDCDomain = "example.com"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "wanda")

		assertOidcLoginRefused(t, r, i18n.ErrVerifiedEmailRequired)
		assert.Nil(t, findOidcTestUser("sub00000024"))
	})
	t.Run("Reserved", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		skipUnlessOidcHint(t, "ingrid")
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "ingrid")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000018")
		require.NotNil(t, user)
		assert.Regexp(t, `^cs5gfen1bgxz7s9i[0-9]{6}$`, user.UserName)
	})
}

func TestAuditOidcSkippedClaim(t *testing.T) {
	t.Run("Skipped", func(t *testing.T) {
		audit := captureAuditLog(t)
		auditOidcSkippedClaim("192.0.2.1", true)
		require.NotNil(t, audit.LastEntry())
		assert.Equal(t, logrus.WarnLevel, audit.LastEntry().Level)
		assert.Contains(t, audit.LastEntry().Message, "192.0.2.1 › create session › oidc › create user › username claim › username may only contain ASCII characters › skipped")
	})
	t.Run("NotSkipped", func(t *testing.T) {
		audit := captureAuditLog(t)
		auditOidcSkippedClaim("192.0.2.1", false)
		assert.Nil(t, audit.LastEntry())
	})
}

func TestOIDCRedirect_Unavailable(t *testing.T) {
	t.Run("CdnRequest", func(t *testing.T) {
		conf := useOidcOptions(t, oidcUnreachableUri)
		app := newOidcTestApp(conf)

		for _, uri := range []string{"/api/v1/oidc/login", "/api/v1/oidc/redirect?state=s1&code=c1"} {
			req := httptest.NewRequest(http.MethodGet, uri, nil)
			req.Header.Set(header.CdnHost, "cdn.example.com")
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			assert.Equal(t, http.StatusNotFound, w.Code, uri)
		}
	})
	t.Run("ProviderUnreachable", func(t *testing.T) {
		conf := useOidcOptions(t, oidcUnreachableUri)
		require.True(t, conf.OIDCEnabled())
		app := newOidcTestApp(conf)

		login := PerformRequest(app, http.MethodGet, "/api/v1/oidc/login")

		assert.Equal(t, http.StatusInternalServerError, login.Code)
		assert.Contains(t, login.Body.String(), i18n.Error(i18n.ErrConnectionFailed).Error())
		assert.Empty(t, login.Header().Get("Location"))

		redirect := PerformRequest(app, http.MethodGet, "/api/v1/oidc/redirect?state=s1&code=c1")

		assertOidcLoginRefused(t, redirect, i18n.ErrInvalidCredentials)
	})
	t.Run("TooManyRequests", func(t *testing.T) {
		// Requests that do not complete a login consume the client's budget, and the next one is refused.
		conf := useOidcOptions(t, oidcUnreachableUri)
		app := newOidcTestApp(conf)

		origLogin := limiter.Login
		t.Cleanup(func() { limiter.Login = origLogin })

		cases := []struct {
			uri    string
			status int
		}{
			{"/api/v1/oidc/login", http.StatusInternalServerError},
			{"/api/v1/oidc/redirect", http.StatusTemporaryRedirect},
		}

		for _, c := range cases {
			limiter.Login = limiter.NewLimit(rate.Every(24*time.Hour), 3)

			for i := 0; i < 3; i++ {
				assert.Equal(t, c.status, PerformRequest(app, http.MethodGet, c.uri).Code, c.uri)
			}

			r := PerformRequest(app, http.MethodGet, c.uri)
			assert.Equal(t, http.StatusTooManyRequests, r.Code, c.uri)
			assert.Contains(t, r.Body.String(), i18n.Error(i18n.ErrTooManyRequests).Error())
		}
	})
}

func TestOIDCRedirect_Session(t *testing.T) {
	t.Run("DefaultRoleNotFederated", func(t *testing.T) {
		// A default role that federation cannot grant never yields a session.
		conf := useOidcTestConfig(t)
		conf.Options().OIDCRole = "visitor"
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)

		if user := findOidcTestUser("sub00000001"); user != nil {
			assert.NotEqual(t, "visitor", user.UserRole)
			assert.Equal(t, 0, oidcSessionCount(t, user))
		}
	})
	t.Run("NoGroupsStored", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		require.False(t, conf.Portal())
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		sess := oidcTestSession(t, "sub00000002")
		assert.Empty(t, sess.GetData().Groups)
	})
	t.Run("PortalGroupsStored", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		origEdition, origRole := conf.Options().Edition, conf.Options().NodeRole
		t.Cleanup(func() { conf.Options().Edition, conf.Options().NodeRole = origEdition, origRole })
		conf.Options().Edition = config.Portal
		require.True(t, conf.Portal())
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "olivia")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		sess := oidcTestSession(t, "sub00000002")
		assert.ElementsMatch(t, []string{"photoprism-admin", "staff"}, sess.GetData().Groups)
	})
}

// oidcTestSession returns the only session of the account a dummy-oidc login created for the subject.
func oidcTestSession(t *testing.T, subject string) *entity.Session {
	t.Helper()

	user := findOidcTestUser(subject)
	require.NotNil(t, user)

	var sessions entity.Sessions
	require.NoError(t, entity.UnscopedDb().Where("user_uid = ?", user.UserUID).Find(&sessions).Error)
	require.Len(t, sessions, 1)

	return &sessions[0]
}

// newOidcEmailHolder stores a local account with the given name and email address, and removes it after the test.
func newOidcEmailHolder(t *testing.T, name, email string) *entity.User {
	t.Helper()

	m := entity.NewUser()
	m.UserName = name
	m.UserEmail = email
	m.SetProvider(authn.ProviderLocal)
	require.NoError(t, m.Create())
	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID).Error)
		assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID).Error)
		assert.NoError(t, entity.UnscopedDb().Delete(m).Error)
	})

	return m
}

func TestOidcEmailUsername(t *testing.T) {
	t.Run("FromEmail", func(t *testing.T) {
		fromEmail, valid := oidcEmailUsername(authn.OidcClaimEmail, "jane@example.com", "jane@example.com")
		assert.True(t, fromEmail)
		assert.True(t, valid)
	})
	t.Run("NotUsableAsName", func(t *testing.T) {
		for _, email := range []string{"jo~e@example.com", "jane+tag@example.com", "o'brien@example.com"} {
			fromEmail, valid := oidcEmailUsername(authn.OidcClaimEmail, email, email)
			assert.True(t, fromEmail, email)
			assert.False(t, valid, email)
		}
	})
	t.Run("OtherClaim", func(t *testing.T) {
		fromEmail, _ := oidcEmailUsername(authn.OidcClaimPreferredUsername, "jane@example.com", "jane@example.com")
		assert.False(t, fromEmail)
	})
	t.Run("FallbackName", func(t *testing.T) {
		fromEmail, _ := oidcEmailUsername(authn.OidcClaimEmail, "jane", "")
		assert.False(t, fromEmail)
		fromEmail, _ = oidcEmailUsername(authn.OidcClaimEmail, "jane", "jane@example.com")
		assert.False(t, fromEmail)
	})
}

func TestOIDCRedirect_EmailUsername(t *testing.T) {
	t.Run("Register", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)

		r := oidcLogin(t, app, "oscar")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000003")
		require.NotNil(t, user)
		assert.Equal(t, "oscar@example.com", user.UserName)
	})
	t.Run("UsernameTaken", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)
		newOidcEmailHolder(t, "oscar@example.com", "")
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "oscar")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Nil(t, findOidcTestUser("sub00000003"))
		assert.True(t, oidcAuditContains(audit, "login as 'oscar@example.com' › oidc › username already exists"))
	})
	t.Run("EmailInUse", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)
		newOidcEmailHolder(t, "zz-oidc-email-holder", "Oscar@Example.com")
		audit := captureAuditLog(t)

		r := oidcLogin(t, app, "oscar")

		assertOidcLoginRefused(t, r, i18n.ErrInvalidCredentials)
		assert.Nil(t, findOidcTestUser("sub00000003"))
		assert.True(t, oidcAuditContains(audit, "login as 'oscar@example.com' › oidc › email already exists"))
	})
	t.Run("EmailHeldByDeletedAccount", func(t *testing.T) {
		conf := useOidcTestConfig(t)
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)
		holder := newOidcEmailHolder(t, "zz-oidc-email-deleted", "oscar@example.com")
		require.NoError(t, holder.Delete())

		r := oidcLogin(t, app, "oscar")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.NotNil(t, findOidcTestUser("sub00000003"))
	})
	t.Run("UnverifiedEmail", func(t *testing.T) {
		// The username falls back to another claim, so the address does not need to be unique.
		conf := useOidcTestConfig(t)
		conf.Options().OIDCUsername = authn.OidcClaimEmail
		app := newOidcTestApp(conf)
		newOidcEmailHolder(t, "zz-oidc-email-otto", "otto@example.com")

		r := oidcLogin(t, app, "otto")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000004")
		require.NotNil(t, user)
		assert.Equal(t, "otto", user.UserName)
	})
	t.Run("DefaultClaimSuffix", func(t *testing.T) {
		// Other username claims keep resolving a conflict with a numeric suffix.
		conf := useOidcTestConfig(t)
		app := newOidcTestApp(conf)
		newOidcEmailHolder(t, "oscar", "oscar@example.com")

		r := oidcLogin(t, app, "oscar")

		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		user := findOidcTestUser("sub00000003")
		require.NotNil(t, user)
		assert.Regexp(t, `^oscar[0-9]{6}$`, user.UserName)
	})
}

// oidcLogContains reports whether a captured log entry of the given level contains text.
func oidcLogContains(hook *logtest.Hook, level logrus.Level, text string) bool {
	for _, entry := range hook.AllEntries() {
		if entry.Level == level && strings.Contains(entry.Message, text) {
			return true
		}
	}

	return false
}

// oidcAuditContains reports whether an audit warning contains the specified text.
func oidcAuditContains(hook *logtest.Hook, text string) bool {
	for _, entry := range hook.AllEntries() {
		if entry.Level == logrus.WarnLevel && strings.Contains(entry.Message, text) {
			return true
		}
	}

	return false
}

func TestOidcUsernameAvailable(t *testing.T) {
	assert.True(t, oidcUsernameAvailable("oidc-available-name"))
	assert.False(t, oidcUsernameAvailable("alice"))
	assert.True(t, oidcUsernameAvailable("visitor"))
	assert.False(t, oidcUsernameAvailable(rnd.GenerateUID('c')))
}

func TestOidcSuffixedUsername(t *testing.T) {
	assert.Regexp(t, `^jose[0-9]{6}$`, oidcSuffixedUsername("jose"))

	long := strings.Repeat("a", txt.ClipUsername)
	name := oidcSuffixedUsername(long)
	assert.Len(t, name, txt.ClipUsername)
	assert.Regexp(t, `^a{58}[0-9]{6}$`, name)
}

func TestOIDCRedirect_SessionCookie(t *testing.T) {
	conf := useOidcTestConfig(t)
	setTestSessionCookie(t, conf, true)
	app := newOidcTestApp(conf)

	r := oidcLogin(t, app, "")
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	_, id := requireSessionCookie(t, r)
	sess, err := entity.FindSession(id)
	require.NoError(t, err)
	assert.Equal(t, findOidcTestUser("sub00000001").UserUID, sess.UserUID)
}

// auditEntryAt reports whether the audit log has an entry at the level that contains text.
func auditEntryAt(hook *logtest.Hook, level logrus.Level, text string) bool {
	for _, entry := range hook.AllEntries() {
		if entry.Level == level && strings.Contains(entry.Message, text) {
			return true
		}
	}

	return false
}

// useOidcAvatarResult makes setting an OIDC avatar return err and records the URLs it was called with.
func useOidcAvatarResult(t *testing.T, err error) *[]string {
	t.Helper()
	var urls []string
	orig := oidcSetUserImageURL
	oidcSetUserImageURL = func(_ *entity.User, imageUrl, _, _ string) error {
		urls = append(urls, imageUrl)
		return err
	}
	t.Cleanup(func() { oidcSetUserImageURL = orig })
	return &urls
}

// TestSetOidcAvatar verifies that an image above the resolution limit is skipped at debug level and other
// failures are audited as warnings.
func TestSetOidcAvatar(t *testing.T) {
	user := entity.NewUser()
	t.Run("Success", func(t *testing.T) {
		audit := captureAuditLog(t)
		urls := useOidcAvatarResult(t, nil)
		setOidcAvatar("1.2.3.4", "oscar", user, "https://example.com/oscar.jpg", t.TempDir())
		assert.Equal(t, []string{"https://example.com/oscar.jpg"}, *urls)
		assert.Empty(t, audit.AllEntries())
	})
	t.Run("TooLarge", func(t *testing.T) {
		audit := captureAuditLog(t)
		useOidcAvatarResult(t, fmt.Errorf("failed to set avatar image (%w)", fmt.Errorf("%w (576 MP)", fs.ErrImageTooLarge)))
		setOidcAvatar("1.2.3.4", "oscar", user, "https://example.com/oscar.jpg", t.TempDir())
		assert.True(t, auditEntryAt(audit, logrus.DebugLevel, "avatar image skipped"))
		assert.False(t, auditEntryAt(audit, logrus.WarnLevel, "avatar"))
	})
	t.Run("Failed", func(t *testing.T) {
		audit := captureAuditLog(t)
		useOidcAvatarResult(t, errors.New("failed to download avatar image"))
		setOidcAvatar("1.2.3.4", "oscar", user, "https://example.com/oscar.jpg", t.TempDir())
		assert.True(t, auditEntryAt(audit, logrus.WarnLevel, "failed to set avatar image"))
	})
}

// TestOIDCRedirect_QueryOnly checks that the redirect endpoint reads its parameters from the URL query only.
func TestOIDCRedirect_QueryOnly(t *testing.T) {
	conf := useOidcTestConfig(t)
	app := newOidcTestApp(conf)
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)

	login := PerformRequest(app, http.MethodGet, "/api/v1/oidc/login")
	require.Equal(t, http.StatusFound, login.Code)
	authUrl, err := url.Parse(login.Header().Get("Location"))
	require.NoError(t, err)
	state := authUrl.Query().Get("state")
	require.NotEmpty(t, state)

	req := newMultipartSearchRequest(t, http.MethodGet, "/api/v1/oidc/redirect?"+url.Values{"state": {state}, "code": {"invalid"}}.Encode())
	for _, c := range login.Result().Cookies() {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, 0, countTempFiles(t, tempDir))
}
