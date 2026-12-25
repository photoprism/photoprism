package search

import (
	"strings"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// limitPhotoFilters reports whether a search drops the request filters tagged with a detail level, and returns
// the album named by the scope, if any. It applies to sessions without full photo detail, the share path,
// and albums with a stored filter; searches without a session keep all filters.
func limitPhotoFilters(scope string, sess *entity.Session, shared bool) (limit bool, album entity.Album) {
	if sess == nil && !shared {
		return false, album
	}

	limit = shared || !sess.SeesFullDetail(acl.ResourcePhotos)

	// An album UID whose lookup fails limits the filters as well.
	if rnd.IsUID(scope, entity.AlbumUID) {
		if found, err := entity.CachedAlbumByUID(scope); err != nil {
			limit = true
		} else {
			album = found
			limit = limit || album.AlbumFilter != ""
		}
	}

	return limit, album
}

// LimitsPhotoFilters reports whether a photo search by the session in the given scope drops the request
// filters tagged with a detail level.
func LimitsPhotoFilters(scope string, sess *entity.Session) bool {
	limit, _ := limitPhotoFilters(strings.ToLower(scope), sess, false)
	return limit
}

// scopeAlbum returns the album with the given UID, reusing found when it already is that album. A limited
// search has already looked the album up, so it does not look it up again.
func scopeAlbum(uid string, found entity.Album, limit bool) (entity.Album, error) {
	if found.AlbumUID != "" && found.AlbumUID == uid {
		return found, nil
	} else if limit {
		return entity.Album{}, ErrNotFound
	}

	return entity.CachedAlbumByUID(uid)
}

// hasScope reports whether a search form sets a scope; the searches and the feature settings use this one test,
// so they agree on which values count as empty. It cleans the value like form.ParseQueryString, so the answer
// is the same before and after the parse.
func hasScope(scope string) bool {
	return txt.NotEmpty(clean.SearchBindable(scope))
}

// scopeDenied reports whether the session may not scope a search to the album, which a nil album stands for
// when it does not exist: without whole-library reach, it must be the session's own or shared with it.
func scopeDenied(sess *entity.Session, resource acl.Resource, album *entity.Album) bool {
	return sess != nil && !album.SharedWithSession(sess) && (sess.DeniesAll(resource, libraryAccess) || sess.NotRegistered())
}

// allowedFaces returns a face filter that sets a minimum number of faces, or yes or no, and an empty
// string for any other value.
func allowedFaces(s string) string {
	if txt.IsUInt(s) || txt.Yes(s) || txt.No(s) {
		return s
	}

	return ""
}

// albumTextFallback reports whether the loose words of an album's stored filter match titles and captions.
// An unusable filter counts as one that does.
func albumTextFallback(filter string) bool {
	var stored form.SearchPhotos

	if _, err := form.UnserializeFilter(&stored, filter); err != nil {
		return true
	}

	return stored.Query != "" && len(txt.SearchTerms(stored.Query)) == 0 &&
		stored.Title == "" && stored.Caption == "" && stored.Description == ""
}
