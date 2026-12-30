package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// linkForm returns the settings of a share link that are compared to record changes.
func linkForm(link *entity.Link) form.Link {
	return form.Link{ShareSlug: link.ShareSlug, LinkToken: link.LinkToken, LinkExpires: link.LinkExpires, MaxViews: link.MaxViews}
}

// recordLink records that a share link was created, updated, or deleted. The settings before are ignored if it was
// deleted. An update that changes nothing is not recorded.
func recordLink(c *gin.Context, s *entity.Session, action activity.Action, link *entity.Link, before form.Link) {
	if !activity.Enabled() || link == nil {
		return
	}

	var diff changes.Changes
	var err error

	if action != activity.ActionDelete {
		if diff, err = changes.Compare(before, linkForm(link), form.LinkFields); err != nil {
			event.SystemError([]string{"audit", "compare link %s", status.Error(err)}, clean.Log(link.LinkUID))
		}
	}

	if action == activity.ActionUpdate && len(diff) == 0 {
		return
	}

	data := map[string]any{"slug": link.ShareSlug}

	// The title stays readable once the album or the link is gone.
	if album, albumErr := entity.CachedAlbumByUID(link.ShareUID); albumErr == nil {
		data["title"] = album.AlbumTitle
	}

	activity.Record(photoprism.AddFileNames(activity.Entry{
		Actor:    ActivityActor(c, s),
		OwnerUID: link.CreatedBy,
		Channel:  activity.ChannelLink,
		Action:   action,
		Outcome:  status.Succeeded,
		Status:   http.StatusOK,
		Data:     data,
		Targets:  []activity.Target{{UID: link.LinkUID, Changes: diff}, {UID: link.ShareUID}},
	}))
}
