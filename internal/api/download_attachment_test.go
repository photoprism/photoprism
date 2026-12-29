package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// viewGrant lets a role see all pictures without downloading them.
var viewGrant = acl.Grant{acl.AccessAll: true, acl.AccessLibrary: true, acl.AccessShared: true, acl.AccessPrivate: true, acl.ActionSearch: true, acl.ActionView: true}

func TestAttachmentDenied(t *testing.T) {
	resources := acl.Resources{acl.ResourcePhotos, acl.ResourceFiles}

	t.Run("NoSession", func(t *testing.T) {
		assert.False(t, attachmentDenied(nil, resources))
	})
	t.Run("Roles", func(t *testing.T) {
		assert.False(t, attachmentDenied(fixtureSession(t, "alice"), resources))
		assert.False(t, attachmentDenied(fixtureSession(t, "visitor").SetUser(&entity.Visitor), resources))
	})
	t.Run("ViewOnly", func(t *testing.T) {
		installGrant(t, acl.ResourcePhotos, acl.RoleAdmin, viewGrant)
		assert.False(t, attachmentDenied(fixtureSession(t, "alice"), resources), "one of the resources is enough")
		assert.True(t, attachmentDenied(fixtureSession(t, "alice"), acl.Resources{acl.ResourcePhotos}))
		installGrant(t, acl.ResourceFiles, acl.RoleAdmin, viewGrant)
		assert.True(t, attachmentDenied(fixtureSession(t, "alice"), resources))
	})
	t.Run("BoundClient", func(t *testing.T) {
		// The account decides, whatever role its client has.
		sess := &entity.Session{}
		sess.SetClient(&entity.Client{ClientUID: "cs5gfen1bgxz7s9i", ClientRole: acl.RoleNone.String(), AuthProvider: authn.ProviderClient.String()})
		sess.SetUser(entity.UserFixtures.Pointer("alice"))
		require.True(t, sess.IsClient())
		assert.False(t, attachmentDenied(sess, resources))
		installGrant(t, acl.ResourcePhotos, acl.RoleAdmin, viewGrant)
		installGrant(t, acl.ResourceFiles, acl.RoleAdmin, viewGrant)
		assert.True(t, attachmentDenied(sess, resources))
	})
	t.Run("ClusterToken", func(t *testing.T) {
		installGrant(t, acl.ResourcePhotos, acl.RolePortal, viewGrant)
		sess := &entity.Session{ClientName: "portal", GrantType: authn.GrantJwtBearer.String()}
		assert.False(t, attachmentDenied(sess, acl.Resources{acl.ResourcePhotos}))
	})
}

// TestAttachments checks that a preview is only sent as an attachment if the session may download pictures.
func TestAttachments(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

	uncached, required := conf.Options().ThumbUncached, entity.PreviewSessionRequired
	conf.Options().ThumbUncached = true
	conf.Propagate()
	t.Cleanup(func() {
		conf.Options().ThumbUncached = uncached
		conf.Propagate()
		entity.PreviewSessionRequired = required
	})

	CreateSession(router)
	GetThumb(router)
	GetVideo(router)
	GetPhotoYaml(router)

	file := entity.FileFixtures.Get("exampleFileName.jpg")
	data := CreateTestOriginal(t, &file)

	copyVideoSample(t, conf, "../../pkg/media/video/testdata/isom-avc1.mp4", "attachment.mov")
	clip := &entity.File{PhotoID: file.PhotoID, PhotoUID: file.PhotoUID, FileRoot: entity.RootOriginals, FileName: "attachment.mov", FileType: "mov", FileVideo: true, FileCodec: "avc1", FileMime: header.ContentTypeMp4, FileHash: "5d0a9168fa6acc5c5c2965ddf6ec465ca42fd811"}
	require.NoError(t, clip.Create())
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(clip) })

	const area = "016014058037"

	cropFile, err := crop.FileName(file.FileHash, area, crop.Sizes[crop.Tile160].Width, crop.Sizes[crop.Tile160].Height, conf.ThumbCachePath())
	require.NoError(t, err)
	require.NoError(t, fs.MkdirAll(filepath.Dir(cropFile)))
	require.NoError(t, os.WriteFile(cropFile, data, fs.ModeFile))
	t.Cleanup(func() { _ = os.Remove(cropFile) })

	alice := entity.NewSession(conf.SessionMaxAge(), 0).SetUser(entity.FindUserByName("alice"))
	require.NoError(t, alice.Create())
	t.Cleanup(func() { _ = alice.Delete() })

	setTestSessionCookie(t, conf, true)
	visitor := previewSignInWith(t, app, `{"token": "1jxf3jfn2k"}`).Sess
	client := clientCredentialSession(t, conf, acl.RoleClient.String(), "photos", nil)

	// request sends a request with the auth token of the session, if any, and cookies.
	request := func(path string, sess *entity.Session, cookies ...string) *httptest.ResponseRecorder {
		token := ""

		if sess != nil {
			token = sess.AuthToken()
		}

		return previewRequest(app, path, token, cookies...)
	}

	// paths returns the previews of the file with the token.
	paths := func(token string) []string {
		return []string{
			"/api/v1/t/" + file.FileHash + "/" + token + "/tile_500",
			"/api/v1/t/" + file.FileHash + "-" + area + "/" + token + "/tile_160",
			"/api/v1/videos/" + clip.FileHash + "/" + token + "/avc",
		}
	}

	for _, c := range []struct {
		name string
		sess *entity.Session
		role acl.Role
	}{
		{"Account", alice, acl.RoleAdmin},
		{"Visitor", visitor, acl.RoleVisitor},
		{"Client", client, acl.RoleClient},
	} {
		t.Run(c.name, func(t *testing.T) {
			token := SessionPreviewToken(c.sess)
			require.NotEmpty(t, token)

			// check requests all previews, with and without the session if the token is enough.
			check := func(t *testing.T, attachment int) {
				for _, entity.PreviewSessionRequired = range []bool{false, true} {
					for _, path := range paths(token) {
						for _, sess := range []*entity.Session{c.sess, nil} {
							if sess == nil && entity.PreviewSessionRequired {
								continue
							}

							assert.Equal(t, http.StatusOK, request(path, sess).Code, path)
							w := request(path+"?download=1", sess)
							assert.Equal(t, attachment, w.Code, path)
							assert.Equal(t, attachment == http.StatusOK, strings.HasPrefix(w.Header().Get(header.ContentDisposition), "attachment"), path)

							if attachment == http.StatusForbidden {
								assert.Equal(t, entity.PreviewSessionRequired, w.Header().Get(header.CacheControl) == header.CacheControlNoStore, path)
							}
						}

						// A browser shows its session by a cookie.
						if !c.sess.IsClient() {
							cookie := tokens.SignSessionCookie(c.sess.ID, time.Now().Add(time.Hour).Unix())
							assert.Equal(t, attachment, request(path+"?download=1", nil, cookie).Code, path)
						}
					}
				}
			}

			t.Run("Download", func(t *testing.T) { check(t, http.StatusOK) })
			t.Run("ViewOnly", func(t *testing.T) {
				installGrant(t, acl.ResourcePhotos, c.role, viewGrant)
				installGrant(t, acl.ResourceFiles, c.role, viewGrant)
				check(t, http.StatusForbidden)

				// The refusal is recorded.
				entity.PreviewSessionRequired = false
				log := activitytest.Start(t)
				for _, path := range paths(token) {
					request(path+"?download=1", c.sess)
					e := log.One(activity.ChannelDownload, activity.ActionExport)
					assert.Equal(t, []any{"denied", http.StatusForbidden, c.sess.RefID}, []any{e.Outcome, e.Status, e.SessionRef})
				}
			})
		})
	}

	t.Run("InstanceToken", func(t *testing.T) {
		// Instance tokens are not bound to a session.
		installGrant(t, acl.ResourcePhotos, acl.RoleAdmin, viewGrant)
		installGrant(t, acl.ResourceFiles, acl.RoleAdmin, viewGrant)
		coarse := tokens.CoarseDownload
		tokens.CoarseDownload = "attachment-static"
		defer func() { tokens.CoarseDownload = coarse }()
		for _, path := range append(paths(conf.PreviewToken()), paths("attachment-static")...) {
			assert.Equal(t, http.StatusOK, request(path+"?download=1", alice).Code, path)
			assert.Equal(t, http.StatusOK, request(path+"?download=1", nil).Code, path)
		}
	})
	t.Run("Yaml", func(t *testing.T) {
		path := "/api/v1/photos/" + file.PhotoUID + "/yaml"
		assert.Equal(t, http.StatusOK, request(path+"?download=1", alice).Code)
		installGrant(t, acl.ResourcePhotos, acl.RoleAdmin, viewGrant)
		assert.Equal(t, http.StatusOK, request(path, alice).Code)
		log := activitytest.Start(t)
		assert.Equal(t, http.StatusForbidden, request(path+"?download=1", alice).Code)
		e := log.One(activity.ChannelDownload, activity.ActionExport)
		assert.Equal(t, []any{"alice", "denied", "yaml", file.PhotoUID}, []any{e.UserName, e.Outcome, e.Values["format"], e.Values["picture"]})
		assert.Equal(t, http.StatusForbidden, request("/api/v1/photos/ps6sg6be2lvlxxxx/yaml?download=1", alice).Code, "same for an unknown picture")
	})
	t.Run("Public", func(t *testing.T) {
		conf.SetAuthMode(config.AuthModePublic)
		defer conf.SetAuthMode(config.AuthModePasswd)
		for _, path := range paths("public") {
			assert.Equal(t, http.StatusOK, request(path+"?download=1", nil).Code, path)
		}
	})
}
