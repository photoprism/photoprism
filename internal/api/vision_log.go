package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/media"
)

// logVisionErr logs a failed vision request with a fixed message and writes its error text to the
// system log with URI userinfo and queries redacted.
func logVisionErr(action string, err error) {
	if err == nil {
		return
	}

	text := clipTokens(err.Error(), 4*clean.LengthLimit)
	text = clipTokens(clean.UriQueriesRedacted(clean.UriRedactedText(text)), clean.LengthLimit)

	log.Errorf("vision: %s request failed (details in system log)", action)
	event.SystemError([]string{"vision", "%s request failed", "%s"}, action, clean.ErrorFull(errors.New(text)))
}

// clipTokens shortens s to at most n bytes, ending at the last URI delimiter (clean.UriDelimiter).
func clipTokens(s string, n int) string {
	if len(s) <= n {
		return s
	}

	if next, _ := utf8.DecodeRuneInString(s[n:]); clean.UriDelimiter(next) {
		return s[:n]
	}

	s = s[:n]

	if i := strings.LastIndexFunc(s, clean.UriDelimiter); i >= 0 {
		return s[:i]
	}

	return ""
}

// abortVisionRequest answers a failed Vision API request with 413 for an image that exceeds the size or dimension
// limits, logged at debug level, and otherwise with 400, logged by logVisionErr.
func abortVisionRequest(c *gin.Context, id, action string, err error) {
	if errors.Is(err, media.ErrImageTooLarge) {
		log.Debugf("vision: %s (%s)", clean.Error(err), action)
		c.JSON(http.StatusRequestEntityTooLarge, vision.NewApiError(id, http.StatusRequestEntityTooLarge))
		return
	}

	logVisionErr(action, err)
	c.JSON(http.StatusBadRequest, vision.NewApiError(id, http.StatusBadRequest))
}
