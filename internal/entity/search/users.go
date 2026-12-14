package search

import (
	"errors"
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// Users finds user accounts based on the specified search parameters.
func Users(frm form.SearchUsers) (result entity.Users, err error) {
	result = entity.Users{}

	// Parse query string and filter.
	if err = frm.ParseQueryString(); errors.Is(err, form.ErrNoMatch) {
		return result, nil
	} else if err != nil {
		log.Debugf("users: %s", err)
		return result, ErrBadRequest
	}

	// Set search filters based on search terms.
	if terms := txt.SearchTerms(frm.Query); frm.Query != "" && len(terms) > 0 {
		switch {
		case terms["all"]:
			frm.Query = strings.ReplaceAll(frm.Query, "all", "")
			frm.All = true
		case terms["deleted"]:
			frm.Query = strings.ReplaceAll(frm.Query, "deleted", "")
			frm.Deleted = true
		}
	}

	stmt := UnscopedDb()

	// Normalize the order key and apply an explicit "-asc" or "-desc" suffix.
	frm.Order, frm.Reverse = sortby.Resolve(frm.Order, frm.Reverse)

	search := strings.TrimSpace(frm.Query)
	sortOrder := frm.Order
	limit := frm.Count
	offset := frm.Offset

	if frm.All {
		// Don't filter.
	} else if id := txt.Int(search); id != 0 {
		stmt = stmt.Where("id = ?", id)
	} else if rnd.IsUID(search, entity.UserUID) {
		stmt = stmt.Where("user_uid = ?", search)
	} else if search != "" {
		like := clean.SqlLike(search) + "%"
		stmt = stmt.Where(clean.SqlLikeAny(entity.DbDialect(), false, "user_name", "user_email", "display_name"), like, like, like)
	} else {
		stmt = stmt.Where("id > 0")
	}

	// Find accounts linked to an OIDC subject of the issuer, or of no recorded issuer; without an issuer, of any.
	if authID := frm.Auth(); authID != "" {
		stmt = entity.WhereAuthIssuer(stmt.Where("auth_provider = ? AND auth_id = ?", authn.ProviderOIDC.String(), authID), frm.Issuer())
	}

	// Find deleted user accounts?
	if frm.Deleted {
		stmt = stmt.Where("deleted_at IS NOT NULL")
	} else if !frm.All {
		stmt = stmt.Where("deleted_at IS NULL")
	}

	switch sortOrder {
	case sortby.Name:
		sortOrder = OrderExprNulls("user_name ASC, id ASC", frm.Reverse)
	case sortby.DisplayName:
		sortOrder = OrderExprNulls("display_name ASC, id ASC", frm.Reverse)
	case sortby.Login, sortby.LoginAt:
		sortOrder = OrderExprNulls("login_at DESC, id ASC", frm.Reverse)
	case sortby.Created, sortby.CreatedAt:
		sortOrder = OrderExprNulls("created_at ASC, id ASC", frm.Reverse)
	case sortby.Updated, sortby.UpdatedAt:
		sortOrder = OrderExprNulls("updated_at DESC, id ASC", frm.Reverse)
	case sortby.Deleted, sortby.DeletedAt:
		sortOrder = OrderExprNulls("deleted_at DESC, created_at DESC, id ASC", frm.Reverse)
	case sortby.Email:
		sortOrder = OrderExprNulls("user_email ASC, id ASC", frm.Reverse)
	default:
		sortOrder = OrderExprNulls("user_name ASC, id ASC", frm.Reverse)
	}

	if limit > 0 {
		stmt = stmt.Limit(limit)

		if offset > 0 {
			stmt = stmt.Offset(offset)
		}
	}

	err = stmt.Order(sortOrder).Find(&result).Error

	return result, err
}
