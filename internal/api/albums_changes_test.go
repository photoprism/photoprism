package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/batch"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

func TestAlbumChangesAllowed(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		s := &entity.Session{}
		s.SetUser(entity.UserFixtures.Pointer("alice"))
		assert.True(t, albumChangesAllowed(s))
	})
	t.Run("AlbumsScope", func(t *testing.T) {
		s := &entity.Session{AuthScope: "files albums"}
		s.SetUser(entity.UserFixtures.Pointer("alice"))
		assert.True(t, albumChangesAllowed(s))
	})
	t.Run("FilesScope", func(t *testing.T) {
		s := &entity.Session{AuthScope: "files"}
		s.SetUser(entity.UserFixtures.Pointer("alice"))
		assert.False(t, albumChangesAllowed(s))
	})
	t.Run("PhotosScope", func(t *testing.T) {
		s := &entity.Session{AuthScope: "photos"}
		s.SetUser(entity.UserFixtures.Pointer("alice"))
		assert.False(t, albumChangesAllowed(s))
	})
	t.Run("RestrictedClientForAdmin", func(t *testing.T) {
		assert.False(t, albumChangesAllowed(mixedPrincipalSession()))
	})
	t.Run("ClientWithoutUser", func(t *testing.T) {
		s := &entity.Session{}
		s.SetClient(&entity.Client{ClientRole: acl.RoleClient.String(), AuthProvider: authn.ProviderClient.String()})
		require.True(t, s.GrantsAny(acl.ResourceAlbums, acl.Permissions{acl.ActionCreate, acl.ActionUpload}))
		assert.False(t, albumChangesAllowed(s))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, albumChangesAllowed(nil))
	})
}

func TestAuditAlbumChangesSkipped(t *testing.T) {
	audit := captureAuditLog(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/edit", nil)

	auditAlbumChangesSkipped(c, &entity.Session{RefID: "sess1234abcd"}, "batch edit")

	require.Len(t, audit.AllEntries(), 1)
	assert.Equal(t, logrus.WarnLevel, audit.LastEntry().Level)
	assert.Contains(t, audit.LastEntry().Message, "session sess1234abcd › batch edit › change albums › denied")
}

func TestBatchAlbumChangesRequested(t *testing.T) {
	t.Run("Add", func(t *testing.T) {
		values := &batch.PhotosForm{Albums: batch.Items{Action: batch.ActionUpdate, Items: []batch.Item{{Title: "New", Action: batch.ActionAdd}}}}
		assert.True(t, batchAlbumChangesRequested(values))
	})
	t.Run("Remove", func(t *testing.T) {
		values := &batch.PhotosForm{Albums: batch.Items{Action: batch.ActionUpdate, Items: []batch.Item{{Value: "as6sg6bipotaab19", Action: batch.ActionRemove}}}}
		assert.True(t, batchAlbumChangesRequested(values))
	})
	t.Run("Unchanged", func(t *testing.T) {
		values := &batch.PhotosForm{Albums: batch.Items{Action: batch.ActionUpdate, Items: []batch.Item{{Value: "as6sg6bipotaab19", Action: batch.ActionNone}}}}
		assert.False(t, batchAlbumChangesRequested(values))
	})
	t.Run("NoUpdate", func(t *testing.T) {
		values := &batch.PhotosForm{Albums: batch.Items{Action: batch.ActionNone, Items: []batch.Item{{Title: "New", Action: batch.ActionAdd}}}}
		assert.False(t, batchAlbumChangesRequested(values))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, batchAlbumChangesRequested(nil))
	})
}

// TestBatchPhotosEdit_AlbumChanges checks that batch edit changes albums only for sessions that may change them, and
// saves the other values either way.
func TestBatchPhotosEdit_AlbumChanges(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	testentity.CleanupTestSaveUsers(t, "alice")
	testentity.CleanupTestSavePhotos(t, "19800101_000002_D640C559")
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	BatchPhotosEdit(router)

	const photoUID = "ps6sg6be2lvl0yh7"
	alice := entity.UserFixtures.Pointer("alice")

	existing := entity.NewUserAlbum("Batch Existing "+rnd.Base36(6), entity.AlbumManual, "", alice.UserUID)
	require.NoError(t, existing.Create())
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(existing) })
	albumUID := existing.AlbumUID

	member := entity.NewUserAlbum("Batch Member "+rnd.Base36(6), entity.AlbumManual, "", alice.UserUID)
	require.NoError(t, member.Create())
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "album_uid = ?", member.AlbumUID)
		entity.UnscopedDb().Unscoped().Delete(member)
	})

	photo := entity.FindPhoto(entity.Photo{PhotoUID: photoUID})
	require.NotNil(t, photo)
	title, titleSrc := photo.PhotoTitle, photo.TitleSrc

	// albumCount returns how many visible album entries link the picture to the album.
	albumCount := func(t *testing.T, uid string) (n int64) {
		require.NoError(t, entity.UnscopedDb().Model(&entity.PhotoAlbum{}).Where("photo_uid = ? AND album_uid = ? AND hidden = ?", photoUID, uid, false).Count(&n).Error)
		return n
	}

	require.Zero(t, albumCount(t, albumUID))

	// join adds the picture to the member album before an edit removes it.
	join := func(t *testing.T) {
		require.NoError(t, entity.AddPhotoToAlbums(photoUID, []string{member.AlbumUID}))
		require.EqualValues(t, 1, albumCount(t, member.AlbumUID))
	}

	// edit sends a batch edit that sets the title, adds the picture to an existing album and to an album by title,
	// and removes it from the member album.
	edit := func(t *testing.T, token, newTitle, albumTitle string) {
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "photo_uid = ? AND album_uid IN (?)", photoUID,
				entity.UnscopedDb().Model(&entity.Album{}).Select("album_uid").Where("album_uid = ? OR album_title = ?", albumUID, albumTitle))
			entity.UnscopedDb().Unscoped().Delete(&entity.Album{}, "album_title = ?", albumTitle)
			require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", photoUID).
				UpdateColumns(entity.Values{"photo_title": title, "title_src": titleSrc}).Error)
		})

		body := fmt.Sprintf(`{"photos":[%q],"values":{"Title":{"value":%q,"action":"update"},`+
			`"Albums":{"items":[{"value":%q,"title":%q,"action":"add"},{"value":"","title":%q,"action":"add"},{"value":%q,"title":%q,"action":"remove"}],"action":"update"}}}`,
			photoUID, newTitle, albumUID, existing.AlbumTitle, albumTitle, member.AlbumUID, member.AlbumTitle)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/edit", body, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		saved := entity.FindPhoto(entity.Photo{PhotoUID: photoUID})
		require.NotNil(t, saved)
		assert.Equal(t, newTitle, saved.PhotoTitle)
	}

	t.Run("PhotosScope", func(t *testing.T) {
		sess, sessErr := entity.AddClientSession("Batch Albums Test", unix.Day, "photos", authn.GrantPassword, alice)
		require.NoError(t, sessErr)
		t.Cleanup(func() { _ = sess.Delete() })
		audit := captureAuditLog(t)
		albumTitle := "Batch Scope " + rnd.Base36(6)

		join(t)
		edit(t, sess.AuthToken(), "Batch Scope Title", albumTitle)

		assert.Zero(t, albumCount(t, albumUID))
		assert.EqualValues(t, 1, albumCount(t, member.AlbumUID))
		var created int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_title = ?", albumTitle).Count(&created).Error)
		assert.Zero(t, created)

		var messages []string
		for _, e := range audit.AllEntries() {
			messages = append(messages, e.Message)
		}
		assert.Contains(t, messages, fmt.Sprintf("audit: 0.0.0.0 › session %s › batch edit › change albums › denied", sess.RefID))
	})
	t.Run("BrowserSession", func(t *testing.T) {
		token := AuthenticateUser(t, app, router, "alice", "Alice123!")
		albumTitle := "Batch Browser " + rnd.Base36(6)

		join(t)
		edit(t, token, "Batch Browser Title", albumTitle)

		assert.EqualValues(t, 1, albumCount(t, albumUID))
		assert.Zero(t, albumCount(t, member.AlbumUID))
		var created entity.Album
		require.NoError(t, entity.UnscopedDb().Where("album_title = ?", albumTitle).First(&created).Error)
		assert.EqualValues(t, 1, albumCount(t, created.AlbumUID))
	})
}
