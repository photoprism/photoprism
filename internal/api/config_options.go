package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// GetConfigOptions returns backend config options.
//
//	@Summary	returns backend config options
//	@Id			GetConfigOptions
//	@Tags		Config, Settings
//	@Produce	json
//	@Success	200			{object}	config.Options
//	@Failure	401,403,429	{object}	i18n.Response
//	@Router		/api/v1/config/options [get]
func GetConfigOptions(router *gin.RouterGroup) {
	router.GET("/config/options", func(c *gin.Context) {
		s := AuthAccess(c, acl.ResourceConfig, acl.ActionView, acl.Permissions{acl.AccessAll})
		conf := get.Config()

		// Abort if permission is not granted.
		if s.Invalid() || conf.Public() || conf.DisableSettings() {
			AbortForbidden(c)
			return
		}

		c.JSON(http.StatusOK, conf.RedactedOptions())
	})
}

// SaveConfigOptions updates backend config options.
//
//	@Summary	updates backend config options
//	@Id			SaveConfigOptions
//	@Tags		Config, Settings
//	@Accept		json
//	@Produce	json
//	@Success	200						{object}	config.Options
//	@Failure	400,401,403,413,429,500	{object}	i18n.Response
//	@Param		options					body		config.Options	true	"properties to be updated (only submit values that should be changed)"
//	@Router		/api/v1/config/options [post]
func SaveConfigOptions(router *gin.RouterGroup) {
	router.POST("/config/options", func(c *gin.Context) {
		s := Auth(c, acl.ResourceConfig, acl.ActionManage)
		conf := get.Config()

		if s.Invalid() || conf.Public() || conf.DisableSettings() {
			AbortForbidden(c)
			recordConfigDenied(c, activity.ActionOptions)
			return
		}

		changed := trackConfig(activity.ActionOptions, conf.StoredOptions)
		defer func() { changed.record(c, s) }()

		v := make(entity.Values)

		LimitRequestBodyBytes(c, MaxSettingsRequestBytes)

		if err := c.BindJSON(&v); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		// Only options the API returns may be set through it.
		if removed := config.RemoveUnsupportedOptionValues(v); len(removed) > 0 {
			log.Debugf("config: ignored %s in options update", clean.LogNames(removed))
		}

		// A value returned redacted and sent back unchanged sets nothing.
		if removed := conf.RemoveRedactedOptionValues(v); len(removed) > 0 {
			log.Debugf("config: ignored unchanged %s in options update", clean.LogNames(removed))
		}

		if _, err := conf.SaveOptionsPatch(v); err != nil {
			// A value that does not fit the option it sets is the request's fault, not the server's.
			if errors.Is(err, config.ErrInvalidOptionValue) {
				AbortBadRequest(c, err)
				return
			} else if errors.Is(err, config.ErrOptionsTooLarge) {
				log.Warnf("config: options not saved because the options file would exceed its size limit")
				AbortRequestTooLarge(c, i18n.ErrFileTooLarge)
				return
			}

			log.Errorf("config: failed saving options patch (%s)", clean.Error(err))
			AbortSaveFailed(c)
			return
		}

		// Set the restart flag even for an empty patch, so that admins can restart
		// from the web UI without access to the server.
		mutex.Restart.Store(true)

		// Update package defaults.
		conf.Propagate()

		// Flush session cache and update client config.
		entity.FlushSessionCache()
		UpdateClientConfig()

		// Return updated config options.
		c.JSON(http.StatusOK, conf.RedactedOptions())
	})
}
