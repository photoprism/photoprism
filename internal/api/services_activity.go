package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// recordServiceUpload records which pictures a user sends to a remote service. The files are queued, so the outcome does
// not tell whether each transfer succeeded.
func recordServiceUpload(c *gin.Context, s *entity.Session, service *entity.Service, folder string, files []entity.File) {
	if !activity.Enabled() || len(files) == 0 {
		return
	}

	e := NewActivity(c, s, activity.ChannelService, activity.ActionUpload)
	e.Outcome, e.Status = status.Granted, http.StatusOK

	// The URL of the service can contain credentials.
	e.Data["service"], e.Data["serviceId"], e.Data["folder"] = service.AccName, service.ID, folder

	content := &archiveContent{}

	for i := range files {
		content.Add(&files[i])
	}

	e.Data["count"], e.Data["files"] = content.count, content.names
	e.Targets = append(e.Targets, content.targets...)

	activity.Record(e)
}
