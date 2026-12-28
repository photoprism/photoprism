package server

import (
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/webdav"

	"github.com/photoprism/photoprism/pkg/http/header"
)

// ServeWebDAV checks and serves the request using a response writer that normalizes selected WebDAV response headers.
func ServeWebDAV(w gin.ResponseWriter, r *http.Request, srv *webdav.Handler) {
	if r, ok := CheckWebDAV(w, r, srv); ok {
		HandleWebDAV(w, r, srv)
	}
}

// CheckWebDAV checks the request before anything is changed, and returns it for HandleWebDAV. If it is refused, the status
// has been written and the result is false.
func CheckWebDAV(w gin.ResponseWriter, r *http.Request, srv *webdav.Handler) (*http.Request, bool) {
	if w == nil || r == nil || srv == nil {
		return r, false
	}

	if upload, probe := r.Context().Value(webDAVUploadProbeKey{}).(string); probe {
		name := path.Clean("/" + strings.TrimPrefix(r.URL.Path, srv.Prefix))
		if upload == "" && name != "/" || upload != "" && !hasCollectionPath(name, "/"+upload) {
			w.WriteHeader(http.StatusForbidden)
			return r, false
		}
	}

	if fileSystem, ok := srv.FileSystem.(*webDAVFileSystem); ok {
		r = withStorageFolders(r)

		if code := fileSystem.preflight(r, srv.Prefix); code != http.StatusOK {
			w.WriteHeader(code)
			return r, false
		}
	}

	return r, true
}

// HandleWebDAV serves a request that CheckWebDAV has accepted.
func HandleWebDAV(w gin.ResponseWriter, r *http.Request, srv *webdav.Handler) {
	if fileSystem, ok := srv.FileSystem.(*webDAVFileSystem); ok {
		if a := webDAVActivityOf(r); a != nil {
			a.inspect(r, fileSystem)
		}
	}

	srv.ServeHTTP(&webDAVResponseWriter{
		ResponseWriter: w,
		method:         r.Method,
	}, r)
}

// webDAVResponseWriter adjusts selected WebDAV response headers.
type webDAVResponseWriter struct {
	gin.ResponseWriter
	method      string
	wroteHeader bool
}

// WriteHeader writes the status code after normalizing headers.
func (w *webDAVResponseWriter) WriteHeader(statusCode int) {
	w.applyWebDAVHeaders(statusCode)
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(statusCode)
}

// Write writes response bytes after normalizing headers for implicit 200 responses.
func (w *webDAVResponseWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.applyWebDAVHeaders(http.StatusOK)
		w.wroteHeader = true
	}

	return w.ResponseWriter.Write(data)
}

// WriteString writes string data after normalizing headers for implicit 200 responses.
func (w *webDAVResponseWriter) WriteString(s string) (int, error) {
	if !w.wroteHeader {
		w.applyWebDAVHeaders(http.StatusOK)
		w.wroteHeader = true
	}

	return w.ResponseWriter.WriteString(s)
}

// applyWebDAVHeaders adjusts the XML content type for PROPFIND multi-status responses.
func (w *webDAVResponseWriter) applyWebDAVHeaders(statusCode int) {
	if w.method != header.MethodPropfind || statusCode != http.StatusMultiStatus {
		return
	}

	contentType := strings.ToLower(w.ResponseWriter.Header().Get(header.ContentType))
	if strings.HasPrefix(contentType, header.ContentTypeXml) {
		w.ResponseWriter.Header().Set(header.ContentType, "application/xml; charset=utf-8")
	}
}
