package query

import (
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// RegisteredUsers finds all registered users.
func RegisteredUsers() (result entity.Users) {
	if err := Db().Where("id > 0").Find(&result).Error; err != nil {
		log.Errorf("users: %s (find)", err)
	}

	return result
}

// CountUsers returns the number of users based on the specified filter options.
func CountUsers(registered, active bool, includeRoles, excludeRoles []string) (count int) {
	count, err := CountUsersErr(registered, active, includeRoles, excludeRoles)

	if err != nil {
		log.Errorf("users: %s (count)", err)
	}

	return count
}

// CountUsersErr returns the number of users like CountUsers, and the error if they could not be counted.
func CountUsersErr(registered, active bool, includeRoles, excludeRoles []string) (count int, err error) {
	if !Db().Migrator().HasTable("auth_users") {
		return 0, nil
	}

	stmt := Db().Model(&entity.Users{})

	if registered {
		stmt = stmt.Where("id > 0")
	}

	if active {
		stmt = stmt.Where("(can_login = TRUE OR webdav = TRUE) AND user_name <> ''")
	}

	if len(includeRoles) > 0 {
		stmt = stmt.Where("user_role IN (?)", includeRoles)
	} else if len(excludeRoles) > 0 {
		stmt = stmt.Where("user_role NOT IN (?)", excludeRoles)
	}

	var n int64

	if err = stmt.Count(&n).Error; err != nil {
		return 0, err
	}

	return int(n), nil
}

// Users finds user accounts based on the specified parameters. A search whose removed NUL bytes and invalid
// UTF-8 leave nothing usable matches nothing, and its length is bounded like other search terms.
func Users(limit, offset int, sortOrder, search string, deleted bool) (result entity.Users, err error) {
	result = entity.Users{}
	stmt := UnscopedDb()

	var ok bool

	if search, ok = clean.SearchFilterTerms(search); !ok {
		return result, nil
	}

	// Filter user accounts to be returned.
	switch id := txt.Int(search); {
	case search == "all":
		// Don't filter.
	case id != 0:
		stmt = stmt.Where("id = ?", id)
	case rnd.IsUID(search, entity.UserUID):
		stmt = stmt.Where("user_uid = ?", search)
	case search != "":
		like := clean.SqlLike(search) + "%"
		stmt = stmt.Where(clean.SqlLikeAny(DbDialect(), false, "user_name", "user_email", "display_name"), like, like, like)
	default:
		stmt = stmt.Where("id > 0")
	}

	// Hide deleted user accounts?
	if !deleted {
		stmt = stmt.Where("deleted_at IS NULL")
	}

	// Set result sort order.
	if sortOrder == "" {
		sortOrder = "id"
	}

	// Limit number of results.
	if limit > 0 {
		stmt = stmt.Limit(limit)

		if offset > 0 {
			stmt = stmt.Offset(offset)
		}
	}

	err = stmt.Order(sortOrder).Find(&result).Error

	return result, err
}
