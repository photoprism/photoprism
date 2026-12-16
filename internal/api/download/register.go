package download

import (
	"errors"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Register generates an event to make the specified file available
// for download until it is unregistered, the cache expires, or the server is restarted.
func Register(fileUuid, fileName string) error {
	if !rnd.IsUUID(fileUuid) {
		event.AuditWarn([]string{"api", "download", "create temporary token for %s", status.Failed}, clean.Log(fileName))
		return errors.New("invalid file uuid")
	}

	if fileName = fs.Abs(fileName); !fs.FileExists(fileName) {
		event.AuditWarn([]string{"api", "download", "create temporary token for %s", status.Failed}, clean.Log(fileName))
		return errors.New("file not found")
	} else if Deny(fileName) {
		event.AuditErr([]string{"api", "download", "create temporary token for %s", status.Denied}, clean.Log(fileName))
		return errors.New("forbidden file path")
	}

	event.AuditInfo([]string{"api", "download", "create temporary token for %s", status.Succeeded}, clean.Log(fileName))

	cache.SetDefault(fileUuid, fileName)

	return nil
}

// Unregister removes the temporary download with the specified ID, so that it can no longer be fetched.
func Unregister(fileUuid string) {
	if fileUuid != "" {
		cache.Delete(fileUuid)
	}
}

// Count returns the number of cached temporary downloads, including expired ones not yet removed.
func Count() int {
	return cache.ItemCount()
}
