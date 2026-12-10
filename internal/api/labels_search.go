package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/txt"
)

// SearchLabels finds and returns labels as JSON.
//
//	@Summary	finds and returns labels as JSON
//	@Id			SearchLabels
//	@Tags		Labels
//	@Produce	json
//	@Success	200				{array}		search.Label
//	@Header		200				{number}	X-Count		"The actual number of labels returned"
//	@Header		200				{number}	X-Limit		"The limit of the number of labels to be returned"
//	@Header		200				{number}	X-Offset	"The offset that was used"
//	@Failure	401,429,403,400	{object}	i18n.Response
//	@Param		count			query		int		true	"maximum number of results"	minimum(1)	maximum(100000)
//	@Param		offset			query		int		false	"search result offset"		minimum(0)	maximum(100000)
//	@Param		all				query		bool	false	"show all"
//	@Param		q				query		string	false	"search query"
//	@Param		order			query		string	false	"sort order, optionally with an -asc or -desc suffix: relevance, slug, count"
//	@Param		reverse			query		bool	false	"reverses a sort order without a direction suffix, except for relevance"
//	@Router		/api/v1/labels  [get]
func SearchLabels(router *gin.RouterGroup) {
	router.GET("/labels", func(c *gin.Context) {
		s := Auth(c, acl.ResourceLabels, acl.ActionSearch)

		if s.Abort(c) {
			return
		}

		var frm form.SearchLabels

		err := c.MustBindWith(&frm, binding.Form)

		if err != nil {
			AbortBadRequest(c, err)
			return
		}

		// Update precalculated photo counts if needed.
		if err = entity.UpdateLabelCountsIfNeeded(); err != nil {
			log.Warnf("labels: could not update photo counts (%s)", err)
		}

		// Search matching labels.
		result, err := search.UserLabels(frm, s)

		if err != nil {
			c.AbortWithStatusJSON(400, gin.H{"error": txt.UpperFirst(err.Error())})
			return
		}

		AddCountHeader(c, len(result))
		AddLimitHeader(c, frm.Count)
		AddOffsetHeader(c, frm.Offset)
		AddTokenHeaders(c, s)

		c.JSON(http.StatusOK, result)
	})
}
