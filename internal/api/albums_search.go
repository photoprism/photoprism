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
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/txt"
)

// SearchAlbums finds albums and returns them as JSON.
//
//	@Summary	finds albums and returns them as JSON
//	@Id			SearchAlbums
//	@Tags		Albums
//	@Produce	json
//	@Success	200			{object}	search.AlbumResults
//	@Header		200			{number}	X-Count		"The actual number of albums returned"
//	@Header		200			{number}	X-Limit		"The limit of the number of albums to be returned"
//	@Header		200			{number}	X-Offset	"The offset that was used"
//	@Failure	400,404		{object}	i18n.Response
//	@Param		count		query		int		true	"maximum number of results"	minimum(1)	maximum(100000)
//	@Param		offset		query		int		false	"search result offset"		minimum(0)	maximum(100000)
//	@Param		order		query		string	false	"sort order, optionally with an -asc or -desc suffix: favorites, name, added, edited, newest, oldest, moment, count, place, path, category, slug"
//	@Param		reverse		query		bool	false	"reverses a sort order without a direction suffix, except for relevance"
//	@Param		q			query		string	false	"search query, matches album titles and locations"
//	@Param		uid			query		string	false	"album uids (separate with |)"
//	@Param		type		query		string	false	"album types: album, folder, moment, month, state (separate with |)"
//	@Param		category	query		string	false	"album categories (separate with |)"
//	@Param		location	query		string	false	"album locations (separate with |)"
//	@Param		year		query		string	false	"years (separate with |)"
//	@Param		month		query		string	false	"months, 1-12 (separate with |)"
//	@Param		day			query		string	false	"days of the month, 1-31 (separate with |)"
//	@Param		favorite	query		bool	false	"favorites only"
//	@Param		public		query		bool	false	"excludes private albums"
//	@Router		/api/v1/albums [get]
func SearchAlbums(router *gin.RouterGroup) {
	router.GET("/albums", func(c *gin.Context) {
		s := AuthAny(c, acl.ResourceAlbums, acl.Permissions{acl.ActionSearch, acl.ActionView, acl.AccessShared})

		// Abort if permission is not granted.
		if s.Abort(c) {
			return
		}

		var err error
		var frm form.SearchAlbums

		// Abort if request params are invalid.
		if err = c.MustBindWith(&frm, binding.Form); err != nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", "albums", "search", "form invalid", status.Error(err)}, s.RefID)
			AbortBadRequest(c, err)
			return
		}

		// Apply the feature settings.
		search.ApplyAlbumFeatures(&frm, get.Config().Settings().Features.Private)

		// Find matching albums.
		result, err := search.UserAlbums(frm, s)

		// Ok?
		if err != nil {
			event.AuditWarn([]string{ClientIP(c), "session %s", "albums", "search", status.Error(err)}, s.RefID)
			c.AbortWithStatusJSON(400, gin.H{"error": txt.UpperFirst(err.Error())})
			return
		}

		AddCountHeader(c, len(result))
		AddLimitHeader(c, frm.Count)
		AddOffsetHeader(c, frm.Offset)
		AddTokenHeaders(c, s)

		// Return as JSON.
		c.JSON(http.StatusOK, result)
	})
}
