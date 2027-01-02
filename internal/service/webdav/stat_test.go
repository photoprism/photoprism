package webdav

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/webdav"

	"github.com/photoprism/photoprism/pkg/fs"
)

// TestClient_Stat checks remote file and directory information and its error handling.
func TestClient_Stat(t *testing.T) {
	remote := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(remote, "folder"), fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(remote, "photo.jpg"), []byte("photo"), fs.ModeFile))
	require.NoError(t, os.WriteFile(filepath.Join(remote, "folder", "nested.jpg"), []byte("nested"), fs.ModeFile))

	modTime := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(remote, "photo.jpg"), modTime, modTime))

	var requests atomic.Int64
	handler := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(remote), LockSystem: webdav.NewMemLS()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	client, err := NewClient(server.URL+"/dav/", "", "", TimeoutLow, "")
	require.NoError(t, err)

	t.Run("File", func(t *testing.T) {
		info, statErr := client.Stat("/photo.jpg")
		require.NoError(t, statErr)
		assert.Equal(t, "photo.jpg", info.Name)
		assert.Equal(t, int64(5), info.Size)
		assert.Equal(t, modTime.Unix(), info.Date.Unix())
		assert.False(t, info.Dir)
	})
	t.Run("NestedFile", func(t *testing.T) {
		info, statErr := client.Stat("folder/nested.jpg")
		require.NoError(t, statErr)
		assert.Equal(t, "nested.jpg", info.Name)
		assert.Equal(t, int64(6), info.Size)
		assert.False(t, info.Dir)
	})
	t.Run("Directory", func(t *testing.T) {
		info, statErr := client.Stat("/folder")
		require.NoError(t, statErr)
		assert.True(t, info.Dir)
		assert.Equal(t, "folder", info.Name)
	})
	t.Run("NotFound", func(t *testing.T) {
		_, statErr := client.Stat("/missing.jpg")
		assert.Error(t, statErr)
	})
	t.Run("UnsafePath", func(t *testing.T) {
		before := requests.Load()
		_, statErr := client.Stat("../outside.jpg")
		assert.ErrorIs(t, statErr, ErrUnsafePath)
		assert.Equal(t, before, requests.Load())
	})
}
