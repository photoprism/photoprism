package api

import (
	"net/http"
	"path"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// shareBootstrapConfig clears the values the sharing bootstrap page does not use itself.
// The page only redeems the share token and redirects; clients receive their session tokens and the
// remaining values from the client config endpoint once the session exists.
func shareBootstrapConfig(cfg *config.ClientConfig) *config.ClientConfig {
	cfg.PreviewToken = ""
	cfg.DownloadToken = ""
	cfg.MapKey = ""
	cfg.Customer = ""

	return cfg
}

// ShareToken creates a session using the specified share token and renders the generic sharing bootstrap page.
//
//	@Summary	creates a session using the specified share token and renders the generic sharing bootstrap page
//	@Id			ShareToken
//	@Tags		Sharing
//	@Produce	text/html
//	@Param		token	path		string	true	"Share token"
//	@Success	200		{string}	string	"Rendered HTML page"
//	@Failure	307		{string}	string	"Redirect to the base site when the token is invalid"
//	@Router		/s/{token} [get]
func ShareToken(router *gin.RouterGroup) {
	router.GET("/:token", func(c *gin.Context) {
		conf := get.Config()

		token := clean.ShareToken(c.Param("token"))

		if shareDisabled(c, conf.BaseUri("")) {
			return
		}

		r := shareRequest(c, conf.BaseUri(""))

		if r == nil {
			return
		}

		links := entity.FindRedeemableLinksByToken(token, "")

		if len(links) == 0 {
			event.AuditDebug([]string{ClientIP(c), "share", "invalid token", status.Denied})
			c.Redirect(http.StatusTemporaryRedirect, conf.BaseUri(""))
			return
		}

		r.Success()

		clientConfig := shareBootstrapConfig(conf.ClientShare())
		clientConfig.SiteUrl += path.Join("s", token)

		uri := conf.FrontendUri("/albums")
		c.HTML(http.StatusOK, "share.gohtml", gin.H{"shared": gin.H{"token": token, "uri": uri}, "config": clientConfig})
	})
}

// ShareTokenShared creates a session with the specified share token and redirects to the shared content.
//
//	@Summary	creates a session with the specified share token and redirects to the shared content
//	@Id			ShareTokenShared
//	@Tags		Sharing
//	@Produce	text/html
//	@Param		token	path		string	true	"Share token"
//	@Param		shared	path		string	true	"Shared resource UID"
//	@Success	200		{string}	string	"Rendered HTML page"
//	@Failure	307		{string}	string	"Redirect to the base site when the token is invalid"
//	@Router		/s/{token}/{shared} [get]
func ShareTokenShared(router *gin.RouterGroup) {
	router.GET("/:token/:shared", func(c *gin.Context) {
		conf := get.Config()

		token := clean.ShareToken(c.Param("token"))
		shared := clean.Token(c.Param("shared"))

		if shareDisabled(c, conf.BaseUri("")) {
			return
		}

		r := shareRequest(c, conf.BaseUri(""))

		if r == nil {
			return
		}

		links := entity.FindRedeemableLinksByToken(token, shared)

		if len(links) < 1 {
			event.AuditDebug([]string{ClientIP(c), "share", "invalid token or slug", status.Denied})
			c.Redirect(http.StatusTemporaryRedirect, conf.BaseUri(""))
			return
		}

		r.Success()

		uid := links[0].ShareUID
		clientConfig := shareBootstrapConfig(conf.ClientShare())
		clientConfig.SiteUrl += path.Join("s", token, uid)
		clientConfig.SitePreview = clientConfig.SiteUrl + "/preview"

		if a, err := query.AlbumByUID(uid); err == nil {
			clientConfig.SiteCaption = a.AlbumTitle

			if a.AlbumDescription != "" {
				clientConfig.SiteDescription = a.AlbumDescription
			}
		}

		uri := conf.FrontendUri(path.Join("/albums", uid, "view"))

		c.HTML(http.StatusOK, "share.gohtml", gin.H{"shared": gin.H{"token": token, "uri": uri}, "config": clientConfig})
	})
}

// shareDisabled redirects to location like an unknown share link and returns true if sharing is disabled.
func shareDisabled(c *gin.Context, location string) bool {
	if featureShare.Enabled() {
		return false
	}

	log.Debugf("share: sharing is disabled")
	c.Redirect(http.StatusTemporaryRedirect, location)

	return true
}

// shareRateLimitWarn lets the first share page refusal over the budget, and then one per minute for all
// addresses together, be audited as a warning, and the others at debug level.
var shareRateLimitWarn = &rate.Sometimes{Interval: time.Minute}

// shareRequest takes a token from the client's limiter.Authorize budget for a link lookup, which the caller returns
// with Success for a valid link. If the budget is used up, it redirects to location like an unknown link and returns nil.
func shareRequest(c *gin.Context, location string) *limiter.Request {
	if r := limiter.Authorize.Request(ClientIP(c)); r.Allow() {
		return r
	}

	event.AuditWarnSometimes(shareRateLimitWarn, []string{ClientIP(c), "share", status.RateLimited})
	c.Redirect(http.StatusTemporaryRedirect, location)

	return nil
}
