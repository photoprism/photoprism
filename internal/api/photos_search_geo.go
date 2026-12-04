package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/txt"
)

// SearchGeo finds photos and returns results as JSON, so they can be displayed on a map or in a viewer.
// See form.SearchPhotosGeo for supported search params and data types.
//
//	@Summary	finds photos and returns results as JSON, so they can be displayed on a map or in a viewer
//	@Id			SearchGeo
//	@Tags		Photos
//	@Produce	json
//	@Success	200				{object}	search.GeoResults
//	@Header		200				{number}	X-Count		"The actual number of files returned"
//	@Header		200				{number}	X-Limit		"The limit of the number of files to be returned"
//	@Header		200				{number}	X-Offset	"The offset that was used"
//	@Failure	400,401,403,404	{object}	i18n.Response
//	@Param		count			query		int		true	"maximum number of files"	minimum(1)	maximum(100000)
//	@Param		offset			query		int		false	"file offset"				minimum(0)	maximum(100000)
//	@Param		public			query		bool	false	"excludes private pictures"
//	@Param		quality			query		int		true	"minimum quality score (1-7)"	Enums(0, 1, 2, 3, 4, 5, 6, 7)
//	@Param		q				query		string	false	"search query"
//	@Param		s				query		string	false	"album uid"
//	@Param		path			query		string	false	"photo path"
//	@Param		video			query		bool	false	"is type video"
//	@Router		/api/v1/geo [get]
func SearchGeo(router *gin.RouterGroup) {
	handler := func(c *gin.Context) {
		s := AuthAny(c, acl.ResourcePlaces, acl.Permissions{acl.ActionSearch, acl.ActionView, acl.AccessShared})

		// Abort if permission is not granted.
		if s.Abort(c) {
			return
		}

		var err error
		var frm form.SearchPhotosGeo

		// Abort if request params are invalid.
		if err = c.MustBindWith(&frm, binding.Form); err != nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", string(acl.ResourcePlaces), "form invalid", status.Error(err)}, s.RefID)
			AbortBadRequest(c, err)
			return
		}

		conf := get.Config()
		settings := conf.Settings()

		// Ignore private flag if feature is disabled.
		if !settings.Features.Private {
			frm.Public = false
		}

		// Ignore private flag if feature is disabled.
		if frm.Scope == "" &&
			settings.Features.Review &&
			s.Denies(acl.ResourcePhotos, acl.ActionManage) {
			frm.Quality = 3
		}

		// Find matching pictures.
		view := clean.Token(c.Param("format")) == "view"
		var photos search.GeoResults
		if view {
			photos, err = search.UserPhotosGeoViewer(frm, s)
		} else {
			photos, err = search.UserPhotosGeo(frm, s)
		}

		// Ok?
		if err != nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", string(acl.ResourcePlaces), "search", status.Error(err)}, s.RefID)
			AbortBadRequest(c, err)
			return
		}

		// Add response headers.
		AddCountHeader(c, len(photos))
		AddLimitHeader(c, frm.Count)
		AddOffsetHeader(c, frm.Offset)
		AddTokenHeaders(c, s)

		var resp []byte

		// Render JSON response.
		if view {
			resp, err = photos.ViewerJSON(SessionContentUri(s), conf.ApiUri(), SessionPreviewToken(s), SessionDownloadToken(s))
		} else {
			resp, err = photos.GeoJSON()
		}

		if err != nil {
			c.AbortWithStatusJSON(400, gin.H{"error": txt.UpperFirst(err.Error())})
			return
		}

		c.Data(http.StatusOK, header.ContentTypeJsonUtf8, resp)
	}

	// Register route handlers.
	router.GET("/geo", handler)
	router.GET("/geo/:format", handler)
}
