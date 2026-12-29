package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// BatchLabelsDelete deletes multiple labels.
//
//	@Summary	deletes multiple labels
//	@Id			BatchLabelsDelete
//	@Tags		Labels
//	@Accept		json
//	@Produce	json
//	@Success	200						{object}	i18n.Response
//	@Failure	400,401,403,413,429,500	{object}	i18n.Response
//	@Param		labels					body		form.Selection	true	"Label Selection"
//	@Router		/api/v1/batch/labels/delete [post]
func BatchLabelsDelete(router *gin.RouterGroup) {
	router.POST("/batch/labels/delete", func(c *gin.Context) {
		s := Auth(c, acl.ResourceLabels, acl.ActionDelete)

		if s.Abort(c) {
			return
		}

		var frm form.Selection

		LimitRequestBodyBytes(c, MaxSelectionRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		// Each entry of a field counts and acts once.
		frm = frm.Unique()

		// A selection holds at most form.MaxSelectionItems different entries.
		if frm.Items() > form.MaxSelectionItems {
			AbortBadRequest(c, form.ErrTooManyItems)
			return
		}

		if len(frm.Labels) == 0 {
			log.Error("no labels selected")
			Abort(c, http.StatusBadRequest, i18n.ErrNoLabelsSelected)
			return
		}

		log.Infof("labels: deleting %s", clean.Log(frm.String()))

		var labels entity.Labels

		if err := entity.Db().Where("label_uid IN (?)", frm.Labels).Find(&labels).Error; err != nil {
			Error(c, http.StatusInternalServerError, err, i18n.ErrDeleteFailed)
			return
		}

		labelUIDs := make([]string, 0, len(labels))

		for i := range labels {
			labelUIDs = append(labelUIDs, labels[i].LabelUID)
		}

		changed := trackItems(c, s, activity.ChannelLabel, labelUIDs...)
		defer recordItems(c, changed)

		deleted := make([]string, 0, len(labels))

		for _, label := range labels {
			if err := label.Delete(); err != nil {
				logErr("labels", err)
			} else {
				deleted = append(deleted, label.LabelUID)
			}
		}

		UpdateClientConfig()

		if len(deleted) > 0 {
			event.EntitiesDeleted("labels", deleted)
		}

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgLabelsDeleted))
	})
}
