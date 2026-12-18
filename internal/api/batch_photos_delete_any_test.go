package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// batchDeletePhotoEvents subscribes to the photos.archived and photos.deleted events until the test ends, and
// returns a function that collects the photo UIDs they named since its last call.
func batchDeletePhotoEvents(t *testing.T) func() (archived, deleted []string) {
	t.Helper()

	sub := event.Subscribe("photos.archived", "photos.deleted")
	t.Cleanup(func() { event.Unsubscribe(sub) })

	return func() (archived, deleted []string) {
		for {
			select {
			case msg := <-sub.Receiver:
				uids, ok := msg.Fields["entities"].([]string)
				require.True(t, ok, msg.Name)

				switch msg.Name {
				case "photos.archived":
					archived = append(archived, uids...)
				case "photos.deleted":
					deleted = append(deleted, uids...)
				}
			case <-time.After(100 * time.Millisecond):
				return archived, deleted
			}
		}
	}
}

// batchDeleteTestRemoved marks a photo created by batchDeleteTestPhoto as removed.
func batchDeleteTestRemoved(t *testing.T, photo *entity.Photo) {
	t.Helper()

	require.NoError(t, photo.Archive())
	require.NoError(t, photo.Update("photo_quality", -1))
}

// batchDeleteTestArchived reports whether the current row of the photo is archived.
func batchDeleteTestArchived(t *testing.T, photo *entity.Photo) bool {
	t.Helper()

	var row entity.Photo
	require.NoError(t, entity.UnscopedDb().First(&row, "photo_uid = ?", photo.PhotoUID).Error)

	return row.IsArchived()
}

// TestBatchPhotosDeleteAny checks permanent deletes of pictures in any state.
func TestBatchPhotosDeleteAny(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	c := get.Config()
	testconfig.CleanupTestResetNamedFeatures(t, c, "Import", "Upload")
	for name, sidecarYaml := range map[string]bool{"ArchiveEnabled": false, "ArchiveEnabledSidecarYaml": true} {
		t.Run(name, func(t *testing.T) {
			app, router, conf := NewApiTest()
			BatchPhotosDelete(router)
			isolateDeleteStorage(t, conf)
			conf.Options().SidecarYaml = sidecarYaml
			setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true; f.Delete = true })
			folder := batchDeleteTestFolder(t, conf)
			normal, normalFile := batchDeleteTestPhoto(t, conf, folder, "normal")
			archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
			hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
			removed, removedFile := batchDeleteTestPhoto(t, conf, folder, "removed")
			require.NoError(t, archived.Archive())
			batchDeleteTestHidden(t, hidden)
			batchDeleteTestRemoved(t, removed)

			var archivedAt entity.Photo
			require.NoError(t, entity.UnscopedDb().First(&archivedAt, "id = ?", archived.ID).Error)

			// Record the condition and the current row of each re-check.
			var conds []string
			rows := map[uint]*entity.Photo{}
			orig := deletablePhoto
			deletablePhoto = func(id uint, cond string) (*entity.Photo, error) {
				conds = append(conds, cond)
				p, err := orig(id, cond)
				rows[id] = p
				return p, err
			}
			t.Cleanup(func() { deletablePhoto = orig })

			events := batchDeletePhotoEvents(t)
			audited := batchDeleteAuditEntries(t, folder)

			body := fmt.Sprintf(`{"photos": [%q, %q, %q, %q], "state": "any"}`, normal.PhotoUID, archived.PhotoUID, hidden.PhotoUID, removed.PhotoUID)
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", body)
			require.Equal(t, http.StatusOK, r.Code, r.Body.String())
			assert.Equal(t, i18n.Msg(i18n.MsgPermanentlyDeleted), gjson.Get(r.Body.String(), "message").String())

			// Normal and archived pictures are deleted, through the archive.
			for p, fileName := range map[*entity.Photo]string{normal: normalFile, archived: archivedFile} {
				assert.False(t, batchDeleteTestPhotoExists(t, p), "%s, sidecar yaml %t", p.PhotoName, sidecarYaml)
				assert.NoFileExists(t, fileName)
			}

			assert.ElementsMatch(t, []string{entity.PhotoArchivedCond, entity.PhotoArchivedCond}, conds)
			require.NotNil(t, rows[normal.ID])
			assert.True(t, rows[normal.ID].IsArchived())

			// The archived picture is not archived again.
			require.NotNil(t, rows[archived.ID])
			assert.Equal(t, archivedAt.DeletedAt.Time, rows[archived.ID].DeletedAt.Time)

			// Hidden and removed pictures are kept as they are.
			assertBatchDeleteTestPhotoKept(t, hidden, hiddenFile)
			assertBatchDeleteTestPhotoKept(t, removed, removedFile)

			archivedUIDs, deletedUIDs := events()
			assert.Equal(t, []string{normal.PhotoUID}, archivedUIDs, "sidecar yaml %t", sidecarYaml)
			assert.ElementsMatch(t, []string{normal.PhotoUID, archived.PhotoUID}, deletedUIDs, "sidecar yaml %t", sidecarYaml)

			// The audit entries name the requested state, not the archive the pictures passed through.
			entries := audited()
			require.Len(t, entries, 2)
			for _, entry := range entries {
				assert.True(t, strings.HasSuffix(entry, "state any"), entry)
			}
		})
	}
	t.Run("ArchiveEnabledNothingEligible", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true; f.Delete = true })
		folder := batchDeleteTestFolder(t, conf)
		hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
		removed, removedFile := batchDeleteTestPhoto(t, conf, folder, "removed")
		batchDeleteTestHidden(t, hidden)
		batchDeleteTestRemoved(t, removed)
		events := batchDeletePhotoEvents(t)

		for _, p := range []*entity.Photo{hidden, removed} {
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q], "state": "any"}`, p.PhotoUID))
			assert.Equal(t, http.StatusBadRequest, r.Code, p.PhotoName)
			assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String(), p.PhotoName)
		}

		assertBatchDeleteTestPhotoKept(t, hidden, hiddenFile)
		assertBatchDeleteTestPhotoKept(t, removed, removedFile)

		archivedUIDs, deletedUIDs := events()
		assert.Empty(t, archivedUIDs)
		assert.Empty(t, deletedUIDs)
	})
	t.Run("ArchiveDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false; f.Delete = true })
		folder := batchDeleteTestFolder(t, conf)
		normal, normalFile := batchDeleteTestPhoto(t, conf, folder, "normal")
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		hidden, hiddenFile := batchDeleteTestPhoto(t, conf, folder, "hidden")
		removed, removedFile := batchDeleteTestPhoto(t, conf, folder, "removed")
		require.NoError(t, archived.Archive())
		batchDeleteTestHidden(t, hidden)
		batchDeleteTestRemoved(t, removed)

		var conds []string
		orig := deletablePhoto
		deletablePhoto = func(id uint, cond string) (*entity.Photo, error) {
			conds = append(conds, cond)
			return orig(id, cond)
		}
		t.Cleanup(func() { deletablePhoto = orig })

		events := batchDeletePhotoEvents(t)
		audited := batchDeleteAuditEntries(t, folder)

		body := fmt.Sprintf(`{"photos": [%q, %q, %q, %q], "state": " ANY "}`, normal.PhotoUID, archived.PhotoUID, hidden.PhotoUID, removed.PhotoUID)
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", body)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		// Sessions that see hidden pictures delete all pictures that are not removed, without archiving them.
		for p, fileName := range map[*entity.Photo]string{normal: normalFile, archived: archivedFile, hidden: hiddenFile} {
			assert.False(t, batchDeleteTestPhotoExists(t, p), p.PhotoName)
			assert.NoFileExists(t, fileName)
		}

		assertBatchDeleteTestPhotoKept(t, removed, removedFile)
		assert.Equal(t, []string{entity.PhotoNotRemovedCond, entity.PhotoNotRemovedCond, entity.PhotoNotRemovedCond}, conds)

		archivedUIDs, deletedUIDs := events()
		assert.Empty(t, archivedUIDs)
		assert.ElementsMatch(t, []string{normal.PhotoUID, archived.PhotoUID, hidden.PhotoUID}, deletedUIDs)

		// The requested state is logged in its normalized form.
		entries := audited()
		require.Len(t, entries, 3)
		for _, entry := range entries {
			assert.True(t, strings.HasSuffix(entry, "state any"), entry)
		}
	})
	t.Run("SharedScope", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = false; f.Delete = true })
		sess, guest, seeHidden := batchDeleteGuestSession(t, conf)

		folder := batchDeleteTestFolder(t, conf)
		ownNormal, ownNormalFile := batchDeleteTestPhoto(t, conf, folder, "own-normal")
		ownHidden, ownHiddenFile := batchDeleteTestPhoto(t, conf, folder, "own-hidden")
		ownArchiveFirst, ownArchiveFirstFile := batchDeleteTestPhoto(t, conf, folder, "own-archive-first")
		otherNormal, otherNormalFile := batchDeleteTestPhoto(t, conf, folder, "other-normal")
		otherHidden, otherHiddenFile := batchDeleteTestPhoto(t, conf, folder, "other-hidden")
		for _, p := range []*entity.Photo{ownNormal, ownHidden, ownArchiveFirst} {
			require.NoError(t, p.Update("created_by", guest.UserUID))
		}
		batchDeleteTestHidden(t, ownHidden)
		batchDeleteTestHidden(t, otherHidden)

		var conds []string
		orig := deletablePhoto
		deletablePhoto = func(id uint, cond string) (*entity.Photo, error) {
			conds = append(conds, cond)
			return orig(id, cond)
		}
		t.Cleanup(func() { deletablePhoto = orig })

		events := batchDeletePhotoEvents(t)
		uids := fmt.Sprintf(`[%q, %q, %q, %q]`, ownNormal.PhotoUID, ownHidden.PhotoUID, otherNormal.PhotoUID, otherHidden.PhotoUID)

		// Pictures outside the session's scope are refused as not found when nothing else is selected.
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q, %q], "state": "any"}`, otherNormal.PhotoUID, otherHidden.PhotoUID), sess.AuthToken())
		assert.Equal(t, http.StatusNotFound, r.Code)

		// Guests do not see hidden pictures, so only their own normal picture is deleted.
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": `+uids+`, "state": "any"}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, ownNormal))
		assert.NoFileExists(t, ownNormalFile)
		assertBatchDeleteTestPhotoKept(t, ownHidden, ownHiddenFile)
		assertBatchDeleteTestPhotoKept(t, otherNormal, otherNormalFile)
		assertBatchDeleteTestPhotoKept(t, otherHidden, otherHiddenFile)
		assert.Equal(t, []string{entity.PhotoNotHiddenCond}, conds)

		// With access to all files, guests also delete their own hidden pictures.
		seeHidden()
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": `+uids+`, "state": "any"}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, ownHidden))
		assert.NoFileExists(t, ownHiddenFile)
		assertBatchDeleteTestPhotoKept(t, otherNormal, otherNormalFile)
		assertBatchDeleteTestPhotoKept(t, otherHidden, otherHiddenFile)
		assert.Equal(t, []string{entity.PhotoNotHiddenCond, entity.PhotoNotRemovedCond}, conds)

		// While pictures can be archived, only those in the session's scope are archived and deleted.
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true })
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete",
			fmt.Sprintf(`{"photos": [%q, %q], "state": "any"}`, ownArchiveFirst.PhotoUID, otherNormal.PhotoUID), sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, batchDeleteTestPhotoExists(t, ownArchiveFirst))
		assert.NoFileExists(t, ownArchiveFirstFile)
		assertBatchDeleteTestPhotoKept(t, otherNormal, otherNormalFile)

		archivedUIDs, deletedUIDs := events()
		assert.Equal(t, []string{ownArchiveFirst.PhotoUID}, archivedUIDs)
		assert.ElementsMatch(t, []string{ownNormal.PhotoUID, ownHidden.PhotoUID, ownArchiveFirst.PhotoUID}, deletedUIDs)
	})
	t.Run("Refused", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		normal, normalFile := batchDeleteTestPhoto(t, conf, folder, "normal")
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, archived.Archive())

		album := entity.NewAlbum("Batch Delete Any "+rnd.Base36(8), entity.AlbumManual)
		require.NoError(t, album.Create())
		t.Cleanup(func() {
			_ = entity.UnscopedDb().Where("album_uid = ?", album.AlbumUID).Delete(&entity.PhotoAlbum{}).Error
			_ = entity.UnscopedDb().Unscoped().Delete(album).Error
		})
		require.NoError(t, entity.NewPhotoAlbum(normal.PhotoUID, album.AlbumUID).Create())

		events := batchDeletePhotoEvents(t)

		for _, archive := range []bool{true, false} {
			setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = archive; f.Delete = true })

			// Pictures in any state are deleted only when named in the photos field.
			for _, body := range []string{
				`{"all": true, "state": "any"}`,
				fmt.Sprintf(`{"all": true, "photos": [%q], "state": "any"}`, normal.PhotoUID),
				fmt.Sprintf(`{"albums": [%q], "state": "any"}`, album.AlbumUID),
				fmt.Sprintf(`{"photos": [%q], "albums": [%q], "state": "any"}`, normal.PhotoUID, album.AlbumUID),
				fmt.Sprintf(`{"photos": [%q], "labels": [%q], "state": "any"}`, normal.PhotoUID, rnd.GenerateUID(entity.LabelUID)),
				fmt.Sprintf(`{"photos": [%q], "places": ["zz"], "state": "any"}`, normal.PhotoUID),
				fmt.Sprintf(`{"photos": [%q], "files": [%q], "state": "any"}`, normal.PhotoUID, rnd.GenerateUID(entity.FileUID)),
				fmt.Sprintf(`{"photos": [%q], "subjects": [%q], "state": "any"}`, normal.PhotoUID, rnd.GenerateUID(entity.SubjectUID)),
				fmt.Sprintf(`{"photos": [%q], "state": "*"}`, normal.PhotoUID),
				fmt.Sprintf(`{"photos": [%q], "state": "all"}`, normal.PhotoUID),
			} {
				r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", body)
				assert.Equal(t, http.StatusBadRequest, r.Code, body)
				assert.Equal(t, i18n.Msg(i18n.ErrBadRequest), gjson.Get(r.Body.String(), "error").String(), body)
			}

			// An empty selection has nothing to delete.
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", `{"photos": [], "state": "any"}`)
			assert.Equal(t, http.StatusBadRequest, r.Code)
			assert.Equal(t, i18n.Msg(i18n.ErrNoItemsSelected), gjson.Get(r.Body.String(), "error").String())
		}

		// Disabled deletes are refused before anything is archived.
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true; f.Delete = false })
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q], "state": "any"}`, normal.PhotoUID))
		assert.Equal(t, http.StatusForbidden, r.Code)

		assertBatchDeleteTestPhotoKept(t, normal, normalFile)
		assertBatchDeleteTestPhotoKept(t, archived, archivedFile)

		archivedUIDs, deletedUIDs := events()
		assert.Empty(t, archivedUIDs)
		assert.Empty(t, deletedUIDs)
	})
	t.Run("ReadOnly", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		conf.Options().ReadOnly = true
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true; f.Delete = true })
		folder := batchDeleteTestFolder(t, conf)
		normal, normalFile := batchDeleteTestPhoto(t, conf, folder, "normal")
		archived, archivedFile := batchDeleteTestPhoto(t, conf, folder, "archived")
		require.NoError(t, archived.Archive())

		// Read-only mode refuses deletes in every state before anything is archived.
		for _, state := range []string{"", "archived", "hidden", "any"} {
			body := fmt.Sprintf(`{"photos": [%q, %q], "state": %q}`, normal.PhotoUID, archived.PhotoUID, state)
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", body)
			assert.Equal(t, http.StatusForbidden, r.Code, body)
			assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String(), body)
		}

		assertBatchDeleteTestPhotoKept(t, normal, normalFile)
		assertBatchDeleteTestPhotoKept(t, archived, archivedFile)
	})
	t.Run("NoDeletePermission", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true; f.Delete = true })
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
		folder := batchDeleteTestFolder(t, conf)
		guest := entity.UserFixtures.Pointer("guest")
		normal, normalFile := batchDeleteTestPhoto(t, conf, folder, "normal")
		require.NoError(t, normal.Update("created_by", guest.UserUID))

		sess, err := entity.AddClientSession("batch-delete-any-guest", conf.SessionMaxAge(), "*", authn.GrantPassword, guest)
		require.NoError(t, err)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(sess) })

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q], "state": "any"}`, normal.PhotoUID), sess.AuthToken())
		assert.Equal(t, http.StatusForbidden, r.Code)
		assertBatchDeleteTestPhotoKept(t, normal, normalFile)
	})
	t.Run("ReadErrorAfterArchiving", func(t *testing.T) {
		app, router, conf := NewApiTest()
		BatchPhotosDelete(router)
		isolateDeleteStorage(t, conf)
		setFeatures(t, func(f *customize.FeatureSettings) { f.Archive = true; f.Delete = true })
		folder := batchDeleteTestFolder(t, conf)
		first, firstFile := batchDeleteTestPhoto(t, conf, folder, "first")
		second, secondFile := batchDeleteTestPhoto(t, conf, folder, "second")

		orig := deletablePhoto
		deletablePhoto = func(id uint, cond string) (*entity.Photo, error) {
			return nil, errors.New("read failed")
		}
		t.Cleanup(func() { deletablePhoto = orig })

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/delete", fmt.Sprintf(`{"photos": [%q, %q], "state": "any"}`, first.PhotoUID, second.PhotoUID))
		assert.Equal(t, http.StatusOK, r.Code, r.Body.String())

		// The pictures stay archived, so they can be restored or deleted again.
		for p, fileName := range map[*entity.Photo]string{first: firstFile, second: secondFile} {
			assert.True(t, batchDeleteTestPhotoExists(t, p), p.PhotoName)
			assert.FileExists(t, fileName)
			assert.True(t, batchDeleteTestArchived(t, p), p.PhotoName)
		}
	})
}

// TestPhotoDeleteStates checks that the condition and the Go check of each delete state agree.
func TestPhotoDeleteStates(t *testing.T) {
	_, _, conf := NewApiTest()
	folder := batchDeleteTestFolder(t, conf)

	states := map[string]photoDeleteState{"Archived": deleteArchived, "Hidden": deleteHidden, "NotRemoved": deleteNotRemoved, "NotHidden": deleteNotHidden}
	want := map[string][]string{
		"Archived":   {"archived"},
		"Hidden":     {"hidden"},
		"NotRemoved": {"normal", "archived", "hidden"},
		"NotHidden":  {"normal", "archived"},
	}

	photos := map[string]*entity.Photo{}

	for _, name := range []string{"normal", "archived", "hidden", "removed"} {
		p := &entity.Photo{PhotoPath: folder, PhotoName: name, PhotoType: entity.MediaImage, PhotoQuality: 3}
		require.NoError(t, p.Create())
		photos[name] = p
	}

	require.NoError(t, photos["archived"].Archive())
	require.NoError(t, photos["hidden"].Update("photo_quality", -1))
	batchDeleteTestRemoved(t, photos["removed"])

	for stateName, state := range states {
		t.Run(stateName, func(t *testing.T) {
			var matched []string

			for name, p := range photos {
				row, err := deletablePhoto(p.ID, state.cond)
				require.NoError(t, err)

				var current entity.Photo
				require.NoError(t, entity.UnscopedDb().First(&current, "id = ?", p.ID).Error)
				assert.Equal(t, row != nil, state.match(&current), name)

				if row != nil {
					matched = append(matched, name)
				}
			}

			assert.ElementsMatch(t, want[stateName], matched)
			assert.False(t, state.match(nil))
		})
	}
}

// TestPhotoDeleteStateFor checks which photos a permanent delete accepts for each requested state.
func TestPhotoDeleteStateFor(t *testing.T) {
	for _, tc := range []struct {
		state      string
		archive    bool
		seesHidden bool
		want       string
	}{
		{form.StateArchived, true, true, entity.PhotoArchivedCond},
		{form.StateArchived, false, false, entity.PhotoArchivedCond},
		{form.StateHidden, false, true, entity.PhotoHiddenCond},
		{form.StateHidden, true, false, entity.PhotoHiddenCond},
		{form.StateAny, true, true, entity.PhotoArchivedCond},
		{form.StateAny, true, false, entity.PhotoArchivedCond},
		{form.StateAny, false, true, entity.PhotoNotRemovedCond},
		{form.StateAny, false, false, entity.PhotoNotHiddenCond},
	} {
		assert.Equal(t, tc.want, photoDeleteStateFor(tc.state, tc.archive, tc.seesHidden).cond, "%s archive=%t seesHidden=%t", tc.state, tc.archive, tc.seesHidden)
	}
}

// TestArchiveBeforeDelete checks that only normal pictures are archived before a delete in any state.
func TestArchiveBeforeDelete(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	t.Run("Success", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		normal, _ := batchDeleteTestPhoto(t, conf, folder, "normal")
		archived, _ := batchDeleteTestPhoto(t, conf, folder, "archived")
		hidden, _ := batchDeleteTestPhoto(t, conf, folder, "hidden")
		require.NoError(t, archived.Archive())
		batchDeleteTestHidden(t, hidden)
		events := batchDeletePhotoEvents(t)

		frm := form.Selection{Photos: []string{normal.PhotoUID, archived.PhotoUID, hidden.PhotoUID}}
		sess := entity.SessionFixtures.Pointer("alice")
		selected, err := query.SelectedPhotosForSession(frm, sess)
		require.NoError(t, err)
		require.Len(t, selected, 3)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		photos, err := archiveBeforeDelete(c, sess, frm, selected)
		require.NoError(t, err)
		assert.False(t, c.IsAborted(), w.Body.String())
		assert.Len(t, photos, 3)
		assert.ElementsMatch(t, []string{normal.PhotoUID, archived.PhotoUID}, photos.Filter((*entity.Photo).IsArchived).UIDs())
		assert.True(t, batchDeleteTestArchived(t, normal))
		assert.True(t, batchDeleteTestArchived(t, archived))
		assert.False(t, batchDeleteTestArchived(t, hidden))

		archivedUIDs, _ := events()
		assert.Equal(t, []string{normal.PhotoUID}, archivedUIDs)
	})
	t.Run("Aborted", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		photo, _ := batchDeleteTestPhoto(t, conf, folder, "hidden-since-selected")
		selected := *photo
		batchDeleteTestHidden(t, photo)
		events := batchDeletePhotoEvents(t)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)

		// The selected row is active, but its current row is hidden, so archiving it is refused.
		photos, err := archiveBeforeDelete(c, entity.SessionFixtures.Pointer("alice"), form.Selection{Photos: []string{photo.PhotoUID}}, entity.Photos{&selected})
		assert.NoError(t, err)
		assert.Nil(t, photos)
		assert.True(t, c.IsAborted())
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.False(t, batchDeleteTestArchived(t, photo))

		archivedUIDs, _ := events()
		assert.Empty(t, archivedUIDs)
	})
	t.Run("NothingToArchive", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		hidden, _ := batchDeleteTestPhoto(t, conf, folder, "hidden")
		batchDeleteTestHidden(t, hidden)
		events := batchDeletePhotoEvents(t)

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/delete", nil)
		selected := entity.Photos{hidden}

		photos, err := archiveBeforeDelete(c, entity.SessionFixtures.Pointer("alice"), form.Selection{Photos: []string{hidden.PhotoUID}}, selected)
		require.NoError(t, err)
		assert.False(t, c.IsAborted())
		assert.Equal(t, selected, photos)

		archivedUIDs, _ := events()
		assert.Empty(t, archivedUIDs)
	})
}

// TestArchivePhotoSelection checks that archiving a selection skips hidden pictures.
func TestArchivePhotoSelection(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	t.Run("SkipsHidden", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		normal, _ := batchDeleteTestPhoto(t, conf, folder, "normal")
		hidden, _ := batchDeleteTestPhoto(t, conf, folder, "hidden")
		batchDeleteTestHidden(t, hidden)

		events := batchDeletePhotoEvents(t)

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/archive", nil)
		frm := form.Selection{Photos: []string{normal.PhotoUID, hidden.PhotoUID}}

		require.True(t, archivePhotoSelection(c, entity.SessionFixtures.Pointer("alice"), &frm))
		assert.Equal(t, []string{normal.PhotoUID}, frm.Photos)
		assert.True(t, batchDeleteTestArchived(t, normal))
		assert.False(t, batchDeleteTestArchived(t, hidden))

		// The archive event names only the pictures that were archived.
		archivedUIDs, _ := events()
		assert.Equal(t, []string{normal.PhotoUID}, archivedUIDs)
	})
	t.Run("OnlyHidden", func(t *testing.T) {
		_, _, conf := NewApiTest()
		isolateDeleteStorage(t, conf)
		folder := batchDeleteTestFolder(t, conf)
		hidden, _ := batchDeleteTestPhoto(t, conf, folder, "hidden")
		batchDeleteTestHidden(t, hidden)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/batch/photos/archive", nil)
		frm := form.Selection{Photos: []string{hidden.PhotoUID}}

		assert.False(t, archivePhotoSelection(c, entity.SessionFixtures.Pointer("alice"), &frm))
		assert.True(t, c.IsAborted())
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.False(t, batchDeleteTestArchived(t, hidden))
	})
}
