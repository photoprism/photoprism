package api

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

// TestRecordServiceUpload checks that the pictures which are queued for a remote service are recorded.
func TestRecordServiceUpload(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	admin := AuthenticateAdmin(app, router)
	UploadToService(router)

	file := entity.FileFixtures.Get("exampleFileName.jpg")
	CreateTestOriginal(t, &file)

	// The worker does not transfer files to a service that is not used for sharing.
	service := entity.Service{AccName: "Activity Service", AccURL: "http://user:secret-1@127.0.0.1:9/dav/", AccType: "webdav", AccUser: "user", AccPass: "secret-2", AccShare: false} //nolint:gosec // Illustrative credentials.
	require.NoError(t, entity.UnscopedDb().Create(&service).Error)
	t.Cleanup(func() {
		entity.UnscopedDb().Where("service_id = ?", service.ID).Delete(&entity.FileShare{})
		entity.UnscopedDb().Unscoped().Delete(&service)
	})

	// upload sends the picture to the service.
	upload := func(t *testing.T) {
		w := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/services/"+strconv.Itoa(int(service.ID))+"/upload", `{"folder": "/Activity", "selection": {"photos": ["`+file.PhotoUID+`"]}}`, admin)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), file.FileUID)
	}

	log := activitytest.Start(t)

	t.Run("Success", func(t *testing.T) {
		upload(t)
		e := log.One(activity.ChannelService, activity.ActionUpload)
		assert.Equal(t, []any{"admin", "granted", service.AccName, "/Activity", 1.0}, []any{e.UserName, e.Outcome, e.Values["service"], e.Values["folder"], e.Values["count"]})
		assert.Contains(t, e.Targets, file.PhotoUID)
		assert.Len(t, e.Values["files"], 1)
		assert.NotContains(t, e.JSON(), "secret-")
		assert.NotContains(t, e.JSON(), "127.0.0.1:9")
	})
	t.Run("AlreadySent", func(t *testing.T) {
		require.NoError(t, entity.UnscopedDb().Model(&entity.FileShare{}).Where("service_id = ?", service.ID).UpdateColumn("status", entity.FileShareShared).Error)
		upload(t)
		assert.Empty(t, log.Events(), "nothing was queued")
	})
}
