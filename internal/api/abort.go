package api

import (
	_ "embed" // required for go:embed video placeholder
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/txt"
)

//go:embed embed/video.mp4
var brokenVideo []byte

// Abort writes a localized error response and stops further handler processing.
func Abort(c *gin.Context, code int, id i18n.Message, params ...any) {
	resp := i18n.NewResponse(code, id, params...)

	if code >= 400 {
		log.Debugf("api: aborting request with error code %d (%s)", code, i18n.Lower(id, params...))
	} else {
		log.Debugf("api: aborting request with response code %d (%s)", code, i18n.Lower(id, params...))
	}

	c.AbortWithStatusJSON(code, resp)
}

// Error aborts the request with a localized message and logs the error, which the response does not include.
func Error(c *gin.Context, code int, err error, id i18n.Message, params ...any) {
	resp := i18n.NewResponse(code, id, params...)

	if err != nil {
		if reqPath := c.FullPath(); reqPath == "" {
			log.Errorf("api: error %d %s (%s)", code, clean.Error(err), i18n.Lower(id, params...))
		} else {
			log.Errorf("api: error %d %s in %s (%s)", code, clean.Error(err), clean.Log(reqPath), i18n.Lower(id, params...))
		}
	}

	c.AbortWithStatusJSON(code, resp)
}

// AbortWithDetails aborts with a localized message and the error as details, for a validation error that the
// caller can correct and the web UI may show.
func AbortWithDetails(c *gin.Context, code int, id i18n.Message, err error) {
	resp := i18n.NewResponse(code, id)

	if err != nil {
		resp.Details = err.Error()
		log.Debugf("api: %s (%s)", clean.Error(err), i18n.Lower(id))
	}

	c.AbortWithStatusJSON(code, resp)
}

// AbortNotFound renders a "404 Not Found" error page or JSON response.
var AbortNotFound = func(c *gin.Context) {
	conf := get.Config()

	switch c.NegotiateFormat(gin.MIMEHTML, gin.MIMEJSON) {
	case gin.MIMEJSON:
		c.JSON(http.StatusNotFound, gin.H{"error": i18n.Msg(i18n.ErrNotFound)})
	default:
		var redirect string

		// Redirect to site root if current path is different.
		if root, path := conf.BaseUri("/"), c.Request.URL.Path; path != "" && path != root {
			redirect = root
		}

		values := gin.H{
			"signUp":   config.SignUp,
			"config":   conf.ClientPublic(),
			"error":    i18n.Msg(i18n.ErrNotFound),
			"code":     http.StatusNotFound,
			"redirect": redirect,
		}

		c.HTML(http.StatusNotFound, "404.gohtml", values)
	}

	c.Abort()
}

// AbortUnauthorized aborts with status code 401.
func AbortUnauthorized(c *gin.Context) {
	Abort(c, http.StatusUnauthorized, i18n.ErrUnauthorized)
}

// AbortPaymentRequired aborts with status code 402.
func AbortPaymentRequired(c *gin.Context) {
	Abort(c, http.StatusPaymentRequired, i18n.ErrPaymentRequired)
}

// AbortForbidden aborts with status code 403.
func AbortForbidden(c *gin.Context) {
	Abort(c, http.StatusForbidden, i18n.ErrForbidden)
}

// AbortEntityNotFound aborts with status code 404.
func AbortEntityNotFound(c *gin.Context) {
	Abort(c, http.StatusNotFound, i18n.ErrEntityNotFound)
}

// AbortAlbumNotFound aborts with status code 404.
func AbortAlbumNotFound(c *gin.Context) {
	Abort(c, http.StatusNotFound, i18n.ErrAlbumNotFound)
}

// AbortSaveFailed aborts with a generic 500 "save failed" error.
func AbortSaveFailed(c *gin.Context) {
	Abort(c, http.StatusInternalServerError, i18n.ErrSaveFailed)
}

// AbortDeleteFailed aborts with a generic 500 "delete failed" error.
func AbortDeleteFailed(c *gin.Context) {
	Abort(c, http.StatusInternalServerError, i18n.ErrDeleteFailed)
}

// AbortNotImplemented aborts with status 501 when a feature is unavailable.
func AbortNotImplemented(c *gin.Context) {
	Abort(c, http.StatusNotImplemented, i18n.ErrUnsupported)
}

// AbortUnexpectedError aborts with a generic 500 error.
func AbortUnexpectedError(c *gin.Context) {
	Abort(c, http.StatusInternalServerError, i18n.ErrUnexpected)
}

// AbortBadRequest attaches validation details and responds with status 400.
func AbortBadRequest(c *gin.Context, errs ...error) {
	// Log and attach validation errors to the context.
	for _, err := range errs {
		if err != nil {
			// Add error message to the debug logs.
			log.Debugf("api: %s", err)

			// Attach error to the current context
			_ = c.Error(err)
		}
	}

	// Abort request with error 400.
	Abort(c, http.StatusBadRequest, i18n.ErrBadRequest)
}

// abortSearchFailed answers a failed search with status 400 and shows the error only if it describes the request;
// other errors are reported on the console.
func abortSearchFailed(c *gin.Context, prefix string, err error) {
	if msg, ok := search.RequestErrorMessage(err); ok {
		log.Debugf("%s: %s", prefix, clean.Error(err))
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": txt.UpperFirst(msg)})
		return
	}

	systemErr(prefix, err)
	Abort(c, http.StatusBadRequest, i18n.ErrBadRequest)
}

// AbortFeatureDisabled aborts with a forbidden response when a feature is disabled.
func AbortFeatureDisabled(c *gin.Context) {
	Abort(c, http.StatusForbidden, i18n.ErrFeatureDisabled)
}

// AbortQuotaExceeded aborts with a forbidden response when quotas are exhausted.
func AbortQuotaExceeded(c *gin.Context) {
	Abort(c, http.StatusForbidden, i18n.ErrQuotaExceeded)
}

// AbortMigrationInProgress responds with HTTP 409 while a migration holds the rows a request
// would write.
func AbortMigrationInProgress(c *gin.Context) {
	Abort(c, http.StatusConflict, i18n.ErrMigrationInProgress)
}

// AbortBusy responds with HTTP 429 to signal temporary overload.
func AbortBusy(c *gin.Context) {
	Abort(c, http.StatusTooManyRequests, i18n.ErrBusy)
}

// AbortInvalidName aborts with HTTP 400 when a name fails validation.
func AbortInvalidName(c *gin.Context) {
	Abort(c, http.StatusBadRequest, i18n.ErrInvalidName)
}

// AbortInvalidCredentials responds with HTTP 401 for failed authentication attempts.
// The message carries messageId so the Web UI can render it in the user's UI language;
// error/code keep their shape for OAuth2 clients and the frontend's code-based handling.
func AbortInvalidCredentials(c *gin.Context) {
	if c != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": authn.ErrInvalidCredentials.Error(), "code": i18n.ErrInvalidCredentials, "message": i18n.Msg(i18n.ErrInvalidCredentials), "messageId": i18n.Source(i18n.ErrInvalidCredentials)})
	}
}

// AbortVideo writes a placeholder MP4 response for video errors.
func AbortVideo(c *gin.Context) {
	if c != nil {
		AbortVideoWithStatus(c, http.StatusOK)
	}
}

// AbortVideoWithStatus writes the placeholder MP4 response using the provided status code.
func AbortVideoWithStatus(c *gin.Context, code int) {
	if c != nil {
		c.Data(code, header.ContentTypeMp4AvcMain, brokenVideo)
	}
}
