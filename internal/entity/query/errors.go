package query

import (
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
)

// Errors returns the error log filtered with an optional search string. A search whose removed NUL bytes and
// invalid UTF-8 leave nothing usable matches nothing, and its length is bounded like other search terms.
func Errors(limit, offset int, search string) (results entity.Errors, err error) {
	stmt := Db()

	var ok bool

	if search, ok = clean.SearchFilterTerms(search); !ok {
		return entity.Errors{}, nil
	}

	switch {
	case search == "error" || search == "errors":
		stmt = stmt.Where("error_level = 'error'")
	case search == "warning" || search == "warnings":
		stmt = stmt.Where("error_level = 'warning'")
	case len(search) >= 3:
		stmt = stmt.Where(LikeCond("error_message", true), "%"+clean.SqlLike(search)+"%")
	}

	err = stmt.Order("error_time DESC").Limit(limit).Offset(offset).Find(&results).Error

	return results, err
}

// DeleteErrors removes all entries from the errors table.
func DeleteErrors() (err error) {
	return UnscopedDb().Where("1 = 1").Delete(&entity.Error{}).Error
}
