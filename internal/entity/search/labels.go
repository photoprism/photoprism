package search

import (
	"errors"
	"strings"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/txt"
)

// LabelsPublicOnly reports whether the session may see public labels only, because it has no account or is not
// granted private access to labels, which for a client session includes its client role.
func LabelsPublicOnly(sess *entity.Session) bool {
	return sess != nil && (sess.NoUser() || sess.Denies(acl.ResourceLabels, acl.AccessPrivate))
}

// UserLabels searches labels like Labels and returns only public labels if LabelsPublicOnly applies to the session.
func UserLabels(frm form.SearchLabels, sess *entity.Session) (results []Label, err error) {
	return searchLabels(frm, LabelsPublicOnly(sess))
}

// Labels searches labels based on their name.
func Labels(frm form.SearchLabels) (results []Label, err error) {
	return searchLabels(frm, false)
}

// searchLabels searches labels, and returns only public labels if publicOnly is set, whatever the query sets.
func searchLabels(frm form.SearchLabels, publicOnly bool) (results []Label, err error) {
	if err = frm.ParseQueryString(); errors.Is(err, form.ErrNoMatch) {
		return []Label{}, nil
	} else if err != nil {
		return results, err
	}

	if publicOnly {
		frm.NSFW = false
		frm.Public = true
	}

	s := UnscopedDb()
	// s.LogMode(true)

	// Base query.
	s = s.Table("labels").
		Select(`labels.*`).
		Where("labels.deleted_at IS NULL").
		Where("labels.photo_count > 0").
		Group("labels.id")

	// Filter private labels.
	if frm.Public {
		s = s.Where("labels.label_nsfw = FALSE")
	} else if frm.NSFW {
		s = s.Where("labels.label_nsfw = TRUE")
	}

	// Limit result count.
	if frm.Count > 0 && frm.Count <= MaxResults {
		s = s.Limit(frm.Count).Offset(frm.Offset)
	} else {
		s = s.Limit(MaxResults).Offset(frm.Offset)
	}

	// Set sort order.
	frm.Order, frm.Reverse = sortby.Resolve(frm.Order, frm.Reverse)

	switch frm.Order {
	case sortby.Slug:
		s = s.Order(OrderExpr("custom_slug ASC, labels.photo_count DESC", frm.Reverse))
	case sortby.Count:
		s = s.Order(OrderExpr("labels.photo_count DESC, custom_slug ASC", frm.Reverse))
	default:
		s = s.Order(OrderExpr("labels.label_favorite DESC, labels.label_priority DESC, labels.photo_count DESC, custom_slug ASC", frm.Reverse))
	}

	if frm.UID != "" {
		s = s.Where("labels.label_uid IN (?)", strings.Split(strings.ToLower(frm.UID), txt.Or))

		results = make([]Label, 0)

		if result := s.Scan(&results); result.Error != nil {
			return results, result.Error
		}

		return results, nil
	}

	if frm.Query != "" {
		likeString := "%" + clean.SqlLike(frm.Query) + "%"

		if labelIds, findErr := entity.FindLabelIDs(frm.Query, " ", true); findErr != nil || len(labelIds) == 0 {
			log.Infof("search: label %s not found", clean.Log(frm.Query))

			s = s.Where(clean.SqlLikeCond(entity.DbDialect(), false, "labels.label_name"), likeString)
		} else {
			log.Infof("search: label %s resolves to %d labels", clean.Log(frm.Query), len(labelIds))

			s = s.Where("labels.id IN (?)", labelIds)
		}
	}

	if frm.Favorite {
		s = s.Where("labels.label_favorite = TRUE")
	}

	if frm.Query == "" && !frm.All {
		s = s.Where("(labels.label_priority >= 0 AND labels.photo_count > 1 OR labels.label_favorite = TRUE)")
	}

	results = make([]Label, 0)

	if result := s.Scan(&results); result.Error != nil {
		return results, result.Error
	}

	return results, nil
}
