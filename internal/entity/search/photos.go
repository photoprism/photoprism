package search

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"github.com/dustin/go-humanize/english"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/enum"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/geo"
	"github.com/photoprism/photoprism/pkg/geo/pluscode"
	"github.com/photoprism/photoprism/pkg/geo/s2"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// Order strings of the newest and oldest photo search orders; time_index ends with the media ID.
const (
	orderNewest = "files.time_index"
	orderOldest = "files.photo_taken_at ASC, files.media_id"
)

// PhotosColsAll contains all supported result column names.
var PhotosColsAll = SelectString(Photo{}, []string{"*"})

// PhotosColsView contains the result column names necessary for the photo viewer, derived from the
// GeoResult select tags so the map and the lightbox load the same fields.
var PhotosColsView = SelectString(Photo{}, SelectCols(GeoResult{}, []string{"*"}))

// Photos finds PhotoResults based on the search form without checking rights or permissions.
func Photos(frm form.SearchPhotos) (results PhotoResults, count int, err error) {
	return searchPhotos(frm, nil, PhotosColsAll, false, false)
}

// SharedPhotos finds PhotoResults for a context that renders to anyone holding a link, such as a
// share preview or an album cover. A smart album's stored filter is parsed as usual, and the
// public-only constraints are applied after it.
func SharedPhotos(frm form.SearchPhotos) (results PhotoResults, count int, err error) {
	return searchPhotos(frm, nil, PhotosColsAll, true, false)
}

// UserPhotos finds PhotoResults based on the search form and user session.
func UserPhotos(frm form.SearchPhotos, sess *entity.Session) (results PhotoResults, count int, err error) {
	return searchPhotos(frm, sess, PhotosColsAll, false, false)
}

// PhotoIds finds photo and file ids based on the search form provided and returns them as PhotoResults.
func PhotoIds(frm form.SearchPhotos) (files PhotoResults, count int, err error) {
	frm.Merged = false
	frm.Primary = true
	return searchPhotos(frm, nil, "photos.id, photos.photo_uid, files.file_uid", false, false)
}

// PhotoCount returns the number of unique photos that match the search form without checking rights or permissions.
func PhotoCount(frm form.SearchPhotos) (count int, err error) {
	_, count, err = searchPhotos(frm, nil, "", false, true)
	return count, err
}

// searchPhotos finds photos based on the search form and user session then returns them as
// PhotoResults. When shared is set, the selection is bounded to public content after any stored
// album filter has been parsed. When countOnly is set, only the number of unique matching photos
// is returned and no results are loaded.
func searchPhotos(frm form.SearchPhotos, sess *entity.Session, resultCols string, shared bool, countOnly bool) (results PhotoResults, count int, err error) {
	start := time.Now()

	// Parse query string and filter. A search that can match nothing still runs the scope check below.
	noMatch := false

	if err = frm.ParseQueryString(); errors.Is(err, form.ErrNoMatch) {
		noMatch = true
	} else if err != nil {
		log.Debugf("search: %s", err)
		return PhotoResults{}, 0, err
	}

	// A minimum quality the caller requires holds whatever the query text sets; a stored album filter still applies.
	frm.Quality = max(frm.Quality, frm.MinQuality)

	// The filter the caller passed, whose loose words ParseQueryString has put in place of the query.
	callerFilter := frm.Filter

	// A request for content in a visibility state the session may not see is refused.
	if deniedPhotoState(sess, acl.ResourcePhotos, frm.Private, frm.Archived, frm.Review, frm.Hidden) {
		auditSearchDenied(sess, acl.ResourcePhotos)
		return PhotoResults{}, 0, ErrForbidden
	}

	// Accept the album UID as scope for backward compatibility.
	if rnd.IsUID(frm.Album, entity.AlbumUID) {
		if !hasScope(frm.Scope) {
			frm.Scope = frm.Album
		}

		frm.Album = ""
	}

	// Searches by a session without full photo detail, on the share path, or by a session inside an album
	// with a stored filter drop the request filters tagged with a detail level. Searches without a session
	// keep every filter. This runs before the album's filter is merged, so its fields apply.
	limit, album := limitPhotoFilters(strings.ToLower(frm.Scope), sess, shared)

	if limit {
		form.ClearDetail(&frm)
		frm.Faces = allowedFaces(frm.Faces)

		// Request text filters must not replace the album's title and caption fallback.
		if album.AlbumFilter != "" && albumTextFallback(album.AlbumFilter) {
			frm.Title, frm.Caption, frm.Description = "", "", ""
		}
	}

	// Find photos near another?
	if txt.NotEmpty(frm.Near) {
		photo := Photo{}

		// Require the reference to be visible to the session before its position is used. A reference
		// the session may not see takes the same path as a missing one. This block must stay above
		// the scope block: PhotoVisibleToSession re-enters UserPhotos through the shared smart album
		// fallback, and the inner form carries no reference only because it is built before one is
		// deserialized from a stored filter.
		if visible, vErr := PhotoVisibleToSession(frm.Near, sess); vErr != nil {
			log.Debugf("search: %s (check nearby)", vErr)
			return PhotoResults{}, 0, ErrNotFound
		} else if !visible {
			return PhotoResults{}, 0, ErrNotFound
		}

		// Find the picture whose visibility was checked above; the result type has no soft-delete scope.
		if err = Db().First(&photo, "photo_uid = ?", frm.Near).Error; err != nil {
			log.Debugf("search: %s (find nearby)", err)
			return PhotoResults{}, 0, ErrNotFound
		}

		// Set the S2 Cell ID to search for.
		frm.S2 = photo.CellID
	}

	// Set default search distance.
	frm.Dist = geo.SearchDist(frm.Dist, geo.DistLimit)

	// Specify table names and joins.
	s := UnscopedDb().Table(entity.File{}.TableName()).Select(resultCols).
		Joins("JOIN photos ON files.photo_id = photos.id AND files.media_id IS NOT NULL")

	// Include additional columns from details table?
	if frm.Details {
		s = s.Joins("JOIN details ON details.photo_id = files.photo_id")
	}

	s = s.Joins("LEFT JOIN cameras ON photos.camera_id = cameras.id").
		Joins("LEFT JOIN lenses ON photos.lens_id = lenses.id").
		Joins("LEFT JOIN places ON photos.place_id = places.id")

	var albumErr error

	// The user's words, kept apart from the loose words of an album's stored filter.
	var userWords string

	// Limit search results to a specific UID scope, e.g. when sharing.
	if hasScope(frm.Scope) {
		frm.Scope = strings.ToLower(frm.Scope)
		userQuery := frm.Query
		userUID := frm.UID
		userPrimary := frm.Primary

		if idType, idPrefix := rnd.IdType(frm.Scope); idType != rnd.TypeUID || idPrefix != entity.AlbumUID {
			return PhotoResults{}, 0, ErrInvalidId
		} else if album, albumErr = scopeAlbum(frm.Scope, album, limit); albumErr != nil || album.AlbumUID == "" {
			if scopeDenied(sess, acl.ResourcePhotos, nil) {
				auditSearchDenied(sess, acl.ResourcePhotos)
				return PhotoResults{}, 0, ErrForbidden
			}

			return PhotoResults{}, 0, ErrInvalidId
		} else if scopeDenied(sess, acl.ResourcePhotos, &album) {
			auditSearchDenied(sess, acl.ResourcePhotos)
			return PhotoResults{}, 0, ErrForbidden
		} else if album.AlbumFilter == "" {
			s = s.Joins("JOIN photos_albums ON photos_albums.photo_uid = files.photo_uid").
				Where("photos_albums.hidden = FALSE AND photos_albums.album_uid = ?", album.AlbumUID)
		} else if filterNoMatch, formErr := form.UnserializeFilter(&frm, album.AlbumFilter); formErr != nil {
			log.Debugf("search: %s (%s)", clean.Error(formErr), clean.Log(album.AlbumFilter))
			return PhotoResults{}, 0, ErrBadFilter
		} else {
			frm.Filter = album.AlbumFilter

			// The caller's primary-file filter is kept.
			frm.Primary = frm.Primary || userPrimary

			// A uid key in the album's stored filter narrows the caller's uid filter rather than replacing it.
			if txt.NotEmpty(userUID) && userUID != frm.UID {
				ids := SplitOr(strings.ToLower(userUID))

				if cond, ok := uidCondition(ids); ok {
					s = s.Where(cond, ids)
				} else {
					noMatch = true
				}
			}

			// Words that came from the album's own filter are matched once, with the album's words.
			if callerFilter != album.AlbumFilter && callerFilter != clean.SearchBindable(album.AlbumFilter) {
				userWords = userQuery
			}

			// Folder albums show the pictures in their folder, compared by exact path. Folder albums whose
			// folder is unknown, and other albums whose stored filter can match nothing, show no pictures.
			if p := folderAlbumPath(album); p != "" {
				frm.Path = p
			} else if filterNoMatch || album.AlbumType == entity.AlbumFolder {
				noMatch = true
			}
			s = s.Where("files.photo_uid NOT IN (SELECT photo_uid FROM photos_albums pa WHERE pa.hidden = TRUE AND pa.album_uid = ?)", album.AlbumUID)
		}

		// Enforce search distance range (km).
		frm.Dist = geo.SearchDist(frm.Dist, geo.ScopeDistLimit)
	} else {
		frm.Scope = ""
	}

	// An album whose stored filter selects a visibility state the session may not see shows no pictures, once
	// the scope check below has passed.
	if album.AlbumFilter != "" && deniedPhotoState(sess, acl.ResourcePhotos, frm.Private, frm.Archived, frm.Review, frm.Hidden) {
		log.Warnf("search: filter of album %s selects pictures this session cannot see", clean.Log(album.AlbumUID))
		noMatch = true
	}

	// Applied after the stored filter above, so what a link exposes is decided by the context
	// the request arrived in. These are the same constraints the session block below applies to
	// a role without delete or full file access, which every share-link visitor is.
	if shared {
		frm.Public = true
		frm.Private = false
		frm.Hidden = false
		frm.Archived = false
		frm.Review = false
	}

	// Check session permissions and apply as needed. Each check evaluates the session's effective
	// role: for a client session, the intersection of the client and user roles.
	if sess != nil {
		// Exclude private content.
		if sess.Denies(acl.ResourcePhotos, acl.AccessPrivate) {
			frm.Public = true
			frm.Private = false
		}

		// Exclude archived content.
		if sess.Denies(acl.ResourcePhotos, acl.ActionDelete) {
			frm.Archived = false
			frm.Review = false
		}

		// Exclude hidden files.
		if !SessionSeesHidden(sess) {
			frm.Hidden = false
		}

		// An album scope replaces the personal scope below and is gated here: a session without whole-library
		// reach may scope only to an album it owns or has shared, and searches its own album with a stored
		// filter within its own and shared pictures.
		if frm.Scope != "" && scopeDenied(sess, acl.ResourcePhotos, &album) ||
			frm.Scope == "" && sess.Denies(acl.ResourcePhotos, acl.ActionSearch) {
			auditSearchDenied(sess, acl.ResourcePhotos)
			return PhotoResults{}, 0, ErrForbidden
		}

		// Limit results to the content this session may access.
		if frm.Scope == "" || filterAlbumNeedsScope(album, sess) {
			s = ScopePhotosForSession(s, sess)
		}
	}

	if noMatch {
		return PhotoResults{}, 0, nil
	}

	// Set sort order.
	if countOnly {
		// The result order does not affect the number of matching photos.
		frm.Order, frm.Reverse = "", false
	} else {
		frm.Order, frm.Reverse = sortby.Resolve(frm.Order, frm.Reverse)
	}

	if !countOnly {
		switch frm.Order {
		case sortby.Edited:
			s = s.Where("photos.edited_at IS NOT NULL").Order(OrderExpr("photos.edited_at DESC, files.media_id", frm.Reverse))
		case sortby.Updated, sortby.UpdatedAt:
			s = s.Where("photos.updated_at > photos.created_at").Order(OrderExpr("photos.updated_at DESC, files.media_id", frm.Reverse))
		case sortby.Archived:
			s = s.Order(OrderExpr("photos.deleted_at DESC, files.media_id", frm.Reverse))
		case sortby.Relevance:
			if frm.Label != "" {
				s = s.Order(OrderExpr("photos.photo_quality DESC, photos_labels.uncertainty ASC, files.time_index", frm.Reverse))
			} else {
				s = s.Order(OrderExpr("photos.photo_quality DESC, files.time_index", frm.Reverse))
			}
		case sortby.Duration:
			s = s.Order(OrderExpr("photos.photo_duration DESC, files.time_index", frm.Reverse))
		case sortby.Size:
			s = s.Order(OrderExpr("files.file_size DESC, files.time_index", frm.Reverse))
		case sortby.Newest:
			// Reversing switches to the other date order, so the primary file stays first within each photo.
			if frm.Reverse {
				s = s.Order(orderOldest)
			} else {
				s = s.Order(orderNewest)
			}
		case sortby.Similar:
			s = s.Where("files.file_diff > 0")
			s = s.Order(OrderExpr("photos.photo_color ASC, photos.cell_id ASC, files.file_diff, photos.photo_id, files.time_index", frm.Reverse))
		case sortby.Name:
			s = s.Order(OrderExpr("photos.photo_path ASC, photos.photo_name ASC, files.time_index", frm.Reverse))
		case sortby.Title:
			s = s.Order(OrderExpr("photos.photo_title ASC, photos.photo_name ASC, files.time_index", frm.Reverse))
		case sortby.Random:
			s = s.Order(clause.OrderBy{Expression: sortby.RandomExpr(entity.DbDialect())})
		case sortby.Default, sortby.Imported, sortby.Added:
			// The media ID starts with an inverted photo ID, so the reverse order sorts by photo ID and keeps the
			// primary file first within each photo.
			if frm.Reverse {
				s = s.Order("files.photo_id ASC, files.media_id")
			} else {
				s = s.Order("files.media_id")
			}
		default:
			return PhotoResults{}, 0, ErrBadSortOrder
		}
	}

	// Exclude files with errors by default.
	if !frm.Hidden {
		if frm.Error {
			s = s.Where("files.file_error <> ''")
		} else {
			s = s.Where("files.file_error = ''")
		}
	}

	// Find primary files only?
	if frm.Primary {
		s = s.Where("files.file_primary = TRUE")
	} else if frm.Order == sortby.Size {
		s = s.Where("files.file_root <> 'sidecar' AND files.file_sidecar = FALSE")
	} else if frm.Order == sortby.Similar {
		s = s.Where("files.file_primary = TRUE OR files.media_type = ?", media.Video)
	} else if frm.Order == sortby.Random {
		s = s.Where("files.file_primary = TRUE AND photos.photo_type NOT IN ('live','video') OR photos.photo_type IN ('live','video') AND files.media_type IN ('live','video')")
	} else {
		// Otherwise, find all matching media except sidecar files.
		s = s.Where("files.file_sidecar = FALSE")
	}

	// Find specific UIDs only; IDs the search cannot use match nothing.
	if txt.NotEmpty(frm.UID) {
		ids := SplitOr(strings.ToLower(frm.UID))

		cond, ok := uidCondition(ids)

		if !ok {
			return PhotoResults{}, 0, nil
		}

		s = s.Where(cond, ids)

		// Find UIDs only to improve performance.
		if sess == nil && frm.FindUidOnly() {
			results = make(PhotoResults, 0)

			if result := s.Scan(&results); result.Error != nil {
				return results, 0, result.Error
			}

			log.Debugf("photos: found %s for %s [%s]", english.Plural(len(results), "result", "results"), frm.SerializeAll(), time.Since(start))

			if frm.Merged {
				return results.Merge()
			}

			return results, len(results), nil
		}
	}

	// Find Unique Image ID (Exif), Document ID, or Instance ID (XMP).
	if txt.NotEmpty(frm.ID) {
		for _, id := range SplitAnd(strings.ToLower(frm.ID)) {
			if ids := SplitOr(id); len(ids) > 0 {
				s = s.Where("files.instance_id IN (?) OR photos.uuid IN (?)", ids, ids)
			}
		}
	}

	// Filter by label, label category and keywords.
	if txt.NotEmpty(frm.Label) {
		include, exclude, sawPositive, labelErr := entity.ParseLabelFilter(frm.Label)

		if labelErr != nil || (sawPositive && len(include) == 0) {
			log.Debugf("search: label %s not found", clean.LogLower(frm.Label))
			return PhotoResults{}, 0, nil
		}

		// JOIN the first positive group so photos_labels.uncertainty is
		// available for the "relevance" sort order; subsequent positive
		// groups compose as AND via IN subqueries.
		for i, ids := range include {
			if i == 0 && entity.DbDialect() == dsn.DialectPostgreSQL {
				// PostgreSQL cannot group rows whose other columns differ, so the photo's best match is joined.
				s = s.Joins("JOIN (SELECT photo_id, MIN(uncertainty) AS uncertainty FROM photos_labels "+
					"WHERE uncertainty < 100 AND label_id IN (?) GROUP BY photo_id) photos_labels ON photos_labels.photo_id = files.photo_id", ids)
			} else if i == 0 {
				s = s.Joins("JOIN photos_labels ON photos_labels.photo_id = files.photo_id AND photos_labels.uncertainty < 100 AND photos_labels.label_id IN (?)", ids).
					Group("photos.id, files.id")
			} else {
				s = s.Where("files.photo_id IN (SELECT photo_id FROM photos_labels WHERE uncertainty < 100 AND label_id IN (?))", ids)
			}
		}

		for _, ids := range exclude {
			s = s.Where("files.photo_id NOT IN (SELECT photo_id FROM photos_labels WHERE uncertainty < 100 AND label_id IN (?))", ids)
		}
	}

	// Filter by location info.
	if txt.No(frm.Geo) {
		s = s.Where("photos.cell_id = 'zz'")
	} else if txt.NotEmpty(frm.Geo) {
		s = s.Where("photos.cell_id <> 'zz'")
	}

	// Filter by search words. Inside an album with a stored filter, the album's own words and the
	// user's words are matched separately, so both must match.
	s = searchPhotoWords(s, &frm)

	if userWords != "" {
		frm.Query = userWords
		s = searchPhotoWords(s, &frm)
	}

	// Search for one or more keywords.
	if txt.NotEmpty(frm.Keywords) {
		wheres, values := LikeAnyWord("k.keyword", frm.Keywords, false)
		for i, where := range wheres {
			s = s.Where("files.photo_id IN (SELECT pk.photo_id FROM keywords k JOIN photos_keywords pk ON k.id = pk.keyword_id WHERE (?))", gorm.Expr(where, values[i]...))
		}
	}

	// Filter by number of faces.
	if frm.Faces == "" {
		// Do nothing.
	} else if txt.IsUInt(frm.Faces) {
		s = s.Where("photos.photo_faces >= ?", txt.Int(frm.Faces))
	} else if txt.New(frm.Faces) && frm.Face == "" {
		frm.Face = frm.Faces
		frm.Faces = ""
	} else if txt.Yes(frm.Faces) {
		s = s.Where("photos.photo_faces > 0")
	} else if txt.No(frm.Faces) {
		s = s.Where("photos.photo_faces = 0")
	}

	// Filter for specific face clusters? Example: PLJ7A3G4MBGZJRMVDIUCBLC46IAP4N7O
	if frm.Face == "" {
		// Do nothing.
	} else if len(frm.Face) >= 32 {
		for _, f := range SplitAnd(strings.ToUpper(frm.Face)) {
			s = s.Where(fmt.Sprintf("files.photo_id IN (SELECT photo_id FROM files f JOIN %s m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE WHERE face_id IN (?))",
				entity.Marker{}.TableName()), SplitOr(f))
		}
	} else if txt.New(frm.Face) {
		s = s.Where(fmt.Sprintf("files.photo_id IN (SELECT photo_id FROM files f JOIN %s m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE AND m.marker_type = ? WHERE subj_uid IS NULL OR subj_uid = '')",
			entity.Marker{}.TableName()), entity.MarkerFace)
	} else if txt.No(frm.Face) {
		s = s.Where(fmt.Sprintf("files.photo_id IN (SELECT photo_id FROM files f JOIN %s m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE AND m.marker_type = ? WHERE face_id IS NULL OR face_id = '')",
			entity.Marker{}.TableName()), entity.MarkerFace)
	} else if txt.Yes(frm.Face) {
		s = s.Where(fmt.Sprintf("files.photo_id IN (SELECT photo_id FROM files f JOIN %s m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE AND m.marker_type = ? WHERE face_id IS NOT NULL AND face_id <> '')",
			entity.Marker{}.TableName()), entity.MarkerFace)
	} else if txt.IsUInt(frm.Face) {
		s = s.Where("files.photo_id IN (SELECT photo_id FROM files f JOIN markers m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE AND m.marker_type = ? JOIN faces ON faces.id = m.face_id WHERE m.face_id IS NOT NULL AND m.face_id <> '' AND faces.face_kind = ?)",
			entity.MarkerFace, txt.Int(frm.Face))
	}

	// Filter for one or more subjects.
	if txt.NotEmpty(frm.Subject) {
		for _, subj := range SplitAnd(strings.ToLower(frm.Subject)) {
			if subjects := SplitOr(subj); rnd.ContainsUID(subjects, 'j') {
				s = s.Where(fmt.Sprintf("files.photo_id IN (SELECT photo_id FROM files f JOIN %s m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE WHERE subj_uid IN (?))",
					entity.Marker{}.TableName()), subjects)
			} else {
				w, v := AnySlug("s.subj_slug", subj, txt.Or)
				s = s.Where(fmt.Sprintf("files.photo_id IN (SELECT photo_id FROM files f JOIN %s m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE JOIN %s s ON s.subj_uid = m.subj_uid WHERE (?))",
					entity.Marker{}.TableName(), entity.Subject{}.TableName()), gorm.Expr(w, v...))
			}
		}
	} else if txt.NotEmpty(frm.Subjects) {
		wheres, values := LikeAllNames(Cols{"subj_name", "subj_alias"}, frm.Subjects, false)
		for i, where := range wheres {
			s = s.Where(fmt.Sprintf("files.photo_id IN (SELECT photo_id FROM files f JOIN %s m ON f.file_uid = m.file_uid AND m.marker_invalid = FALSE JOIN %s s ON s.subj_uid = m.subj_uid WHERE (?))",
				entity.Marker{}.TableName(), entity.Subject{}.TableName()), gorm.Expr(where, values[i]...))
		}
	}

	// Filter by status.
	if frm.Hidden {
		s = s.Where(entity.PhotoHiddenCond)
	} else if frm.Archived {
		s = s.Where(entity.PhotoArchivedCond)
	} else {
		s = s.Where("photos.deleted_at IS NULL")

		if frm.Review {
			s = s.Where(entity.PhotoReviewCond)
		} else if frm.Quality != 0 && !frm.Private {
			s = s.Where("photos.photo_quality >= ?", frm.Quality)
		}
	}

	// Filter private pictures.
	if frm.Public {
		s = s.Where("photos.photo_private = FALSE")
	} else if frm.Private {
		s = s.Where("photos.photo_private = TRUE")
	}

	// Filter by camera id or name.
	if txt.IsPosInt(frm.Camera) {
		s = s.Where("photos.camera_id = ?", txt.UInt(frm.Camera))
	} else if txt.NotEmpty(frm.Camera) {
		v := clean.SqlLike(strings.Trim(frm.Camera, "*%")) + "%"
		s = s.Where(likeCond("cameras.camera_name", false)+" OR "+likeCond("cameras.camera_model", false)+" OR "+likeCond("cameras.camera_slug", true), v, v, v)
	}

	// Filter by lens id or name.
	if txt.IsPosInt(frm.Lens) {
		s = s.Where("photos.lens_id = ?", txt.UInt(frm.Lens))
	} else if txt.NotEmpty(frm.Lens) {
		v := clean.SqlLike(strings.Trim(frm.Lens, "*%")) + "%"
		s = s.Where(likeCond("lenses.lens_name", false)+" OR "+likeCond("lenses.lens_model", false)+" OR "+likeCond("lenses.lens_slug", true), v, v, v)
	}

	// Filter by ISO Number (light sensitivity) range.
	if rangeStart, rangeEnd, rangeErr := txt.IntRange(frm.Iso, 0, 10000000); rangeErr == nil {
		s = s.Where("photos.photo_iso >= ? AND photos.photo_iso <= ?", rangeStart, rangeEnd)
	}

	// Filter by Focal Length (35mm equivalent) range.
	if rangeStart, rangeEnd, rangeErr := txt.IntRange(frm.Mm, 0, 10000000); rangeErr == nil {
		s = s.Where("photos.photo_focal_length >= ? AND photos.photo_focal_length <= ?", rangeStart, rangeEnd)
	}

	// Filter by Aperture (f-number) range.
	if rangeStart, rangeEnd, rangeErr := txt.FloatRange(frm.F, 0, 10000000); rangeErr == nil {
		s = s.Where("photos.photo_f_number >= ? AND photos.photo_f_number <= ?", rangeStart-0.01, rangeEnd+0.01)
	}

	// Filter by year.
	if frm.Year != "" {
		w, v := AnyInt("photos.photo_year", frm.Year, txt.Or, entity.UnknownYear, txt.YearMax)
		s = s.Where(w, v...)
	}

	// Filter by month.
	if frm.Month != "" {
		w, v := AnyInt("photos.photo_month", frm.Month, txt.Or, entity.UnknownMonth, txt.MonthMax)
		s = s.Where(w, v...)
	}

	// Filter by day.
	if frm.Day != "" {
		w, v := AnyInt("photos.photo_day", frm.Day, txt.Or, entity.UnknownDay, txt.DayMax)
		s = s.Where(w, v...)
	}

	// Filter by Resolution in Megapixels (MP).
	if rangeStart, rangeEnd, rangeErr := txt.IntRange(frm.Mp, 0, 32000); rangeErr == nil {
		s = s.Where("photos.photo_resolution >= ? AND photos.photo_resolution <= ?", rangeStart, rangeEnd)
	}

	// Find panoramic pictures only.
	if frm.Panorama {
		s = s.Where("photos.photo_panorama = TRUE")
	}

	// Find fisheye 360° originals only.
	if frm.Fisheye {
		s = fisheyePhotoFilter(s)
	}

	// Find portrait/landscape/square pictures only.
	if frm.Portrait {
		s = s.Where("files.file_portrait = TRUE")
	} else if frm.Landscape {
		s = s.Where("files.file_aspect_ratio > 1.25")
	} else if frm.Square {
		s = s.Where("files.file_aspect_ratio = 1")
	}

	// Filter by file main color.
	if txt.NotEmpty(frm.Color) {
		s = s.Where("files.file_main_color IN (?)", SplitOr(strings.ToLower(frm.Color)))
	}

	// Filter by file codec.
	if txt.NotEmpty(frm.Codec) {
		s = s.Where("files.file_codec IN (?)", SplitOr(strings.ToLower(frm.Codec)))
	}

	// Filter by chroma, which is stored as percent plus one, so that 1 is monochrome and -1 unknown.
	// Chroma values in queries are percentages, and low values exclude monochrome files. Stored values do not
	// exceed 100, so a larger threshold is clamped to it, which also keeps it within the column type.
	if frm.Mono {
		s = s.Where("files.file_chroma = 1")
	} else if frm.Chroma > 9 {
		s = s.Where("files.file_chroma > ?", min(int(frm.Chroma)+1, 100))
	} else if frm.Chroma > 0 {
		s = s.Where("files.file_chroma > 1 AND files.file_chroma <= ?", frm.Chroma+1)
	}

	if frm.Diff != 0 {
		s = s.Where("files.file_diff = ?", frm.Diff)
	}

	// Filter by favorite flag.
	if txt.No(frm.Favorite) {
		s = s.Where("photos.photo_favorite = FALSE")
	} else if txt.NotEmpty(frm.Favorite) {
		s = s.Where("photos.photo_favorite = TRUE")
	}

	// Filter by scan flag.
	if txt.No(frm.Scan) {
		s = s.Where("photos.photo_scan = FALSE")
	} else if txt.NotEmpty(frm.Scan) {
		s = s.Where("photos.photo_scan = TRUE")
	}

	// Filter by stack flag.
	if frm.Stackable {
		s = s.Where("photos.photo_stack > -1")
	} else if frm.Unstacked {
		s = s.Where("photos.photo_stack = -1")
	}

	// Filter by location country.
	if txt.NotEmpty(frm.Country) {
		s = s.Where("photos.photo_country IN (?)", SplitOr(strings.ToLower(frm.Country)))
	}

	// Filter by location state.
	if txt.NotEmpty(frm.State) {
		cond, values := inCond("places.place_state", frm.State)
		s = s.Where(cond, values...)
	}

	// Filter by location city.
	if txt.NotEmpty(frm.City) {
		cond, values := inCond("places.place_city", frm.City)
		s = s.Where(cond, values...)
	}

	// Filter by location category.
	if txt.NotEmpty(frm.Category) {
		s = s.Joins("JOIN cells ON photos.cell_id = cells.id").
			Where("cells.cell_category IN (?)", SplitOr(strings.ToLower(frm.Category)))
	}

	// Filter by media type.
	if txt.NotEmpty(frm.Type) {
		s = s.Where("photos.photo_type IN (?)", SplitOr(strings.ToLower(frm.Type)))
	} else if frm.Document {
		s = s.Where("photos.photo_type = ?", media.Document)
	} else if frm.Image {
		s = s.Where("photos.photo_type = ?", media.Image)
	} else if frm.Raw {
		s = s.Where("photos.photo_type = ?", media.Raw)
	} else if frm.Vector {
		s = s.Where("photos.photo_type = ?", media.Vector)
	} else if frm.Animated {
		s = s.Where("photos.photo_type = ?", media.Animated)
	} else if frm.Audio {
		s = s.Where("photos.photo_type = ?", media.Audio)
	} else if frm.Video {
		s = s.Where("photos.photo_type = ?", media.Video)
	} else if frm.Live {
		s = s.Where("photos.photo_type = ?", media.Live)
	} else if frm.Media {
		s = s.Where("photos.photo_type IN ('live','video','audio','animated')")
	} else if frm.Photo {
		s = s.Where("photos.photo_type IN ('image','raw','live')")
	}

	// Filter by storage path.
	if txt.NotEmpty(frm.Path) {
		p := frm.Path

		p = strings.TrimPrefix(p, "/")

		if strings.HasSuffix(p, "/") {
			s = s.Where("photos.photo_path = ?", p[:len(p)-1])
		} else {
			where, values := OrLike("photos.photo_path", p, true)
			s = s.Where(where, values...)
		}
	}

	// Filter by primary file name without path and extension.
	if txt.NotEmpty(frm.Name) {
		where, names := OrLike("photos.photo_name", frm.Name, true)

		// Omit file path and known extensions.
		for i := range names {
			names[i] = fs.StripKnownExt(path.Base(names[i].(string)))
		}

		s = s.Where(where, names...)
	}

	// Filter by complete file names.
	if txt.NotEmpty(frm.Filename) {
		where, values := OrLike("files.file_name", frm.Filename, true)
		s = s.Where(where, values...)
	}

	// Filter by original file name.
	if txt.NotEmpty(frm.Original) {
		where, values := OrLike("photos.original_name", frm.Original, true)
		s = s.Where(where, values...)
	}

	// Filter by title.
	if txt.NotEmpty(frm.Title) {
		if frm.Title == enum.False {
			s = s.Where("photos.photo_title = ''")
		} else if frm.Title == enum.True {
			s = s.Where("photos.photo_title <> ''")
		} else {
			where, values := OrLike("photos.photo_title", frm.Title, false)
			s = s.Where(where, values...)
		}
	}

	// Filter by caption.
	if txt.NotEmpty(frm.Caption) {
		if frm.Caption == enum.False {
			s = s.Where("photos.photo_caption = ''")
		} else if frm.Caption == enum.True {
			s = s.Where("photos.photo_caption <> ''")
		} else {
			where, values := OrLike("photos.photo_caption", frm.Caption, false)
			s = s.Where(where, values...)
		}
	}

	// Filter by description.
	if txt.NotEmpty(frm.Description) {
		if frm.Description == enum.False {
			s = s.Where("photos.photo_title = '' AND photos.photo_caption = ''")
		} else if frm.Description == enum.True {
			s = s.Where("photos.photo_title <> '' OR photos.photo_caption <> ''")
		} else {
			where, values := OrLikeCols([]string{"photos.photo_title", "photos.photo_caption"}, frm.Description, false)
			s = s.Where(where, values...)
		}
	}

	// Filter by file hash.
	if txt.NotEmpty(frm.Hash) {
		s = s.Where("files.file_hash IN (?)", SplitOr(strings.ToLower(frm.Hash)))
	}

	// Filter by location code.
	if txt.NotEmpty(frm.S2) {
		// S2 Cell ID.
		s2Min, s2Max := s2.PrefixedRange(frm.S2, s2.Level(frm.Dist))
		s = s.Where("photos.cell_id BETWEEN ? AND ?", s2Min, s2Max)
	} else if txt.NotEmpty(frm.Olc) {
		// Open Location Code (OLC).
		s2Min, s2Max := s2.PrefixedRange(pluscode.S2(frm.Olc), s2.Level(frm.Dist))
		s = s.Where("photos.cell_id BETWEEN ? AND ?", s2Min, s2Max)
	}

	// Filter by GPS Bounds (Lat N, Lng E, Lat S, Lng W).
	if latN, lngE, latS, lngW, boundsErr := clean.GPSBounds(frm.Latlng); boundsErr == nil {
		s = s.Where("photos.photo_lat BETWEEN ? AND ?", latS, latN)
		s = s.Where("photos.photo_lng BETWEEN ? AND ?", lngW, lngE)
	}

	// Filter by GPS Latitude range (from +90 to -90 degrees).
	if latN, latS, latErr := clean.GPSLatRange(frm.Lat, frm.Dist); latErr == nil {
		s = s.Where("photos.photo_lat BETWEEN ? AND ?", latS, latN)
	}

	// Filter by GPS Longitude range (from -180 to +180 degrees)
	if lngE, lngW, lngErr := clean.GPSLngRange(frm.Lat, frm.Lng, frm.Dist); lngErr == nil {
		s = s.Where("photos.photo_lng BETWEEN ? AND ?", lngW, lngE)
	}

	// Filter by GPS Altitude (m) range.
	if rangeStart, rangeEnd, rangeErr := txt.IntRange(frm.Alt, -6378000, 1000000000); rangeErr == nil {
		s = s.Where("photos.photo_altitude BETWEEN ? AND ?", rangeStart, rangeEnd)
	}

	// Find pictures added at or after this time (UTC).
	if !frm.Added.IsZero() {
		s = s.Where("photos.created_at >= ?", frm.Added.UTC().Format("2006-01-02 15:04:05"))
	}

	// Find pictures updated at or after this time (UTC).
	if !frm.Updated.IsZero() {
		s = s.Where("photos.updated_at >= ?", frm.Updated.UTC().Format("2006-01-02 15:04:05"))
	}

	// Find pictures edited at or after this time (UTC).
	if !frm.Edited.IsZero() {
		s = s.Where("photos.edited_at >= ?", frm.Edited.UTC().Format("2006-01-02 15:04:05"))
	}

	// Find pictures taken on the specified date.
	if !frm.Taken.IsZero() {
		s = s.Where("DATE(photos.taken_at) = DATE(?)", frm.Taken.UTC().Format("2006-01-02"))
	}

	// Finds pictures taken before this date.
	if !frm.Before.IsZero() {
		s = s.Where("photos.taken_at < ?", frm.Before.UTC().Format("2006-01-02"))
	}

	// Finds pictures taken on or after this date.
	if !frm.After.IsZero() {
		s = s.Where("photos.taken_at >= ?", frm.After.UTC().Format("2006-01-02"))
	}

	// Find stacks only.
	if frm.Stack {
		s = s.Where("photos.id IN (SELECT a.photo_id FROM files a JOIN files b ON a.id != b.id AND a.photo_id = b.photo_id AND a.file_type = b.file_type WHERE a.file_type='jpg')")
	}

	// Find photos in albums or not in an album, unless search results are limited to a scope.
	if frm.Scope == "" {
		if frm.Unsorted {
			s = s.Where("photos.photo_uid NOT IN (SELECT photo_uid FROM photos_albums pa JOIN albums a ON a.album_uid = pa.album_uid WHERE pa.hidden = FALSE AND a.deleted_at IS NULL)")
		} else if txt.NotEmpty(frm.Album) {
			v := clean.SqlLike(strings.Trim(frm.Album, "*%")) + "%"
			// Slugs are stored as lowercase binary strings, so the value must be
			// folded to match on MySQL/MariaDB as well.
			s = s.Where("photos.photo_uid IN (SELECT pa.photo_uid FROM photos_albums pa JOIN albums a ON a.album_uid = pa.album_uid AND pa.hidden = FALSE WHERE ("+likeCond("a.album_title", false)+" OR "+likeCond("a.album_slug", true)+"))", v, strings.ToLower(v))
		} else if txt.NotEmpty(frm.Albums) {
			wheres, values := LikeAnyWord("a.album_title", frm.Albums, false)
			for i, where := range wheres {
				s = s.Where("photos.photo_uid IN (SELECT pa.photo_uid FROM photos_albums pa JOIN albums a ON a.album_uid = pa.album_uid AND pa.hidden = FALSE WHERE (?))", gorm.Expr(where, values[i]...))
			}
		}
	}

	// Count unique matching photos without loading any results.
	if countOnly {
		var total int64
		photoIDs := s.Session(&gorm.Session{}).Select("DISTINCT photos.id")

		if err = Db().Raw("SELECT COUNT(*) FROM (?) AS photo_count", photoIDs).Scan(&total).Error; err != nil {
			return PhotoResults{}, 0, err
		}

		log.Debugf("photos: found %d for %s [%s]", total, frm.SerializeAll(), time.Since(start))

		return PhotoResults{}, int(total), nil
	}

	// Search result count and offset.
	if frm.Count <= 0 || frm.Count > MaxResults {
		frm.Count = MaxResults
	}

	s = s.Limit(frm.Count).Offset(frm.Offset)

	// Query database.
	results = make(PhotoResults, 0)

	if err = s.Scan(&results).Error; err != nil {
		return results, 0, err
	}

	// Log number of results.
	log.Debugf("photos: found %s for %s [%s]", english.Plural(len(results), "result", "results"), frm.SerializeAll(), time.Since(start))

	// Merge files that belong to the same photo.
	if frm.Merged {
		// Return merged files.
		return results.Merge()
	}

	// Return unmerged files.
	return results, len(results), nil
}

// searchPhotoWords maps a shortcut term in frm.Query to its filter and matches the remaining words
// against the keywords index and label names.
func searchPhotoWords(s *gorm.DB, frm *form.SearchPhotos) *gorm.DB {
	// Set search filters based on search terms. Shortcut terms only set filters without a detail tag.
	if terms := txt.SearchTerms(frm.Query); frm.Query != "" && len(terms) == 0 {
		if frm.Title == "" && frm.Caption == "" && frm.Description == "" {
			frm.Description = fmt.Sprintf("%s*", strings.Trim(frm.Query, "%*"))
			frm.Query = ""
		}
	} else if len(terms) > 0 {
		switch {
		case terms["faces"]:
			frm.Query = strings.ReplaceAll(frm.Query, "faces", "")
			frm.Faces = "true"
		case terms["people"]:
			frm.Query = strings.ReplaceAll(frm.Query, "people", "")
			frm.Faces = "true"
		case terms["videos"]:
			frm.Query = strings.ReplaceAll(frm.Query, "videos", "")
			frm.Video = true
		case terms["video"]:
			frm.Query = strings.ReplaceAll(frm.Query, "video", "")
			frm.Video = true
		case terms["audio"]:
			frm.Query = strings.ReplaceAll(frm.Query, "audio", "")
			frm.Audio = true
		case terms["sounds"]:
			frm.Query = strings.ReplaceAll(frm.Query, "sounds", "")
			frm.Audio = true
		case terms["documents"]:
			frm.Query = strings.ReplaceAll(frm.Query, "documents", "")
			frm.Document = true
		case terms["document"]:
			frm.Query = strings.ReplaceAll(frm.Query, "document", "")
			frm.Document = true
		case terms["vectors"]:
			frm.Query = strings.ReplaceAll(frm.Query, "vectors", "")
			frm.Vector = true
		case terms["vector"]:
			frm.Query = strings.ReplaceAll(frm.Query, "vector", "")
			frm.Vector = true
		case terms["animated"]:
			frm.Query = strings.ReplaceAll(frm.Query, "animated", "")
			frm.Animated = true
		case terms["gifs"]:
			frm.Query = strings.ReplaceAll(frm.Query, "gifs", "")
			frm.Animated = true
		case terms["gif"]:
			frm.Query = strings.ReplaceAll(frm.Query, "gif", "")
			frm.Animated = true
		case terms["live"]:
			frm.Query = strings.ReplaceAll(frm.Query, "live", "")
			frm.Live = true
		case terms["raws"]:
			frm.Query = strings.ReplaceAll(frm.Query, "raws", "")
			frm.Raw = true
		case terms["raw"]:
			frm.Query = strings.ReplaceAll(frm.Query, "raw", "")
			frm.Raw = true
		case terms["favorites"]:
			frm.Query = strings.ReplaceAll(frm.Query, "favorites", "")
			frm.Favorite = "true"
		case terms["stacks"]:
			frm.Query = strings.ReplaceAll(frm.Query, "stacks", "")
			frm.Stack = true
		case terms["panoramas"]:
			frm.Query = strings.ReplaceAll(frm.Query, "panoramas", "")
			frm.Panorama = true
		case terms["fisheye"]:
			frm.Query = strings.ReplaceAll(frm.Query, "fisheye", "")
			frm.Fisheye = true
		case terms["scans"]:
			frm.Query = strings.ReplaceAll(frm.Query, "scans", "")
			frm.Scan = "true"
		case terms["monochrome"]:
			frm.Query = strings.ReplaceAll(frm.Query, "monochrome", "")
			frm.Mono = true
		case terms["mono"]:
			frm.Query = strings.ReplaceAll(frm.Query, "mono", "")
			frm.Mono = true
		}
	}

	// Filter by query string.
	if frm.Query != "" {
		if labelIds, labelsErr := entity.FindLabelIDs(frm.Query, " ", true); labelsErr != nil || len(labelIds) == 0 {
			log.Tracef("search: label %s not found, using fuzzy search", clean.LogLower(frm.Query))

			wheres, values := LikeAnyKeyword("k.keyword", frm.Query, false)
			for i, where := range wheres {
				s = s.Where("files.photo_id IN (SELECT pk.photo_id FROM keywords k JOIN photos_keywords pk ON k.id = pk.keyword_id WHERE (?))", gorm.Expr(where, values[i]...))
			}
		} else {
			if wheres, values := LikeAnyKeyword("k.keyword", frm.Query, false); len(wheres) > 0 {
				for i, where := range wheres {
					s = s.Where("files.photo_id IN (SELECT pk.photo_id FROM keywords k JOIN photos_keywords pk ON k.id = pk.keyword_id WHERE (?)) OR "+
						"files.photo_id IN (SELECT pl.photo_id FROM photos_labels pl WHERE pl.uncertainty < 100 AND pl.label_id IN (?))", gorm.Expr(where, values[i]...), labelIds)
				}
			} else {
				s = s.Where("files.photo_id IN (SELECT pl.photo_id FROM photos_labels pl WHERE pl.uncertainty < 100 AND pl.label_id IN (?))", labelIds)
			}
		}
	}

	return s
}
