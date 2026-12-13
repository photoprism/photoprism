package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

// RespondSearchUsers binds the user search query, finds the matching accounts and sends them with the
// pagination headers. An auth_id filter matches accounts of exactly the configured OIDC issuer or of no recorded
// issuer, and of any issuer if none is configured.
// Callers authorize the request and pass the session they authorized.
func RespondSearchUsers(c *gin.Context, s *entity.Session) {
	if s == nil {
		AbortUnauthorized(c)
		return
	} else if s.Abort(c) {
		return
	}

	var f form.SearchUsers

	if err := c.MustBindWith(&f, binding.Form); err != nil {
		AbortBadRequest(c, err)
		return
	}

	f.AuthIssuer = get.Config().OIDCUri().String()
	result, err := search.Users(f)

	if err != nil {
		AbortBadRequest(c, err)
		return
	}

	AddLimitHeader(c, f.Count)
	AddOffsetHeader(c, f.Offset)

	c.JSON(http.StatusOK, result)
}
