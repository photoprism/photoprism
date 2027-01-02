package search

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// AlbumTypeResource returns the ACL resource that governs the albums of the type, or the default resource for
// an unknown or empty type.
func AlbumTypeResource(albumType string) acl.Resource {
	switch albumType {
	case entity.AlbumManual:
		return acl.ResourceAlbums
	case entity.AlbumFolder:
		return acl.ResourceFolders
	case entity.AlbumMoment:
		return acl.ResourceMoments
	case entity.AlbumMonth:
		return acl.ResourceCalendar
	case entity.AlbumState:
		return acl.ResourcePlaces
	default:
		return acl.ResourceDefault
	}
}

// Albums finds AlbumResults based on the search form without checking rights or permissions.
func Albums(frm form.SearchAlbums) (results AlbumResults, err error) {
	return UserAlbums(frm, nil)
}

// UserAlbums finds AlbumResults based on the search form and user session.
func UserAlbums(frm form.SearchAlbums, sess *entity.Session) (results AlbumResults, err error) {
	start := time.Now()

	// A search that can match nothing still runs the permission check below.
	noMatch := false

	if err = frm.ParseQueryString(); errors.Is(err, form.ErrNoMatch) {
		noMatch = true
	} else if err != nil {
		log.Debugf("albums: %s", err)
		return AlbumResults{}, err
	}

	// Base query.
	s := UnscopedDb().Table("albums").
		Select("albums.*, cp.photo_count, cl.link_count, CASE WHEN albums.album_year = 0 THEN 0 ELSE 1 END AS has_year, CASE WHEN albums.album_location = '' THEN 1 ELSE 0 END AS no_location").
		Joins("LEFT JOIN (SELECT album_uid, count(photo_uid) AS photo_count FROM photos_albums WHERE hidden = FALSE AND missing = FALSE GROUP BY album_uid) AS cp ON cp.album_uid = albums.album_uid").
		Joins("LEFT JOIN (SELECT share_uid, count(share_uid) AS link_count FROM links GROUP BY share_uid) AS cl ON cl.share_uid = albums.album_uid").
		Where("albums.deleted_at IS NULL")

	// Parse UIDs from filter.
	var uids []string
	if txt.NotEmpty(frm.UID) {
		if frmUids := SplitOr(strings.ToLower(frm.UID)); rnd.ContainsUID(frmUids, entity.AlbumUID) {
			uids = frmUids
		}
	}

	// Check session permissions and apply as needed.
	if sess != nil {
		user := sess.GetUser()

		// Determine resource to check. When no album type is given and the UID filter is used, default to
		// the "albums" resource, so requests from roles without default access to all resources are not denied.
		aclResource := AlbumTypeResource(frm.Type)

		if aclResource == acl.ResourceDefault && len(uids) > 0 {
			aclResource = acl.ResourceAlbums
		}

		// Check the session's effective permissions: for a client session, the intersection of the
		// client and user roles.
		if sess.DeniesAll(aclResource, acl.Permissions{acl.AccessAll, acl.AccessLibrary, acl.AccessShared, acl.AccessOwn}) {
			return AlbumResults{}, ErrForbidden
		}

		// Limit results by UID, owner and path. The unlimited branch asks albums as well as the
		// type's own resource, so it cannot admit a row a read by uid refuses.
		reach := acl.Permissions{acl.AccessAll, acl.AccessLibrary}

		if sess.GrantsAny(aclResource, reach) && sess.GrantsAny(acl.ResourceAlbums, reach) {
			// Whole-library reach needs no limitation.
		} else if sess.IsVisitor() || sess.NotRegistered() {
			s = s.Where("albums.album_uid IN (?) OR albums.published_at > ?", sess.SharedUIDs(), entity.Now())
		} else {
			s = s.Where("albums.album_uid IN (?) OR albums.created_by = ? OR albums.published_at > ?", sess.SharedUIDs(), user.UserUID, entity.Now())
		}

		// Exclude private content?
		if sess.Denies(acl.ResourcePhotos, acl.AccessPrivate) || sess.Denies(aclResource, acl.AccessPrivate) {
			frm.Public = true
			frm.Private = false
		}
	}

	if noMatch {
		return AlbumResults{}, nil
	}

	// Set sort order.
	frm.Order, frm.Reverse = sortby.Resolve(frm.Order, frm.Reverse)

	switch frm.Order {
	case sortby.Count:
		s = s.Order(OrderExprNulls("photo_count DESC, albums.album_title, albums.album_uid DESC", frm.Reverse))
	case sortby.Moment, sortby.Newest:
		switch frm.Type {
		case entity.AlbumManual, entity.AlbumState:
			s = s.Order(OrderExpr("albums.album_uid DESC", frm.Reverse))
		default:
			// Albums without a year stay last in both directions.
			s = s.Order("has_year DESC").Order(OrderExpr("albums.album_year DESC, albums.album_month DESC, albums.album_day DESC, albums.album_title, albums.album_uid DESC", frm.Reverse))
		}
	case sortby.Added:
		s = s.Order(OrderExpr("albums.album_uid DESC", frm.Reverse))
	case sortby.Edited:
		s = s.Order(OrderExpr("albums.updated_at DESC, albums.album_uid DESC", frm.Reverse))
	case sortby.Place:
		// Albums without a location stay last in both directions.
		s = s.Order("no_location").Order(OrderExpr("albums.album_location ASC, has_year, albums.album_year DESC, albums.album_month ASC, albums.album_day ASC, albums.album_title, albums.album_uid DESC", frm.Reverse))
	case sortby.Path:
		s = s.Order(OrderExpr("albums.album_path ASC, albums.album_uid DESC", frm.Reverse))
	case sortby.Category:
		s = s.Order(OrderExpr("albums.album_category ASC, albums.album_title ASC, albums.album_uid DESC", frm.Reverse))
	case sortby.Slug:
		s = s.Order(OrderExpr("albums.album_slug ASC, albums.album_uid DESC", frm.Reverse))
	case sortby.Favorites:
		switch frm.Type {
		case entity.AlbumFolder:
			s = s.Order(OrderExpr("albums.album_favorite DESC, albums.album_path ASC, albums.album_uid DESC", frm.Reverse))
		case entity.AlbumMonth:
			s = s.Order(OrderExpr("albums.album_favorite DESC, albums.album_year DESC, albums.album_month DESC, albums.album_day DESC, albums.album_title, albums.album_uid DESC", frm.Reverse))
		default:
			s = s.Order(OrderExpr("albums.album_favorite DESC, albums.album_title ASC, albums.album_uid DESC", frm.Reverse))
		}
	case sortby.Name:
		if frm.Type == entity.AlbumFolder {
			s = s.Order(OrderExpr("albums.album_path ASC, albums.album_uid DESC", frm.Reverse))
		} else {
			s = s.Order(OrderExpr("albums.album_title ASC, albums.album_uid DESC", frm.Reverse))
		}
	default:
		s = s.Order(OrderExpr("albums.album_favorite DESC, albums.album_title ASC, albums.album_uid DESC", frm.Reverse))
	}

	// Find specific UIDs only?
	if len(uids) > 0 {
		s = s.Where("albums.album_uid IN (?)", uids)
	}

	// Filter by title or path?
	if txt.NotEmpty(frm.Query) {
		q := "%" + clean.SqlLike(strings.Trim(frm.Query, " *%")) + "%"

		if frm.Type == entity.AlbumFolder {
			// album_path is VARBINARY and matched case-insensitively so a lowercased query still
			// finds uppercase folder paths; album_title and album_location are VARCHAR (already
			// case-insensitive).
			s = s.Where(likeCond("albums.album_title", false)+" OR "+likeCond("albums.album_location", false)+" OR "+PathLike(entity.DbDialect(), "albums.album_path"), q, q, q)
		} else {
			s = s.Where(likeCond("albums.album_title", false)+" OR "+likeCond("albums.album_location", false), q, q)
		}
	}

	// Filter private albums.
	if frm.Public {
		s = s.Where("albums.album_private = FALSE AND (albums.album_type <> 'folder' OR albums.album_path IN (SELECT photo_path FROM photos WHERE photo_private = FALSE AND photo_quality > -1 AND deleted_at IS NULL))")
	} else {
		s = s.Where("albums.album_type <> 'folder' OR albums.album_path IN (SELECT photo_path FROM photos WHERE photo_quality > -1 AND deleted_at IS NULL)")
	}

	if txt.NotEmpty(frm.Type) {
		s = s.Where("albums.album_type IN (?)", strings.Split(frm.Type, txt.Or))
	}

	if txt.NotEmpty(frm.Category) {
		s = s.Where("albums.album_category IN (?)", strings.Split(frm.Category, txt.Or))
	}

	if txt.NotEmpty(frm.Location) {
		s = s.Where("albums.album_location IN (?)", strings.Split(frm.Location, txt.Or))
	}

	if txt.NotEmpty(frm.Country) {
		s = s.Where("albums.album_country IN (?)", strings.Split(frm.Country, txt.Or))
	}

	// Favorites only?
	if frm.Favorite {
		s = s.Where("albums.album_favorite = TRUE")
	}

	// Filter by year?
	if txt.NotEmpty(frm.Year) {
		// Filter by the pictures included if it is a manually managed album, as these do not have an explicit
		// year assigned to them, unlike calendar albums and moments for example.
		w, v := AnyInt("albums.album_year", frm.Year, txt.Or, entity.UnknownYear, txt.YearMax)
		if frm.Type == entity.AlbumManual {
			s = s.Where("? OR albums.album_uid IN (SELECT DISTINCT pay.album_uid FROM photos_albums pay "+
				"JOIN photos py ON pay.photo_uid = py.photo_uid WHERE py.photo_year IN (?) AND pay.hidden = FALSE AND pay.missing = FALSE)",
				gorm.Expr(w, v...), strings.Split(frm.Year, txt.Or))
		} else {
			s = s.Where(w, v...)
		}
	}

	// Filter by month?
	if txt.NotEmpty(frm.Month) {
		w, v := AnyInt("albums.album_month", frm.Month, txt.Or, entity.UnknownMonth, txt.MonthMax)
		s = s.Where(w, v...)
	}

	// Filter by day?
	if txt.NotEmpty(frm.Day) {
		w, v := AnyInt("albums.album_day", frm.Day, txt.Or, entity.UnknownDay, txt.DayMax)
		s = s.Where(w, v...)
	}

	// Limit result count.
	if frm.Count > 0 && frm.Count <= MaxResults {
		s = s.Limit(frm.Count).Offset(frm.Offset)
	} else {
		s = s.Limit(MaxResults).Offset(frm.Offset)
	}

	// Query database.
	results = make(AlbumResults, 0)

	if result := s.Scan(&results); result.Error != nil {
		return results, result.Error
	}

	// Count photos of filter-based albums, such as folder, moment, month, and state albums. Albums without a
	// filter link their photos in photos_albums, which the query above already counts.
	for i := range results {
		if results[i].AlbumFilter == "" {
			continue
		}

		count, countErr := AlbumPhotoCount(entity.Album{
			AlbumUID:    results[i].AlbumUID,
			AlbumFilter: results[i].AlbumFilter,
		})

		if countErr != nil {
			log.Debugf("albums: failed to count photos in %s (%s)", clean.Log(results[i].AlbumUID), clean.Error(countErr))
			continue
		}

		results[i].PhotoCount = count
	}

	// Re-sort by the final photo count, since the query can only order by the count from photos_albums.
	if frm.Order == sortby.Count {
		sort.SliceStable(results, func(i, j int) bool {
			if frm.Reverse {
				return results[i].PhotoCount < results[j].PhotoCount
			}

			return results[i].PhotoCount > results[j].PhotoCount
		})
	}

	// Log number of results.
	log.Debugf("albums: found %s [%s]", english.Plural(len(results), "result", "results"), time.Since(start))

	return results, nil
}

// AlbumPhotoCount returns the number of unique photos in a filter-based album, or zero if it has no filter.
func AlbumPhotoCount(a entity.Album) (count int, err error) {
	if a.AlbumFilter == "" {
		return 0, nil
	}

	return PhotoCount(form.SearchPhotos{
		Album:  a.AlbumUID,
		Filter: a.AlbumFilter,
	})
}
