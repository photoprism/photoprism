package query

import (
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
)

// PhotoAlbumUIDs returns the sorted UIDs of the albums that contain each of the pictures, without deleted albums and
// hidden entries. Pictures that are in no album are missing in the result.
func PhotoAlbumUIDs(photoUIDs []string) (result map[string][]string, err error) {
	return photoAlbumUIDs(photoUIDs, "pa.hidden = FALSE AND pa.missing = FALSE")
}

// PhotoAlbumEntryUIDs is PhotoAlbumUIDs with the entries that are marked as missing, e.g. of hidden or removed pictures. The
// mark can remain after a picture was restored, while its albums show it again.
func PhotoAlbumEntryUIDs(photoUIDs []string) (result map[string][]string, err error) {
	return photoAlbumUIDs(photoUIDs, "pa.hidden = FALSE")
}

// PhotoHiddenAlbumUIDs returns the sorted UIDs of the albums with a filter from which each of the pictures was removed.
func PhotoHiddenAlbumUIDs(photoUIDs []string) (result map[string][]string, err error) {
	return photoAlbumUIDs(photoUIDs, "pa.hidden = TRUE AND a.album_filter <> ''")
}

// photoAlbumUIDs returns the sorted UIDs of the albums whose entries for the pictures match the condition.
func photoAlbumUIDs(photoUIDs []string, cond string) (result map[string][]string, err error) {
	result = make(map[string][]string, len(photoUIDs))

	for chunk := range slices.Chunk(photoUIDs, BatchSize()) {
		var rows []struct{ PhotoUID, AlbumUID string }

		if err = UnscopedDb().Table(entity.PhotoAlbum{}.TableName()+" pa").
			Select("pa.photo_uid AS photo_uid, pa.album_uid AS album_uid").
			Joins("JOIN "+entity.Album{}.TableName()+" a ON a.album_uid = pa.album_uid AND a.deleted_at IS NULL").
			Where("pa.photo_uid IN (?) AND "+cond, chunk).
			Scan(&rows).Error; err != nil {
			return result, err
		}

		for _, row := range rows {
			result[row.PhotoUID] = append(result[row.PhotoUID], row.AlbumUID)
		}
	}

	for uid := range result {
		slices.Sort(result[uid])
	}

	return result, nil
}

// FileUIDsByName returns the indexed files with the name.
func FileUIDsByName(root, name string) (result []FileName, err error) {
	err = UnscopedDb().Model(&entity.File{}).Select(fileNameColumns).
		Where("file_name = ? AND file_root = ? AND file_missing = FALSE AND deleted_at IS NULL", name, root).Scan(&result).Error

	return result, err
}

// FileUIDsBelow returns the indexed files in the folder and its subfolders, up to the limit.
func FileUIDsBelow(root, folder string, limit int) (result []FileName, err error) {
	stmt := UnscopedDb().Model(&entity.File{}).Select(fileNameColumns).
		Where("file_root = ? AND file_missing = FALSE AND deleted_at IS NULL", root)

	if folder != "" && folder != "." {
		stmt = stmt.Where(clean.SqlPrefixCond(DbDialect(), true, "file_name"), clean.SqlPrefixArgs(folder+"/")...)
	}

	err = stmt.Limit(limit).Scan(&result).Error

	return result, err
}
