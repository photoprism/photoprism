package entity

import (
	"errors"
	"fmt"

	gc "github.com/patrickmn/go-cache"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/config/ttl"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
)

var albumCache = gc.New(ttl.CacheCollection.Duration(), ttl.CacheCollectionCleanup.Duration())

// ErrAlbumNotFound is returned by CachedAlbumByUID if no album has the UID.
var ErrAlbumNotFound = errors.New("album not found")

// FlushAlbumCache clears any cached album entries.
func FlushAlbumCache() {
	albumCache.Flush()
}

// CachedAlbumByUID returns the album with the specified UID from cache or database.
func CachedAlbumByUID(uid string) (m Album, err error) {
	// Valid album UID?
	if uid == "" || rnd.InvalidUID(uid, AlbumUID) {
		return m, fmt.Errorf("invalid album uid %s", clean.LogQuote(uid))
	}

	// Cached?
	if cacheData, hit := albumCache.Get(uid); hit {
		log.Tracef("album: cache hit for %s", uid)
		return cacheData.(Album), nil
	}

	// Find in database.
	m = Album{}

	if r := Db().First(&m, "album_uid = ?", uid); errors.Is(r.Error, gorm.ErrRecordNotFound) {
		return m, ErrAlbumNotFound
	} else if r.Error != nil {
		return m, r.Error
	} else {
		albumCache.SetDefault(m.AlbumUID, m)
		return m, nil
	}
}
