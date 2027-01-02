package api

import (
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
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// setFeatures replaces the global feature switches for the duration of a test.
func setFeatures(t *testing.T, update func(f *customize.FeatureSettings)) {
	t.Helper()

	settings := get.Config().Settings()
	orig := settings.Features

	t.Cleanup(func() { settings.Features = orig })

	update(&settings.Features)
}

func TestFeatureSwitch_Disabled(t *testing.T) {
	sess := entity.SessionFixtures.Pointer("alice")

	newContext := func() (*gin.Context, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/archive", nil)
		return c, w
	}

	t.Run("Enabled", func(t *testing.T) {
		c, w := newContext()
		assert.False(t, featureArchive.Disabled(c, sess))
		assert.False(t, c.IsAborted())
		assert.Equal(t, http.StatusOK, w.Code)
	})
	t.Run("Disabled", func(t *testing.T) {
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false })
		c, w := newContext()
		assert.True(t, featureArchive.Disabled(c, sess))
		assert.True(t, c.IsAborted())
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Contains(t, w.Body.String(), i18n.Msg(i18n.ErrFeatureDisabled))
	})
	t.Run("OtherSwitchOff", func(t *testing.T) {
		setFeatures(t, func(f *customize.FeatureSettings) { f.Delete = false })
		c, _ := newContext()
		assert.False(t, featureArchive.Disabled(c, sess))
		assert.True(t, featureDelete.Disabled(c, sess))
	})
	t.Run("BatchEditRequiresEdit", func(t *testing.T) {
		setFeatures(t, func(f *customize.FeatureSettings) { f.BatchEdit = true; f.Edit = false })
		c, _ := newContext()
		assert.True(t, featureBatchEdit.Disabled(c, sess))
	})
}

func TestFeatureSwitch_Enabled(t *testing.T) {
	all := customize.NewDefaultSettings().Features
	all.Delete, all.Archive, all.Share, all.Edit, all.BatchEdit = true, true, true, true, true

	t.Run("ReadsOwnSwitch", func(t *testing.T) {
		cases := []struct {
			feature featureSwitch
			disable func(f *customize.FeatureSettings)
		}{
			{featureDelete, func(f *customize.FeatureSettings) { f.Delete = false }},
			{featureArchive, func(f *customize.FeatureSettings) { f.Archive = false }},
			{featureShare, func(f *customize.FeatureSettings) { f.Share = false }},
			{featureEdit, func(f *customize.FeatureSettings) { f.Edit = false }},
			{featureBatchEdit, func(f *customize.FeatureSettings) { f.BatchEdit = false }},
		}

		for _, tc := range cases {
			f := all
			assert.True(t, tc.feature.enabled(f), tc.feature.name)
			tc.disable(&f)
			assert.False(t, tc.feature.enabled(f), tc.feature.name)
		}
	})
	t.Run("GlobalSettings", func(t *testing.T) {
		setFeatures(t, func(f *customize.FeatureSettings) { f.Share = true })
		assert.True(t, featureShare.Enabled())
		setFeatures(t, func(f *customize.FeatureSettings) { f.Share = false })
		assert.False(t, featureShare.Enabled())
	})
}

func TestFeatureGateConflicts(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.Empty(t, FeatureGateConflicts(acl.Rules, acl.UserRoles))
	})
	t.Run("Conflict", func(t *testing.T) {
		// Grants changing files but not pictures, from which the web UI derives the Delete and Edit features.
		rules := acl.ACL{
			acl.ResourceFiles:  acl.Roles{acl.RoleAdmin: acl.GrantFullAccess},
			acl.ResourcePhotos: acl.Roles{acl.RoleAdmin: acl.GrantViewAll},
		}

		assert.Equal(t, []string{
			"admin: DELETE /photos/:uid/files/:file_uid",
			"admin: PUT /photos/:uid/files/:file_uid/orientation",
		}, FeatureGateConflicts(rules, acl.RoleStrings{"admin": acl.RoleAdmin}))
	})
	t.Run("AllPermissionsRequired", func(t *testing.T) {
		// Grants sharing albums but nothing on shares, so the link endpoints are not authorized.
		rules := acl.ACL{
			acl.ResourceAlbums: acl.Roles{acl.RoleAdmin: acl.GrantFullAccess},
		}

		assert.Empty(t, FeatureGateConflicts(rules, acl.RoleStrings{"admin": acl.RoleAdmin}))
	})
	t.Run("NoRoles", func(t *testing.T) {
		assert.Empty(t, FeatureGateConflicts(acl.Rules, acl.RoleStrings{}))
	})
}

func TestFeatureGates(t *testing.T) {
	// Each gated endpoint with its handler, a request path and the error it returns while the switch is off.
	endpoints := map[string]struct {
		register func(router *gin.RouterGroup)
		path     string
		err      i18n.Message
	}{
		"DELETE /photos/:uid/files/:file_uid":          {DeleteFile, "/api/v1/photos/ps6sg6be2lvl0yh7/files/fs6sg6bw45bnlqdw", i18n.ErrFeatureDisabled},
		"PUT /photos/:uid/files/:file_uid/orientation": {ChangeFileOrientation, "/api/v1/photos/ps6sg6be2lvl0yh7/files/fs6sg6bw45bnlqdw/orientation", i18n.ErrReadOnly},
		"POST /batch/photos/delete":                    {BatchPhotosDelete, "/api/v1/batch/photos/delete", i18n.ErrFeatureDisabled},
		"POST /batch/photos/archive":                   {BatchPhotosArchive, "/api/v1/batch/photos/archive", i18n.ErrFeatureDisabled},
		"POST /batch/photos/restore":                   {BatchPhotosRestore, "/api/v1/batch/photos/restore", i18n.ErrFeatureDisabled},
		"POST /albums/:uid/shares":                     {CreateAlbumShare, "/api/v1/albums/as6sg6bxpogaaba7/shares", i18n.ErrFeatureDisabled},
		"DELETE /albums/:uid/shares/:useruid":          {DeleteAlbumShare, "/api/v1/albums/as6sg6bxpogaaba7/shares/uqxetse3cy5eo9z2", i18n.ErrFeatureDisabled},
		"POST /albums/:uid/invites":                    {CreateAlbumInvite, "/api/v1/albums/as6sg6bxpogaaba7/invites", i18n.ErrFeatureDisabled},
		"DELETE /albums/:uid/invites/:token":           {DeleteAlbumInvite, "/api/v1/albums/as6sg6bxpogaaba7/invites/0123456789abcdef0123456789abcdef", i18n.ErrFeatureDisabled},
		"POST /albums/:uid/links":                      {CreateAlbumLink, "/api/v1/albums/as6sg6bxpogaaba7/links", i18n.ErrFeatureDisabled},
		"PUT /albums/:uid/links/:link":                 {UpdateAlbumLink, "/api/v1/albums/as6sg6bxpogaaba7/links/ss6sg6bxpogaaba9", i18n.ErrFeatureDisabled},
		"POST /services/:id/upload":                    {UploadToService, "/api/v1/services/1000000/upload", i18n.ErrFeatureDisabled},
		"PUT /photos/:uid":                             {UpdatePhoto, "/api/v1/photos/ps6sg6be2lvl0y13", i18n.ErrFeatureDisabled},
		"POST /batch/photos/edit":                      {BatchPhotosEdit, "/api/v1/batch/photos/edit", i18n.ErrFeatureDisabled},
	}

	// disable turns off the switch a gate reads.
	disable := map[string]func(f *customize.FeatureSettings){
		featureDelete.name:    func(f *customize.FeatureSettings) { f.Delete = false },
		featureArchive.name:   func(f *customize.FeatureSettings) { f.Archive = false },
		featureShare.name:     func(f *customize.FeatureSettings) { f.Share = false },
		featureEdit.name:      func(f *customize.FeatureSettings) { f.Edit = false },
		featureBatchEdit.name: func(f *customize.FeatureSettings) { f.BatchEdit = false },
	}

	assert.Len(t, endpoints, len(featureGates))

	for _, gate := range featureGates {
		t.Run(gate.endpoint, func(t *testing.T) {
			endpoint, found := endpoints[gate.endpoint]
			require.True(t, found, "no request for %s", gate.endpoint)
			require.NotNil(t, disable[gate.feature.name], "no switch for %s", gate.feature.name)

			method, _, _ := strings.Cut(gate.endpoint, " ")
			app, router, conf := NewApiTest()
			endpoint.register(router)
			setFeatures(t, disable[gate.feature.name])

			// The switch is checked before the request body is read.
			r := PerformRequestWithBody(app, method, endpoint.path, "{")
			assert.Equal(t, http.StatusForbidden, r.Code)
			assert.Equal(t, i18n.Msg(endpoint.err), gjson.Get(r.Body.String(), "error").String())

			// Authentication is checked before the switch.
			conf.SetAuthMode(config.AuthModePasswd)
			t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
			r = PerformRequestWithBody(app, method, endpoint.path, "{")
			assert.Equal(t, http.StatusUnauthorized, r.Code)
		})
	}
}
