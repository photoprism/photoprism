package query

import (
	"database/sql"

	"github.com/photoprism/photoprism/internal/entity"
)

// HashMap records the existence of hashes for originals or thumbnails.
type HashMap map[string]bool

// CountFileHashes counts distinct file hashes.
func CountFileHashes() (count int) {
	var n int64

	if err := UnscopedDb().
		Table(entity.File{}.TableName()).
		Where("file_missing = FALSE AND deleted_at IS NULL").
		Select("COUNT(DISTINCT(file_hash))").Count(&n).Error; err != nil {
		log.Errorf("files: %s (count hashes)", err)
	}

	return int(n)
}

// FetchHashMap populates a hash map from the database.
func FetchHashMap(rows *sql.Rows, result HashMap, hashLen int) (err error) {
	defer func(rows *sql.Rows) {
		err = rows.Close()
	}(rows)

	for rows.Next() {
		var h string

		if err = rows.Scan(&h); err != nil {
			return err
		} else if len(h) > hashLen {
			result[h[:hashLen]] = true
		} else if h != "" {
			result[h] = true
		}
	}

	return nil
}

// FileHashMap returns a map of all known file hashes.
func FileHashMap() (result HashMap, err error) {
	count := CountFileHashes()

	result = make(HashMap, count)

	if rows, err := UnscopedDb().
		Table(entity.File{}.TableName()).
		Where("file_missing = FALSE AND deleted_at IS NULL").
		Where("file_hash IS NOT NULL AND file_hash <> ''").
		Select("file_hash").Rows(); err != nil {
		return result, err
	} else if err := FetchHashMap(rows, result, 40); err != nil {
		return result, err
	}

	return result, err
}

// ThumbHashMap returns a map of all known thumb file hashes.
func ThumbHashMap() (result HashMap, err error) {
	result = make(HashMap)

	for _, src := range ThumbSources {
		if rows, err := UnscopedDb().
			Table(src.TableName()).
			Where("thumb IS NOT NULL AND thumb <> ''").
			Select("thumb").Rows(); err != nil {
			return result, err
		} else if err := FetchHashMap(rows, result, 40); err != nil {
			return result, err
		}
	}

	return result, nil
}

// FileHashInUse reports whether a files row that is not deleted has the hash, so that cache files read for a
// file with this hash, such as its ExifTool export, must be kept; it also does if the check fails.
func FileHashInUse(hash string) bool {
	if hash == "" {
		return false
	}

	var ids []uint

	if err := UnscopedDb().Table(entity.File{}.TableName()).
		Where("file_hash = ? AND deleted_at IS NULL", hash).
		Limit(1).Pluck("id", &ids).Error; err != nil {
		log.Errorf("files: %s (find hash)", err)
		return true
	}

	return len(ids) > 0
}
