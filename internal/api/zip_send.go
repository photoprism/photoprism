package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// ArchiveWriteTimeout is how long each write of an archive download may take before the connection is closed.
var ArchiveWriteTimeout = 2 * time.Minute

// sendArchive sends an archive as an attachment with a write deadline that is renewed before each write,
// and returns the first write error, e.g. when the client stopped reading or closed the connection.
func sendArchive(c *gin.Context, fileName, baseName string) error {
	w := newDeadlineWriter(c.Writer, ArchiveWriteTimeout)
	c.Writer = w
	defer func() { c.Writer = w.ResponseWriter }()

	c.FileAttachment(fileName, baseName)

	return w.err
}

// deadlineWriter renews the write deadline of a response before each write, so a write of up to 32 KB, the
// chunk size of http.ServeFile, must finish within the timeout. It does not implement io.ReaderFrom.
type deadlineWriter struct {
	gin.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
	err     error
}

// newDeadlineWriter returns a writer that renews the write deadline of w by timeout before each write.
func newDeadlineWriter(w gin.ResponseWriter, timeout time.Duration) *deadlineWriter {
	return &deadlineWriter{ResponseWriter: w, rc: http.NewResponseController(w), timeout: timeout}
}

// Write renews the write deadline, writes p, and keeps the first error.
func (w *deadlineWriter) Write(p []byte) (int, error) {
	// A writer without deadline support writes without one.
	_ = w.rc.SetWriteDeadline(time.Now().Add(w.timeout))

	n, err := w.ResponseWriter.Write(p)

	if err != nil && w.err == nil {
		w.err = err
	}

	return n, err
}
