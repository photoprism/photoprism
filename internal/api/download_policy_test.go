package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
)

// setDownloadSettings sets the download and export settings for the test and restores them afterwards.
func setDownloadSettings(t *testing.T, download, disabled, export bool) {
	t.Helper()

	s := get.Config().Settings()
	prevDownload, prevDisabled, prevExport := s.Features.Download, s.Download.Disabled, s.Features.Export
	t.Cleanup(func() {
		s.Features.Download, s.Download.Disabled, s.Features.Export = prevDownload, prevDisabled, prevExport
	})

	s.Features.Download, s.Download.Disabled, s.Features.Export = download, disabled, export
}

// fixtureSession returns a copy of the session fixture with the specified name.
func fixtureSession(t *testing.T, name string) *entity.Session {
	t.Helper()

	s := entity.SessionFixtures.Get(name)
	require.NotEmpty(t, s.ID, name)

	return &s
}

func TestExportEligible(t *testing.T) {
	t.Run("FullAccess", func(t *testing.T) {
		setDownloadSettings(t, true, false, true)
		assert.True(t, exportEligible(fixtureSession(t, "alice")))
		assert.True(t, exportEligible(fixtureSession(t, "alice_app_password_full_access")))
	})
	t.Run("ExportDisabled", func(t *testing.T) {
		setDownloadSettings(t, true, false, false)
		assert.False(t, exportEligible(fixtureSession(t, "alice")))
	})
	t.Run("ScopeWithoutPhotos", func(t *testing.T) {
		setDownloadSettings(t, true, false, true)
		assert.False(t, exportEligible(fixtureSession(t, "alice_app_password_shares")))
	})
	t.Run("ReadScope", func(t *testing.T) {
		// A scope that does not name photos does not show Export in the client config.
		setDownloadSettings(t, true, false, true)
		sess := fixtureSession(t, "alice")
		sess.AuthScope = "read"
		assert.False(t, exportEligible(sess))
		sess.AuthScope = "photos read"
		assert.True(t, exportEligible(sess))
	})
	t.Run("Visitor", func(t *testing.T) {
		setDownloadSettings(t, true, false, true)
		assert.False(t, exportEligible(fixtureSession(t, "visitor")))
	})
	t.Run("NoSession", func(t *testing.T) {
		setDownloadSettings(t, true, false, true)
		assert.False(t, exportEligible(nil))
	})
}

func TestDownloadRefused(t *testing.T) {
	conf := get.Config()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	t.Run("DownloadsEnabled", func(t *testing.T) {
		setDownloadSettings(t, true, false, false)
		assert.False(t, downloadRefused(downloadCtx(""), nil))
		assert.False(t, downloadRefused(downloadCtx(""), fixtureSession(t, "visitor")))
	})
	t.Run("FeatureDisabled", func(t *testing.T) {
		setDownloadSettings(t, false, false, true)
		assert.True(t, downloadRefused(downloadCtx(""), nil))
		assert.True(t, downloadRefused(downloadCtx(""), fixtureSession(t, "visitor")))
		assert.False(t, downloadRefused(downloadCtx(""), fixtureSession(t, "alice")))
	})
	t.Run("DownloadDisabled", func(t *testing.T) {
		setDownloadSettings(t, true, true, true)
		assert.True(t, downloadRefused(downloadCtx(""), fixtureSession(t, "visitor")))
		assert.False(t, downloadRefused(downloadCtx(""), fixtureSession(t, "alice")))
	})
	t.Run("ExportDisabled", func(t *testing.T) {
		setDownloadSettings(t, false, false, false)
		assert.True(t, downloadRefused(downloadCtx(""), fixtureSession(t, "alice")))
	})
	t.Run("HeaderAuthorized", func(t *testing.T) {
		setDownloadSettings(t, false, false, false)
		c := downloadCtx("")
		c.Set(downloadHeaderAuthKey, true)
		assert.False(t, downloadRefused(c, nil))
	})
	t.Run("PublicMode", func(t *testing.T) {
		setDownloadSettings(t, false, false, false)
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePublic)
		assert.False(t, downloadRefused(downloadCtx(""), nil))
	})
}

func TestDownloadRoleDenied(t *testing.T) {
	testentity.CleanupTestSaveSessions(t, "visitor")
	// A role that may view but not download pictures, which no edition defines, is refused.
	rules := acl.Rules
	t.Cleanup(func() { acl.Rules = rules })

	viewOnly := acl.Grant{acl.AccessShared: true, acl.ActionView: true, acl.ActionSearch: true}

	// useViewOnlyRules replaces the ACL with a copy in which visitors may view but not download pictures.
	useViewOnlyRules := func(t *testing.T) {
		m := make(acl.ACL, len(rules))
		for resource, roles := range rules {
			m[resource] = roles
		}
		for _, resource := range []acl.Resource{acl.ResourcePhotos, acl.ResourceFiles} {
			roles := make(acl.Roles, len(rules[resource]))
			for role, grant := range rules[resource] {
				roles[role] = grant
			}
			roles[acl.RoleVisitor] = viewOnly
			m[resource] = roles
		}
		acl.Rules = m
		t.Cleanup(func() { acl.Rules = rules })
	}

	visitor := fixtureSession(t, "visitor").SetUser(&entity.Visitor)
	resources := acl.Resources{acl.ResourceFiles, acl.ResourcePhotos}

	t.Run("Default", func(t *testing.T) {
		assert.False(t, downloadRoleDenied(downloadCtx(""), visitor, resources))
		assert.False(t, downloadRoleDenied(downloadCtx(""), fixtureSession(t, "alice"), resources))
	})
	t.Run("ViewOnly", func(t *testing.T) {
		useViewOnlyRules(t)
		assert.True(t, downloadRoleDenied(downloadCtx(""), visitor, resources))
		assert.False(t, downloadRoleDenied(downloadCtx(""), fixtureSession(t, "alice"), resources))

		c := downloadCtx("")
		c.Set(downloadHeaderAuthKey, true)
		assert.False(t, downloadRoleDenied(c, visitor, resources))
	})
	t.Run("ViewOnlyEndpoints", func(t *testing.T) {
		useViewOnlyRules(t)

		for _, e := range downloadEndpoints() {
			app, router, conf := NewApiTest()
			testconfig.CleanupTestResetOptionAuthMode(t, conf)
			conf.SetAuthMode(config.AuthModePasswd)
			e.register(router)
			r := PerformRequest(app, http.MethodGet, e.path+"?t="+tokens.SignDownload(visitor.ID))
			conf.SetAuthMode(config.AuthModePublic)
			assert.Equal(t, http.StatusForbidden, r.Code, e.name)
		}
	})
}

// TestDownloadSettings checks that the download settings apply to single-file downloads, except for sessions
// that may export pictures.
func TestDownloadSettings(t *testing.T) {
	testentity.CleanupTestSaveSessions(t, "alice_app_password_full_access", "visitor")
	testentity.CleanupTestSaveFiles(t, "Video.mp4")
	app, router, conf := NewApiTest()
	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options; conf.Propagate() })
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().OriginalsPath = t.TempDir()
	conf.Propagate()
	GetPhotoDownload(router)
	GetDownload(router)
	GetVideo(router)

	const uid = "ps6sg6be2lvl0y13"
	file, err := query.FileByPhotoUID(uid)
	require.NoError(t, err)
	CreateTestOriginal(t, file)

	token := tokens.SignDownload(fixtureSession(t, "alice_app_password_full_access").ID)
	paths := []string{"/api/v1/photos/" + uid + "/dl?t=" + token, "/api/v1/dl/" + file.FileHash + "?t=" + token}

	t.Run("DownloadsEnabled", func(t *testing.T) {
		setDownloadSettings(t, true, false, false)
		for _, p := range paths {
			assert.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, p).Code, p)
		}
	})
	t.Run("DownloadsDisabledExportEnabled", func(t *testing.T) {
		setDownloadSettings(t, false, false, true)
		for _, p := range paths {
			assert.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, p).Code, p)
		}
	})
	t.Run("DownloadsDisabled", func(t *testing.T) {
		setDownloadSettings(t, false, false, false)
		for _, p := range paths {
			r := PerformRequest(app, http.MethodGet, p)
			assert.Equal(t, http.StatusForbidden, r.Code, p)
			assert.Equal(t, brokenIconSvg, r.Body.Bytes(), p)
		}

		// An unknown hash gets the same answer as a known one.
		r := PerformRequest(app, http.MethodGet, "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818?t="+token)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("Visitor", func(t *testing.T) {
		// A link visitor gets the same answer for a shared, a not shared, and an unknown file.
		shared, sharedErr := query.FileByPhotoUID("ps6sg6be2lvl0yh7")
		require.NoError(t, sharedErr)
		CreateTestOriginal(t, shared)
		visitorToken := tokens.SignDownload(fixtureSession(t, "visitor").ID)
		sharedPath := "/api/v1/dl/" + shared.FileHash + "?t=" + visitorToken

		setDownloadSettings(t, true, false, true)
		require.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, sharedPath).Code)

		setDownloadSettings(t, false, false, true)
		for _, p := range []string{sharedPath, "/api/v1/dl/" + file.FileHash + "?t=" + visitorToken, "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818?t=" + visitorToken} {
			r := PerformRequest(app, http.MethodGet, p)
			assert.Equal(t, http.StatusForbidden, r.Code, p)
			assert.Equal(t, brokenIconSvg, r.Body.Bytes(), p)
		}
	})
	t.Run("DownloadDisabledSetting", func(t *testing.T) {
		setDownloadSettings(t, true, true, false)
		for _, p := range paths {
			assert.Equal(t, http.StatusForbidden, PerformRequest(app, http.MethodGet, p).Code, p)
		}
	})
	t.Run("VideoAttachment", func(t *testing.T) {
		videoPath := "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd831/" + conf.PreviewToken() + "/mp4"

		setDownloadSettings(t, false, false, true)
		assert.Equal(t, http.StatusForbidden, PerformRequest(app, http.MethodGet, videoPath+"?download=1").Code)
		assert.NotEqual(t, http.StatusForbidden, PerformRequest(app, http.MethodGet, videoPath).Code)

		// The settings are checked before the file is looked up.
		unknownPath := "/api/v1/videos/0000000000000000000000000000000000000000/" + conf.PreviewToken() + "/mp4?download=1"
		assert.Equal(t, http.StatusForbidden, PerformRequest(app, http.MethodGet, unknownPath).Code)

		setDownloadSettings(t, true, false, true)
		assert.NotEqual(t, http.StatusForbidden, PerformRequest(app, http.MethodGet, videoPath+"?download=1").Code)

		// A signed preview token names its session, which may export pictures with the client role.
		client := newUpdateTestClientSession(t, acl.RoleClient, nil, "*")
		require.True(t, client.SignedPreview())
		signedPath := "/api/v1/videos/acad9168fa6acc5c5c2965ddf6ec465ca42fd831/" + tokens.PreviewToken(client.ID, client.ExpiresAt()) + "/mp4?download=1"

		setDownloadSettings(t, false, false, true)
		assert.NotEqual(t, http.StatusForbidden, PerformRequest(app, http.MethodGet, signedPath).Code)

		setDownloadSettings(t, false, false, false)
		assert.Equal(t, http.StatusForbidden, PerformRequest(app, http.MethodGet, signedPath).Code)
	})
}

// TestExportEligible_ClientConfig checks that the download endpoints and the client config decide Export alike.
// A client bound to an account is left out: its client config follows the account role alone.
func TestExportEligible_ClientConfig(t *testing.T) {
	// Public mode is exempt from the download settings and returns the global settings to every session.
	conf := get.Config()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	setDownloadSettings(t, false, false, true)

	check := func(t *testing.T, sess *entity.Session) {
		t.Helper()
		assert.Equal(t, conf.SessionSettings(sess).Features.Export, exportEligible(sess), "scope %q", sess.AuthScope)
	}

	t.Run("Accounts", func(t *testing.T) {
		for _, name := range []string{"alice", "bob", "visitor"} {
			check(t, fixtureSession(t, name))
		}
	})
	t.Run("ClientsWithoutAccount", func(t *testing.T) {
		for _, scope := range []string{"*", "photos", "photos read", "files", "read", "* photos:false", "webdav"} {
			sess := entity.NewClientSession("Export Rule Test", 3600, scope, authn.GrantClientCredentials, nil)
			check(t, sess)
		}
	})
	t.Run("ExportDisabled", func(t *testing.T) {
		setDownloadSettings(t, false, false, false)
		check(t, fixtureSession(t, "alice"))
	})
}
