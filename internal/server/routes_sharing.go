package server

import (
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/api"
	"github.com/photoprism/photoprism/internal/config"
)

// registerSharingRoutes adds routes for link sharing, except on a Portal, which has no albums to share.
func registerSharingRoutes(router *gin.Engine, conf *config.Config) {
	// Return if the web user interface is disabled or the node is a Portal.
	if conf.DisableFrontend() || conf.Portal() {
		return
	}

	s := router.Group(conf.BaseUri("/s"))
	{
		api.ShareToken(s)
		api.ShareTokenShared(s)
		api.SharePreview(s)
	}
}
