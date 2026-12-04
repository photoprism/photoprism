package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/txt"
)

// GetMomentsTime returns monthly albums as JSON. It is deprecated in its current form and available only with
// experimental features enabled; a future release may replace it with a properly supported timeline endpoint.
//
//	@Summary		returns monthly albums as JSON
//	@Description	Deprecated in its current form and available only with experimental features enabled.
//	@Deprecated
//	@Id				GetMomentsTime
//	@Tags			Albums
//	@Produce		json
//	@Success		200				{array}		query.Moment
//	@Failure		401,403,429,500	{object}	i18n.Response
//	@Router			/api/v1/moments/time [get]
func GetMomentsTime(router *gin.RouterGroup) {
	router.GET("/moments/time", func(c *gin.Context) {
		// Monthly counts cover the whole library, so shared-only access is not sufficient.
		s := AuthAccess(c, acl.ResourceCalendar, acl.ActionSearch, acl.Permissions{acl.AccessAll, acl.AccessLibrary})

		if s.Abort(c) {
			return
		}

		conf := get.Config()

		if !conf.Experimental() {
			AbortFeatureDisabled(c)
			return
		}

		// Leave out private pictures if the feature is enabled or the session may not see them.
		public := conf.Settings().Features.Private || s.Denies(acl.ResourcePhotos, acl.AccessPrivate)

		result, err := query.MomentsTime(1, public)

		if err != nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": txt.UpperFirst(err.Error())})
			return
		}

		c.JSON(http.StatusOK, result)
	})
}
