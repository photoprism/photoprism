package search

import (
	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/txt"
)

// ApplyPhotoFeatures applies the feature settings to a photo search form, as the photos endpoint does: the public
// filter of the form is cleared while the Private feature is disabled, and while the Review feature is enabled,
// sessions that may not manage pictures find only reviewed pictures unless the search is scoped to an album.
func ApplyPhotoFeatures(frm *form.SearchPhotos, sess *entity.Session, private, review bool) {
	if frm == nil {
		return
	}

	if !private {
		frm.Public = false
	}

	if txt.Empty(frm.Scope) && reviewOnly(sess, review) {
		frm.Quality = reviewedQuality
		frm.MinQuality = reviewedQuality
	}
}

// ApplyGeoFeatures applies the feature settings to a map search form like ApplyPhotoFeatures.
func ApplyGeoFeatures(frm *form.SearchPhotosGeo, sess *entity.Session, private, review bool) {
	if frm == nil {
		return
	}

	if !private {
		frm.Public = false
	}

	if txt.Empty(frm.Scope) && reviewOnly(sess, review) {
		frm.Quality = reviewedQuality
		frm.MinQuality = reviewedQuality
	}
}

// reviewedQuality is the minimum quality of pictures that need no review.
const reviewedQuality = 3

// reviewOnly reports whether the session finds only reviewed pictures while the Review feature is enabled.
func reviewOnly(sess *entity.Session, review bool) bool {
	return review && sess.Denies(acl.ResourcePhotos, acl.ActionManage)
}

// ApplyAlbumFeatures applies the feature settings to an album search form: the public filter is ignored while
// the Private feature is disabled.
func ApplyAlbumFeatures(frm *form.SearchAlbums, private bool) {
	if frm != nil && !private {
		frm.Public = false
	}
}
