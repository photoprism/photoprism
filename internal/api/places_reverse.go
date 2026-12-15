package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/service/hub/places"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/geo"
	"github.com/photoprism/photoprism/pkg/txt"
)

// placesReverseError limits the error lines about failed reverse lookups to one per interval.
var placesReverseError = &rate.Sometimes{Interval: event.RateLimitWarnInterval}

// GetPlacesReverse returns location details for the specified coordinates.
//
// GET /api/v1/places/reverse?lat=12.444526469291622&lng=-69.94435584903263
//
//	@Summary	returns location details for the specified coordinates
//	@Id			GetPlacesReverse
//	@Tags		Places
//	@Produce	json
//	@Param		lat		query		string	true	"Latitude"
//	@Param		lng		query		string	true	"Longitude"
//	@Param		locale	query		string	false	"Locale"
//	@Success	200		{object}	places.Location
//	@Failure	400		{object}	gin.H	"Missing or invalid latitude or longitude"
//	@Failure	401		{object}	i18n.Response
//	@Failure	429		{object}	i18n.Response
//	@Failure	500		{object}	i18n.Response
//	@Router		/api/v1/places/reverse [get]
func GetPlacesReverse(router *gin.RouterGroup) {
	handler := func(c *gin.Context) {
		// Allow request if user is allowed to search places.
		s := AuthAny(c, acl.ResourcePlaces, acl.Permissions{acl.ActionSearch, acl.ActionView, acl.ActionUse})

		// Abort if permission is not granted.
		if s.Abort(c) {
			return
		}

		// Abort if geocoding is disabled.
		conf := get.Config()

		if conf.DisablePlaces() {
			AbortFeatureDisabled(c)
			return
		}

		// Get latitude, longitude, and locale from query parameters; a coordinate that parses to zero counts as missing.
		var lat, lng string

		lat = txt.Numeric(c.Query("lat"))
		latF := txt.Float64(lat)

		if latF == 0 {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "missing latitude"})
			return
		} else if latF < geo.LatitudeMin || latF > geo.LatitudeMax {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid latitude"})
			return
		}

		if lng = txt.Numeric(c.Query("lng")); lng == "" {
			lng = txt.Numeric(c.Query("lon"))
		}

		// Wrap the longitude into -180..180, as for a map click on a repeated world copy.
		_, lngF := meta.NormalizeGPS(latF, txt.Float64(lng))

		if lngF == 0 {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "missing longitude"})
			return
		}

		locale := clean.WebLocale(c.Query("locale"), conf.PlacesLocale())

		// Refuse the lookup if the client network is over the places rate limit.
		if clientIp := ClientIP(c); !limiter.Places.Allow(clientIp) {
			event.RateLimitExceeded(clientIp, "places reverse")
			limiter.AbortJSON(c)
			return
		}

		// Perform service request.
		result, err := places.LatLng(latF, lngF, locale)

		// Return error if request was not successful.
		if err != nil {
			event.SystemErrorSometimes(placesReverseError, []string{"places", "resolve location at lat %s, lng %s", "%s"}, clean.Log(lat), clean.Log(lng), clean.Error(err))
			AbortUnexpectedError(c)
			return
		}

		// Return location details.
		c.JSON(http.StatusOK, result)
	}

	router.GET("/places/reverse", handler)
}
