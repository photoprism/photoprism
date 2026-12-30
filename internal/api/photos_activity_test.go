package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

// TestDeleteActivity checks which pictures are recorded as archived, restored, and permanently deleted.
func TestDeleteActivity(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	admin := AuthenticateAdmin(app, router)
	isolateDeleteStorage(t, conf)
	BatchPhotosArchive(router)
	BatchPhotosRestore(router)
	BatchPhotosDelete(router)
	DeleteFile(router)

	yaml := conf.Options().SidecarYaml
	t.Cleanup(func() { conf.Options().SidecarYaml = yaml })

	log := activitytest.Start(t)

	// post sends a request with the UIDs of the pictures.
	post := func(t *testing.T, action, extra string, photos ...*entity.Photo) {
		uids := entity.Photos(photos).UIDs()
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/"+action, fmt.Sprintf(`{"photos": ["%s"]%s}`, strings.Join(uids, `", "`), extra), admin)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}

	for _, enabled := range []bool{true, false} {
		conf.Options().SidecarYaml = enabled

		t.Run(fmt.Sprintf("Archive/Yaml%t", enabled), func(t *testing.T) {
			folder := batchDeleteTestFolder(t, conf)
			first, _ := batchDeleteTestPhoto(t, conf, folder, "first")
			second, _ := batchDeleteTestPhoto(t, conf, folder, "second")
			post(t, "archive", "", first)
			e := log.One(activity.ChannelDelete, activity.ActionArchive)
			assert.Equal(t, []any{"admin", "succeeded", http.StatusOK, 1.0, folder + "/first.jpg"}, []any{e.UserName, e.Outcome, e.Status, e.Values["count"], e.Path})

			// Only pictures that were not archived before are named.
			post(t, "archive", "", first, second)
			e = log.One(activity.ChannelDelete, activity.ActionArchive)
			assert.Len(t, e.Targets, 1)
			assert.Contains(t, e.Targets, second.PhotoUID)
			post(t, "archive", "", first, second)
			assert.Empty(t, log.Events())

			post(t, "restore", "", first)
			assert.Contains(t, log.One(activity.ChannelDelete, activity.ActionRestore).Targets, first.PhotoUID)
			post(t, "archive", "", first)
			log.Events()
			post(t, "restore", "", first, second)
			e = log.One(activity.ChannelDelete, activity.ActionRestore)
			assert.ElementsMatch(t, []any{"/" + folder + "/first.jpg", "/" + folder + "/second.jpg"}, e.Values["files"])
			post(t, "archive", "", second)
			log.Events()
			post(t, "restore", "", first, second)
			e = log.One(activity.ChannelDelete, activity.ActionRestore)
			assert.Len(t, e.Targets, 1)
			assert.Contains(t, e.Targets, second.PhotoUID)
		})
	}

	t.Run("Selection", func(t *testing.T) {
		// If YAML files are enabled, the pictures of the selected albums are archived as well.
		conf.Options().SidecarYaml = true
		folder := batchDeleteTestFolder(t, conf)
		first, _ := batchDeleteTestPhoto(t, conf, folder, "first")
		second, _ := batchDeleteTestPhoto(t, conf, folder, "second")
		hidden, _ := batchDeleteTestPhoto(t, conf, folder, "hidden")
		batchDeleteTestHidden(t, hidden)
		title := "Archive Activity " + folder
		require.NoError(t, entity.AddPhotoToUserAlbums(second.PhotoUID, []string{title}, "", entity.Admin.UserUID))
		album := entity.Album{}
		require.NoError(t, entity.UnscopedDb().Where("album_title = ?", title).First(&album).Error)
		t.Cleanup(func() { _ = album.DeletePermanently() })
		albums := fmt.Sprintf(`, "albums": [%q]`, album.AlbumUID)

		post(t, "archive", albums, first, hidden)
		e := log.One(activity.ChannelDelete, activity.ActionArchive)
		assert.Len(t, e.Targets, 2)
		assert.Contains(t, e.Targets, first.PhotoUID)
		assert.Contains(t, e.Targets, second.PhotoUID)

		post(t, "restore", fmt.Sprintf(`, "files": [%q]`, second.AllFiles()[0].FileUID), first)
		e = log.One(activity.ChannelDelete, activity.ActionRestore)
		assert.Contains(t, e.Targets, first.PhotoUID)
		assert.Contains(t, e.Targets, second.PhotoUID)
	})
	t.Run("Delete", func(t *testing.T) {
		folder := batchDeleteTestFolder(t, conf)
		first, _ := batchDeleteTestPhoto(t, conf, folder, "first")
		second, _ := batchDeleteTestPhoto(t, conf, folder, "second")
		file := first.AllFiles()[0]

		// Pictures in any state are archived before they are deleted.
		post(t, "delete", `, "state": "any"`, first, second)
		events := log.Events()
		require.Equal(t, []string{"delete/archive", "delete/delete", "delete/delete"}, activitytest.Names(events))
		assert.Len(t, events[0].Targets, 2)

		// The pictures are deleted in any order.
		if _, ok := events[1].Targets[first.PhotoUID]; !ok {
			events[1], events[2] = events[2], events[1]
		}

		assert.Equal(t, []any{"admin", "succeeded", folder + "/first", http.StatusOK}, []any{events[1].UserName, events[1].Outcome, events[1].Path, events[1].Status})
		files, _ := events[1].Values["files"].([]any)
		assert.Equal(t, []any{map[string]any{"name": "/" + folder + "/first.jpg", "hash": file.FileHash}}, files)
		assert.Contains(t, events[1].Targets, first.PhotoUID)
		assert.Contains(t, events[1].Targets, file.FileUID)
		assert.Contains(t, events[2].Targets, second.PhotoUID)
		assert.Equal(t, "any", events[1].Values["state"])
	})
	t.Run("File", func(t *testing.T) {
		photo := entity.PhotoFixtures.Pointer("Photo01")
		_, file := newDeletableFile(t, conf, photo)
		r := AuthenticatedRequest(app, http.MethodDelete, "/api/v1/photos/"+photo.PhotoUID+"/files/"+file.FileUID, admin)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		e := log.One(activity.ChannelDelete, activity.ActionDelete)
		assert.Equal(t, []any{"admin", "succeeded", file.FileName}, []any{e.UserName, e.Outcome, e.Path})
		assert.Contains(t, string(e.Data), file.FileHash)
		assert.Contains(t, e.Targets, photo.PhotoUID)
		assert.Contains(t, e.Targets, file.FileUID)
	})
}

// TestArchiveChanges checks the entries if the state of the pictures is not known.
func TestArchiveChanges(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	sess := entity.SessionFixtures.Pointer("alice")

	assert.Nil(t, trackArchived([]string{"ps6sg6be2lvl0yh7"}), "recording is off")
	(*archiveChanges)(nil).record(c, sess, activity.ActionArchive)

	log := activitytest.Start(t)
	assert.Nil(t, trackArchived(nil))

	a := trackArchived([]string{"ps6sg6be2lvl0yh7"})
	require.NotNil(t, a)
	a.record(c, sess, activity.ActionArchive)
	assert.Empty(t, log.Events(), "nothing has changed")

	a.Add([]string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8"})
	assert.Equal(t, []string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8"}, a.uids)
	(*archiveChanges)(nil).Add([]string{"ps6sg6be2lvl0yh7"})
	a.err = errors.New("failed")
	a.record(c, sess, activity.ActionRestore)
	e := log.One(activity.ChannelDelete, activity.ActionRestore)
	assert.Equal(t, []any{"failed", "changes could not be determined"}, []any{e.Outcome, e.Message})
	assert.Contains(t, e.Targets, "ps6sg6be2lvl0yh7")
}

// TestRecordEmptyArchive checks that the entry tells how many of the pictures were deleted.
func TestRecordEmptyArchive(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	sess := entity.SessionFixtures.Pointer("alice")
	recordEmptyArchive(c, sess, 1, 1, 1)

	log := activitytest.Start(t)
	recordEmptyArchive(c, sess, 3, 3, 7)
	e := log.One(activity.ChannelDelete, activity.ActionEmptyArchive)
	assert.Equal(t, []any{"alice", "succeeded", 3.0, 3.0, 7.0}, []any{e.UserName, e.Outcome, e.Values["found"], e.Values["count"], e.Values["files"]})
	recordEmptyArchive(c, sess, 3, 2, 5)
	assert.Equal(t, "failed", log.One(activity.ChannelDelete, activity.ActionEmptyArchive).Outcome)
}
