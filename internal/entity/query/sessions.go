package query

import (
	"errors"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// ErrInvalidSessionID is returned by Session for an identifier that cannot name a session.
var ErrInvalidSessionID = errors.New("invalid session id")

// Session finds an existing session by its id.
func Session(id string) (result entity.Session, err error) {
	switch l := len(id); {
	case l < 6 || l > 2048:
		return result, ErrInvalidSessionID
	case rnd.IsRefID(id):
		err = Db().Where("ref_id = ?", id).First(&result).Error
	case rnd.IsSessionID(id):
		err = Db().Where("id = ?", id).First(&result).Error
	default:
		err = Db().Where("id = ?", rnd.SessionID(id)).First(&result).Error
	}

	return result, err
}

// Sessions finds user sessions and returns them. A search whose removed NUL bytes and invalid UTF-8 leave
// nothing usable matches nothing, and its length is bounded like other search terms.
func Sessions(limit, offset int, sortOrder, search string) (result entity.Sessions, err error) {
	result = entity.Sessions{}
	stmt := Db()

	var ok bool

	if search, ok = clean.SearchFilterTerms(search); !ok {
		return result, nil
	}

	switch {
	case search == "expired":
		stmt = stmt.Where("sess_expires > 0 AND sess_expires < ?", unix.Now())
	case rnd.IsSessionID(search):
		stmt = stmt.Where("id = ?", search)
	case rnd.IsAuthToken(search):
		stmt = stmt.Where("id = ?", rnd.SessionID(search))
	case rnd.IsUID(search, entity.UserUID):
		stmt = stmt.Where("user_uid = ?", search)
	case search != "":
		like := clean.SqlLike(search) + "%"
		stmt = stmt.Where("("+clean.SqlLikeCond(DbDialect(), false, "user_name")+" OR "+clean.SqlLikeCond(DbDialect(), true, "auth_provider")+")", like, like)
	}

	if sortOrder == "" {
		sortOrder = "last_active DESC, created_at DESC, user_name"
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
