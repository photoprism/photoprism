package server

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/api"
)

// RemoveMultipartForms returns a middleware that removes the temporary files of a parsed multipart form
// once the request has been handled, including after a panic. It checks the request it received and the
// one the handlers leave in the context, since a handler may replace the request.
func RemoveMultipartForms() gin.HandlerFunc {
	return func(c *gin.Context) {
		req := c.Request

		defer func() {
			removeMultipartForm(req)

			if c.Request != req {
				removeMultipartForm(c.Request)
			}
		}()

		c.Next()
	}
}

// removeMultipartForm removes the temporary files of the parsed multipart form of req, if any.
func removeMultipartForm(req *http.Request) {
	if req != nil {
		api.RemoveMultipartForm(req.MultipartForm)
	}
}
