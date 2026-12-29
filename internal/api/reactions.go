package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/react"
)

// LikePhoto flags a photo as favorite.
//
//	@Summary	flags a photo as favorite
//	@Id			LikePhoto
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200				{object}	gin.H
//	@Failure	401,403,404,500	{object}	i18n.Response
//	@Param		uid				path		string	true	"photo uid"
//	@Router		/api/v1/photos/{uid}/like [post]
func LikePhoto(router *gin.RouterGroup) {
	router.POST("/photos/:uid/like", func(c *gin.Context) {
		s := AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionUpdate, acl.ActionReact})

		if s.Abort(c) {
			return
		}

		id := clean.UID(c.Param("uid"))

		// Limit access to pictures within the session's shared scope, consistent with GetPhoto.
		// Pictures outside the scope are reported as not found.
		if visible, vErr := search.PhotoVisibleToSession(id, s); vErr != nil || !visible {
			AbortEntityNotFound(c)
			return
		}

		m, err := query.PhotoByUID(id)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		if get.Config().Develop() && s.HasUser() && s.Grants(acl.ResourcePhotos, acl.ActionReact) {
			logWarn("react", m.React(s.GetUser(), react.Find("love")))
		}

		if s.HasUser() && s.Grants(acl.ResourcePhotos, acl.ActionUpdate) {
			record := recordPhotos(c, trackPhotos(c, s, photoprism.PhotoDetails, id), activity.ActionPhoto)
			defer record()

			err = m.SetFavorite(true)

			if err != nil {
				log.Errorf("photo: %s", err.Error())
				AbortSaveFailed(c)
				return
			}

			record()

			SaveSidecarYaml(&m)
			PublishPhotoEvent(StatusUpdated, id)
		}

		// Reduce the response to what the session is entitled to see; shared-only sessions get a
		// reduced view (full-access sessions are unaffected).
		m.RedactForSession(s)

		c.JSON(http.StatusOK, gin.H{"photo": m})
	})
}

// DislikePhoto removes the favorite flags from a photo.
//
//	@Summary	removes the favorite flags from a photo
//	@Id			DislikePhoto
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200				{object}	gin.H
//	@Failure	401,403,404,500	{object}	i18n.Response
//	@Param		uid				path		string	true	"photo uid"
//	@Router		/api/v1/photos/{uid}/like [delete]
func DislikePhoto(router *gin.RouterGroup) {
	router.DELETE("/photos/:uid/like", func(c *gin.Context) {
		s := AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionUpdate, acl.ActionReact})

		if s.Abort(c) {
			return
		}

		id := clean.UID(c.Param("uid"))

		// Limit access to pictures within the session's shared scope, consistent with GetPhoto.
		// Pictures outside the scope are reported as not found.
		if visible, vErr := search.PhotoVisibleToSession(id, s); vErr != nil || !visible {
			AbortEntityNotFound(c)
			return
		}

		m, err := query.PhotoByUID(id)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		if get.Config().Develop() && s.HasUser() && s.Grants(acl.ResourcePhotos, acl.ActionReact) {
			logWarn("react", m.UnReact(s.GetUser()))
		}

		if s.HasUser() && s.Grants(acl.ResourcePhotos, acl.ActionUpdate) {
			record := recordPhotos(c, trackPhotos(c, s, photoprism.PhotoDetails, id), activity.ActionPhoto)
			defer record()

			err = m.SetFavorite(false)

			if err != nil {
				log.Errorf("photo: %s", err.Error())
				AbortSaveFailed(c)
				return
			}

			record()

			SaveSidecarYaml(&m)
			PublishPhotoEvent(StatusUpdated, id)
		}

		// Reduce the response to what the session is entitled to see; shared-only sessions get a
		// reduced view (full-access sessions are unaffected).
		m.RedactForSession(s)

		c.JSON(http.StatusOK, gin.H{"photo": m})
	})
}
