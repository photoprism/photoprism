package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// searchPhotosForm checks authorization and parses the photo search request.
func searchPhotosForm(c *gin.Context) (frm form.SearchPhotos, s *entity.Session, err error) {
	s = AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionSearch, acl.ActionView, acl.AccessShared})

	// Abort if permission is not granted.
	if s.Abort(c) {
		return frm, s, i18n.Error(i18n.ErrForbidden)
	}

	// Abort if request params are invalid.
	if err = c.MustBindWith(&frm, binding.Form); err != nil {
		event.AuditWarn([]string{ClientIP(c), "session %s", string(acl.ResourcePhotos), "form invalid", status.Error(err)}, s.RefID)
		AbortBadRequest(c, err)
		return frm, s, err
	}

	// Apply the feature settings.
	features := get.Config().Settings().Features
	search.ApplyPhotoFeatures(&frm, s, features.Private, features.Review)

	return frm, s, nil
}

// SearchPhotos finds pictures and returns them as JSON.
//
//	@Summary		finds pictures and returns them as JSON
//	@Description	For more information see:
//	@Description	- https://docs.photoprism.app/developer-guide/api/search/#get-apiv1photos
//	@Id				SearchPhotos
//	@Tags			Photos
//	@Produce		json
//	@Success		200					{object}	search.PhotoResults
//	@Header			200					{number}	X-Count		"The actual number of files returned"
//	@Header			200					{number}	X-Limit		"The limit of the number of files to be returned"
//	@Header			200					{number}	X-Offset	"The offset that was used"
//	@Failure		400,401,403,404,429	{object}	i18n.Response
//	@Param			count				query		int		true	"maximum number of files"	minimum(1)	maximum(100000)
//	@Param			offset				query		int		false	"file offset"				minimum(0)	maximum(100000)
//	@Param			order				query		string	false	"sort order, optionally with an -asc or -desc suffix: name, title, added, imported, edited, updated, updated_at, archived, newest, oldest, size, similar, random, duration, relevance"
//	@Param			reverse				query		bool	false	"reverses a sort order without a direction suffix, except for relevance and random"
//	@Param			merged				query		bool	false	"groups consecutive files that belong to the same photo"
//	@Param			public				query		bool	false	"excludes private pictures"
//	@Param			quality				query		int		false	"minimum quality score (1-7)"	Enums(0, 1, 2, 3, 4, 5, 6, 7)
//	@Param			q					query		string	false	"search query"
//	@Param			s					query		string	false	"album uid"
//	@Param			path				query		string	false	"photo path"
//	@Param			video				query		bool	false	"is type video"
//	@Router			/api/v1/photos [get]
func SearchPhotos(router *gin.RouterGroup) {
	router.GET("/photos", func(c *gin.Context) {
		f, s, err := searchPhotosForm(c)

		// Abort if authorization or form are invalid.
		if err != nil {
			return
		}

		// Find matching pictures.
		result, count, err := search.UserPhotos(f, s)

		// Ok?
		if err != nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", string(acl.ResourcePhotos), "search", status.Error(err)}, s.RefID)
			AbortBadRequest(c, err)
			return
		}

		// Add response headers.
		AddCountHeader(c, count)
		AddLimitHeader(c, f.Count)
		AddOffsetHeader(c, f.Offset)
		AddTokenHeaders(c, s)

		// Return as JSON.
		c.JSON(http.StatusOK, result)
	})
}

// SearchPhotosView finds pictures and returns a viewer-formatted JSON result for the lightbox.
//
//	@Summary		finds pictures and returns a viewer-formatted JSON result for the lightbox
//	@Description	Returns search results formatted for the photo viewer (lightbox) in the web UI,
//	@Description	including resolved content URLs and preview/download tokens.
//	@Description	For more information see:
//	@Description	- https://docs.photoprism.app/developer-guide/api/search/#get-apiv1photos
//	@Id				SearchPhotosView
//	@Tags			Photos
//	@Produce		json
//	@Success		200					{object}	viewer.Results
//	@Header			200					{number}	X-Count		"The actual number of files returned"
//	@Header			200					{number}	X-Limit		"The limit of the number of files to be returned"
//	@Header			200					{number}	X-Offset	"The offset that was used"
//	@Failure		400,401,403,404,429	{object}	i18n.Response
//	@Param			count				query		int		true	"maximum number of files"	minimum(1)	maximum(100000)
//	@Param			offset				query		int		false	"file offset"				minimum(0)	maximum(100000)
//	@Param			order				query		string	false	"sort order, optionally with an -asc or -desc suffix: name, title, added, imported, edited, updated, updated_at, archived, newest, oldest, size, similar, random, duration, relevance"
//	@Param			reverse				query		bool	false	"reverses a sort order without a direction suffix, except for relevance and random"
//	@Param			merged				query		bool	false	"groups consecutive files that belong to the same photo"
//	@Param			public				query		bool	false	"excludes private pictures"
//	@Param			quality				query		int		false	"minimum quality score (1-7)"	Enums(0, 1, 2, 3, 4, 5, 6, 7)
//	@Param			q					query		string	false	"search query"
//	@Param			s					query		string	false	"album uid"
//	@Param			path				query		string	false	"photo path"
//	@Param			video				query		bool	false	"is type video"
//	@Router			/api/v1/photos/view [get]
func SearchPhotosView(router *gin.RouterGroup) {
	router.GET("/photos/view", func(c *gin.Context) {
		f, s, err := searchPhotosForm(c)

		// Abort if authorization or form are invalid.
		if err != nil {
			return
		}

		conf := get.Config()

		result, count, err := search.UserPhotosViewerResults(f, s, SessionContentUri(s), conf.ApiUri(), SessionPreviewToken(s), SessionDownloadToken(s))

		if err != nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", string(acl.ResourcePhotos), "view", status.Error(err)}, s.RefID)
			AbortBadRequest(c, err)
			return
		}

		// Add response headers.
		AddCountHeader(c, count)
		AddLimitHeader(c, f.Count)
		AddOffsetHeader(c, f.Offset)
		AddTokenHeaders(c, s)

		// Return as JSON.
		c.JSON(http.StatusOK, result)
	})
}
