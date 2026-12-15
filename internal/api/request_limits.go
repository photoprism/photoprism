package api

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/media"
)

const (
	// MaxAuthRequestBytes bounds small authentication and credential-change payloads.
	MaxAuthRequestBytes int64 = 64 * 1024
	// MaxMutationRequestBytes bounds general JSON mutation payloads.
	MaxMutationRequestBytes int64 = 256 * 1024
	// MaxSelectionRequestBytes bounds selection-heavy batch mutation payloads.
	MaxSelectionRequestBytes int64 = 1024 * 1024
	// MaxVisionRequestBytes bounds Vision API payloads while still allowing supported data URLs.
	MaxVisionRequestBytes int64 = 32 * 1024 * 1024
	// MaxSessionRequestBytes bounds login request payloads.
	MaxSessionRequestBytes int64 = MaxAuthRequestBytes
	// MaxOAuthRequestBytes bounds OAuth2 token, revoke, and OIDC endpoint payloads.
	MaxOAuthRequestBytes int64 = MaxAuthRequestBytes
	// MaxOIDCCodeLength bounds the authorization code an OIDC provider returns to the redirect endpoint.
	MaxOIDCCodeLength = 16 * 1024
	// MaxAlbumRequestBytes bounds album create and update payloads.
	MaxAlbumRequestBytes int64 = MaxMutationRequestBytes
	// MaxSettingsRequestBytes bounds settings and config option payloads.
	MaxSettingsRequestBytes int64 = MaxMutationRequestBytes
	// MaxClusterRegisterBytes bounds cluster registration and patch payloads.
	MaxClusterRegisterBytes int64 = MaxMutationRequestBytes
	// MaxUploadOptionsRequestBytes bounds upload-processing payloads.
	MaxUploadOptionsRequestBytes int64 = MaxMutationRequestBytes
	// MaxBatchPhotosEditBytes bounds batch photo edit payloads.
	MaxBatchPhotosEditBytes int64 = MaxSelectionRequestBytes
	// MaxMultipartOverheadBytes reserves room for multipart framing overhead.
	MaxMultipartOverheadBytes int64 = 1024 * 1024
	// MaxMultipartMemoryBytes is how much file data a multipart form keeps in memory; a file
	// that does not fit in what remains of it is written to a temporary file while parsing.
	MaxMultipartMemoryBytes int64 = 4 << 20
	// MaxAvatarUploadBytes bounds avatar uploads including multipart overhead.
	MaxAvatarUploadBytes int64 = 20000000 + MaxMultipartOverheadBytes
	// MaxWebDAVMetadataRequestBytes bounds the XML bodies of the WebDAV metadata methods, which the
	// handler parses into memory and, for a LOCK owner, retains for the lifetime of the lock. Clients
	// send a few hundred bytes to a few kilobytes here, so this leaves ample headroom.
	MaxWebDAVMetadataRequestBytes int64 = 128 * 1024
	// MaxMCPRequestBytes bounds Model Context Protocol (MCP) JSON-RPC payloads.
	// The upstream SDK reads the full POST body into memory via io.ReadAll, so
	// this cap must be enforced at the handler boundary before dispatch.
	MaxMCPRequestBytes int64 = MaxMutationRequestBytes
)

// Limits of the images a Vision API caller sends, next to MaxVisionRequestBytes, so they can be changed in one place.
var (
	// MaxVisionImageSide is the longest side in pixels of a caller image the Vision API accepts.
	MaxVisionImageSide = 8192
	// MaxVisionImagePixels is the number of pixels of a caller image the Vision API accepts.
	MaxVisionImagePixels = 40_000_000
)

func init() {
	media.ImageLimits = visionImageLimits
}

// visionImageLimits returns MaxVisionImageSide and MaxVisionImagePixels for the image checks of media.ReadUrlImage.
func visionImageLimits() (maxSide, maxPixels int) {
	return MaxVisionImageSide, MaxVisionImagePixels
}

// LimitRequestBodyBytes caps the readable request body size for the current handler.
func LimitRequestBodyBytes(c *gin.Context, limit int64) {
	if c == nil || c.Request == nil || c.Request.Body == nil || limit <= 0 {
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
}

// multipartForm parses the multipart form of the request with MaxMultipartMemoryBytes as its
// in-memory threshold and returns it. The caller removes its temporary files with RemoveMultipartForm;
// when parsing fails, they are removed here, since the form may have been read despite the error.
func multipartForm(c *gin.Context) (*multipart.Form, error) {
	if c == nil || c.Request == nil {
		return nil, http.ErrNotMultipart
	}

	if err := c.Request.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		RemoveMultipartForm(c.Request.MultipartForm)
		c.Request.MultipartForm = nil
		return nil, err
	}

	return c.Request.MultipartForm, nil
}

// RemoveMultipartForm removes the temporary files of a parsed multipart form, so that they do not
// outlive the request.
func RemoveMultipartForm(f *multipart.Form) {
	if f == nil {
		return
	}

	if err := f.RemoveAll(); err != nil {
		log.Warnf("multipart: %s", clean.Error(err))
	}
}

// discardRequestBody reads what remains of the request body and ignores read errors; the server notices
// that the client disconnected only once the body was read to the end.
func discardRequestBody(c *gin.Context) {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return
	}

	_, _ = io.Copy(io.Discard, c.Request.Body)
}

// IsRequestBodyTooLarge reports whether the parsing error was caused by a body-size limit.
func IsRequestBodyTooLarge(err error) bool {
	if err == nil {
		return false
	}

	var maxBytesErr *http.MaxBytesError

	return errors.As(err, &maxBytesErr) || errors.Is(err, multipart.ErrMessageTooLarge)
}

// readRequestBody reads at most limit bytes of the request body into memory, or aborts and returns false. Handlers
// that take a lock read the body first, so a body that arrives slowly is not waited for under it. The limit must be
// positive: without one, the body is not read at all rather than read unbounded.
func readRequestBody(c *gin.Context, limit int64) (body []byte, ok bool) {
	if c == nil || c.Request == nil {
		return nil, true
	} else if limit <= 0 {
		log.Errorf("api: request body limit %d is not positive", limit)
		AbortUnexpectedError(c)
		return nil, false
	}

	LimitRequestBodyBytes(c, limit)

	if c.Request.Body == nil {
		return nil, true
	}

	body, err := io.ReadAll(c.Request.Body)

	if err != nil {
		if IsRequestBodyTooLarge(err) {
			AbortRequestTooLarge(c, i18n.ErrBadRequest)
		} else {
			AbortBadRequest(c, err)
		}

		return nil, false
	}

	return body, true
}

// AbortRequestTooLarge writes a localized 413 response and stops the current request.
func AbortRequestTooLarge(c *gin.Context, id i18n.Message) {
	Abort(c, http.StatusRequestEntityTooLarge, id)
}
