package api

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// TestSendArchive checks that an archive download is ended when the client stops reading, and is
// completed for a client that reads slowly.
func TestSendArchive(t *testing.T) {
	app, router, conf := NewApiTest()
	ZipDownload(router)

	orig := ArchiveWriteTimeout
	t.Cleanup(func() { ArchiveWriteTimeout = orig })
	ArchiveWriteTimeout = 300 * time.Millisecond

	server := httptest.NewServer(app)
	t.Cleanup(server.Close)

	origAudit := event.AuditLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	event.AuditLog = logger
	t.Cleanup(func() { event.AuditLog = origAudit })

	// audited reports whether a download of a test archive was audited with the outcome.
	audited := func(outcome string) bool {
		for _, e := range hook.AllEntries() {
			if strings.Contains(e.Message, "download photoprism-download-20000101-000000-") && strings.HasSuffix(e.Message, outcome) {
				return true
			}
		}
		return false
	}

	zipPath := filepath.Join(conf.TempPath(), fs.ZipDir)
	require.NoError(t, os.MkdirAll(zipPath, fs.ModeDir))

	// newArchive creates a sparse archive of the given size and removes it when the test ends.
	newArchive := func(t *testing.T, name string, size int) string {
		t.Helper()
		fileName := filepath.Join(zipPath, name)
		require.NoError(t, os.WriteFile(fileName, nil, fs.ModeFile))
		require.NoError(t, os.Truncate(fileName, int64(size)))
		t.Cleanup(func() { _ = os.Remove(fileName) })
		return fileName
	}

	// get sends a request for the archive, on a connection with a small receive buffer if small is true.
	get := func(t *testing.T, name string, small bool) (net.Conn, *bufio.Reader) {
		t.Helper()
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		if small {
			require.NoError(t, conn.(*net.TCPConn).SetReadBuffer(4096))
		}
		_, err = fmt.Fprintf(conn, "GET /api/v1/zip/%s?t=%s HTTP/1.1\r\nHost: localhost\r\n\r\n", name, conf.DownloadToken())
		require.NoError(t, err)
		return conn, bufio.NewReaderSize(conn, 4096)
	}

	t.Run("NonASCII", func(t *testing.T) {
		fileName := newArchive(t, "photoprism-download-20000101-000000-nonascii.zip", 16)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		sendArchive(c, fileName, "Grüße.zip")
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, `attachment; filename*=UTF-8''Gr%C3%BC%C3%9Fe.zip`, w.Header().Get(header.ContentDisposition))
		assert.Equal(t, 16, w.Body.Len())
	})
	t.Run("WriteError", func(t *testing.T) {
		fileName := newArchive(t, "photoprism-download-20000101-000000-writeerr.zip", 16)
		c, _ := gin.CreateTestContext(failingWriter{httptest.NewRecorder()})
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		orig := c.Writer
		assert.Error(t, sendArchive(c, fileName, filepath.Base(fileName)))
		assert.Equal(t, orig, c.Writer)
	})
	t.Run("Stalled", func(t *testing.T) {
		name := "photoprism-download-20000101-000000-stalled1.zip"
		hook.Reset()

		// The archive is larger than any socket buffer, so it can only be removed in time if the transfer is ended.
		fileName := newArchive(t, name, 1024*fs.MB)
		_, r := get(t, name, true)
		res, err := http.ReadResponse(r, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, res.StatusCode)
		_, err = io.ReadFull(res.Body, make([]byte, 1024))
		require.NoError(t, err)

		// The client stops reading, so the server ends the transfer and removes the archive.
		assert.Eventually(t, func() bool {
			return !fs.FileExists(fileName) && !mutex.ArchivesInUse.Active(name)
		}, 15*time.Second, 50*time.Millisecond)
		assert.True(t, audited(status.Canceled))
		assert.False(t, audited(status.Succeeded))
	})
	t.Run("SlowButMoving", func(t *testing.T) {
		hook.Reset()
		name := "photoprism-download-20000101-000000-moving01.zip"
		size := 8 * fs.MB
		newArchive(t, name, size)
		ArchiveWriteTimeout = time.Second
		_, r := get(t, name, false)
		res, err := http.ReadResponse(r, nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, `attachment; filename="`+name+`"`, res.Header.Get(header.ContentDisposition))

		// The transfer takes about three times the timeout; pauses stay well below it, as a TCP window update
		// may be held back until more has been read.
		start := time.Now()
		var received int
		buf := make([]byte, 128*1024)
		for {
			n, readErr := io.ReadFull(res.Body, buf)
			received += n
			if readErr != nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		assert.Equal(t, size, received)
		assert.Greater(t, time.Since(start), 2*ArchiveWriteTimeout)
		assert.Eventually(t, func() bool { return audited(status.Succeeded) }, 5*time.Second, 20*time.Millisecond)
		assert.False(t, audited(status.Canceled))
	})
}

// failingWriter is a response writer whose writes fail.
type failingWriter struct {
	*httptest.ResponseRecorder
}

// Write returns an error without writing p.
func (w failingWriter) Write(p []byte) (int, error) {
	return 0, errors.New("connection closed")
}

// TestNewDeadlineWriter checks that the writer wraps the response writer with the given timeout.
func TestNewDeadlineWriter(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	w := newDeadlineWriter(c.Writer, time.Minute)
	assert.Equal(t, c.Writer, w.ResponseWriter)
	assert.Equal(t, time.Minute, w.timeout)
	assert.NoError(t, w.err)
}

// TestDeadlineWriter_Write checks that writes renew the deadline where supported and keep the first error.
func TestDeadlineWriter_Write(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		r := gin.New()
		r.GET("/", func(c *gin.Context) {
			w := newDeadlineWriter(c.Writer, time.Minute)
			// The deadline reaches the connection through the gin writer.
			assert.NoError(t, w.rc.SetWriteDeadline(time.Now().Add(time.Minute)))
			n, err := w.Write([]byte("archive"))
			assert.NoError(t, err)
			assert.Equal(t, 7, n)
		})
		server := httptest.NewServer(r)
		t.Cleanup(server.Close)
		res, err := http.Get(server.URL)
		require.NoError(t, err)
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		require.NoError(t, err)
		assert.Equal(t, "archive", string(body))
	})
	t.Run("NotSupported", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		n, err := newDeadlineWriter(c.Writer, time.Minute).Write([]byte("archive"))
		require.NoError(t, err)
		assert.Equal(t, 7, n)
		assert.Equal(t, "archive", rec.Body.String())
	})
	t.Run("Error", func(t *testing.T) {
		c, _ := gin.CreateTestContext(failingWriter{httptest.NewRecorder()})
		w := newDeadlineWriter(c.Writer, time.Minute)
		_, err := w.Write([]byte("a"))
		require.Error(t, err)
		first := w.err
		_, _ = w.Write([]byte("b"))
		assert.Same(t, first, w.err)
	})
}
