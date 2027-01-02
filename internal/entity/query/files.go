package query

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
)

// FilesByPath returns a slice of files in a given originals folder. The files carry no markers:
// a folder listing names files rather than people, and its response is cached across sessions, so
// a marker list resolved for whoever asked first must not be what the next session reads.
func FilesByPath(limit, offset int, root, dir string, public bool) (files entity.Files, err error) {
	dir = strings.TrimPrefix(dir, "/")

	stmt := Db().
		Table("files").Select("files.*").
		Joins("JOIN photos ON photos.id = files.photo_id AND photos.deleted_at IS NULL").
		Where("files.file_missing = FALSE AND files.file_root = ?", root).
		Where("photos.photo_path = ?", dir)

	if public {
		stmt = stmt.Where("photos.photo_private = FALSE")
	}

	if err = stmt.Order("files.file_name").
		Limit(limit).Offset(offset).
		Find(&files).Error; err != nil {
		return files, err
	}

	for i := range files {
		files[i].OmitMarkers = true
	}

	return files, err
}

// Files returns not-missing and not-deleted file entities in the range of limit and offset sorted by id.
func Files(limit, offset int, dir string, includeMissing bool) (files entity.Files, err error) {
	dir = strings.TrimPrefix(dir, "/")

	stmt := Db()

	if !includeMissing {
		stmt = stmt.Where("file_missing = FALSE")
	}

	if dir != "" {
		stmt = stmt.Where(clean.SqlPrefixCond(DbDialect(), true, "files.file_name"), clean.SqlPrefixArgs(dir+"/")...)
	}

	err = stmt.Order("id").Limit(limit).Offset(offset).Find(&files).Error

	return files, err
}

// FilesByUID finds files for the given UIDs.
func FilesByUID(u []string, limit int, offset int) (files entity.Files, err error) {
	// A negative limit omits the LIMIT clause, which only some databases accept
	// in combination with an OFFSET, so it is rejected before running the query.
	if limit < 0 {
		return files, fmt.Errorf("invalid limit")
	}

	if err = Db().Where("(photo_uid IN (?) AND file_primary = TRUE) OR file_uid IN (?)", u, u).Preload("Photo").Limit(limit).Offset(offset).Find(&files).Error; err != nil {
		return files, err
	}

	return files, nil
}

// FilesByPhotoIDs finds the files of the pictures with the given ids, in batches the database accepts,
// and returns their picture id, root, and name.
func FilesByPhotoIDs(ids []uint) (files entity.Files, err error) {
	unique := make([]uint, 0, len(ids))
	seen := make(map[uint]bool, len(ids))

	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}

	batchSize := BatchSize()

	for i := 0; i < len(unique); i += batchSize {
		var batch entity.Files

		if err = Db().Select("photo_id, file_root, file_name").
			Where("photo_id IN (?)", unique[i:min(i+batchSize, len(unique))]).
			Find(&batch).Error; err != nil {
			return files, err
		}

		files = append(files, batch...)
	}

	return files, nil
}

// OriginalsByPhotoID finds the original files of a picture that are not sidecars or missing.
func OriginalsByPhotoID(photoID uint) (files entity.Files, err error) {
	if photoID == 0 {
		return files, nil
	}

	err = Db().Where("photo_id = ? AND file_root = ? AND file_sidecar = FALSE AND file_missing = FALSE", photoID, entity.RootOriginals).
		Find(&files).Error

	return files, err
}

// FileByPhotoUID finds a file for the given photo UID.
func FileByPhotoUID(photoUID string) (*entity.File, error) {
	f := entity.File{}

	if photoUID == "" {
		return &f, fmt.Errorf("photo uid required")
	}

	err := Db().Where("photo_uid = ? AND file_primary = TRUE", photoUID).Preload("Photo").First(&f).Error

	return &f, err
}

// VideoByPhotoUID finds a video for the given photo UID.
func VideoByPhotoUID(photoUID string) (*entity.File, error) {
	f := entity.File{}

	if photoUID == "" {
		return &f, fmt.Errorf("photo uid required")
	}

	err := Db().Where("photo_uid = ? AND file_missing = FALSE", photoUID).
		Where("file_video = TRUE OR file_duration > 0 OR file_frames > 0 OR file_type = ?", fs.ImageGif).
		Order("file_error ASC, file_video DESC, file_duration DESC, file_frames DESC").
		Preload("Photo").First(&f).Error

	return &f, err
}

// DocumentByPhotoUID finds the PDF document file for the given photo UID. A
// document photo's primary file is its rendered cover image, so the original
// PDF must be looked up among the related files by type.
func DocumentByPhotoUID(photoUID string) (*entity.File, error) {
	f := entity.File{}

	if photoUID == "" {
		return &f, fmt.Errorf("photo uid required")
	}

	err := Db().Where("photo_uid = ? AND file_missing = FALSE", photoUID).
		Where("file_type = ?", fs.DocumentPDF).
		Order("file_error ASC").
		Preload("Photo").First(&f).Error

	return &f, err
}

// FileByUID finds a file entity for the given UID.
func FileByUID(fileUID string) (*entity.File, error) {
	f := entity.File{}

	if fileUID == "" {
		return &f, fmt.Errorf("file uid required")
	}

	err := Db().Where("file_uid = ?", fileUID).Preload("Photo").First(&f).Error

	return &f, err
}

// FileByHash finds a file with a given hash string.
func FileByHash(fileHash string) (*entity.File, error) {
	f := entity.File{}

	if fileHash == "" {
		return &f, fmt.Errorf("file hash required")
	}

	err := Db().Where("file_hash = ?", fileHash).Preload("Photo").First(&f).Error

	return &f, err
}

// RenameFile renames an indexed file.
func RenameFile(srcRoot, srcName, destRoot, destName string) error {
	if srcRoot == "" || srcName == "" || destRoot == "" || destName == "" {
		return fmt.Errorf("cannot rename %s/%s to %s/%s", srcRoot, srcName, destRoot, destName)
	}

	return Db().Exec("UPDATE files SET file_root = ?, file_name = ?, file_missing = FALSE, deleted_at = NULL WHERE file_root = ? AND file_name = ?", destRoot, destName, srcRoot, srcName).Error
}

// SetPhotoPrimary sets a new primary image file for a photo, or returns an error if the
// file does not belong to it.
func SetPhotoPrimary(photoUID, fileUID string) (err error) {
	if photoUID == "" {
		return fmt.Errorf("photo uid is missing")
	}

	var files []string

	if fileUID != "" {
		var count int64

		if err = Db().Model(&entity.File{}).Where("photo_uid = ? AND file_uid = ?", photoUID, fileUID).Count(&count).Error; err != nil {
			return err
		} else if count == 0 {
			return fmt.Errorf("cannot find file %s of %s", clean.Log(fileUID), clean.Log(photoUID))
		}
	} else if err = Db().Model(&entity.File{}).
		Where("photo_uid = ? AND file_missing = FALSE AND file_type IN (?)", photoUID, media.PreviewExpr).
		Order("file_width DESC, file_hdr DESC").Limit(1).Pluck("file_uid", &files).Error; err != nil {
		return err
	} else if len(files) == 0 {
		return fmt.Errorf("cannot find primary file for %s", photoUID)
	} else {
		fileUID = files[0]
	}

	if fileUID == "" {
		return fmt.Errorf("file uid is missing")
	}

	if err = Db().Model(&entity.File{}).
		Where("photo_uid = ? AND file_uid <> ?", photoUID, fileUID).
		UpdateColumn("file_primary", false).Error; err != nil {
		return err
	} else if err = Db().
		Model(&entity.File{}).Where("photo_uid = ? AND file_uid = ?", photoUID, fileUID).
		UpdateColumn("file_primary", true).Error; err != nil {
		return err
	} else {
		entity.File{PhotoUID: photoUID}.RegenerateIndex()
	}

	return nil
}

// SetFileError updates the file error column.
func SetFileError(fileUID, errorString string) {
	if err := Db().Model(&entity.File{}).Where("file_uid = ?", fileUID).UpdateColumn("file_error", errorString).Error; err != nil {
		log.Errorf("files: %s (set error)", err.Error())
	}
}

// FileMap maps file path keys (root + name) to their stored modification timestamp.
type FileMap map[string]int64

// IndexedFiles returns a map of already indexed files with their mod time unix timestamp as value.
func IndexedFiles() (result FileMap, err error) {
	result = make(FileMap)

	type File struct {
		FileRoot string
		FileName string
		ModTime  int64
	}

	// Query known duplicates.
	var duplicates []File

	if err = UnscopedDb().Raw("SELECT file_root, file_name, mod_time FROM duplicates").Scan(&duplicates).Error; err != nil {
		return result, err
	}

	for _, row := range duplicates {
		result[path.Join(row.FileRoot, row.FileName)] = row.ModTime
	}

	// Query indexed files.
	var files []File

	if err = UnscopedDb().Raw("SELECT file_root, file_name, mod_time FROM files WHERE file_missing = FALSE AND deleted_at IS NULL").Scan(&files).Error; err != nil {
		return result, err
	}

	for _, row := range files {
		result[path.Join(row.FileRoot, row.FileName)] = row.ModTime
	}

	return result, err
}

// OrphanFiles finds files without a photo.
func OrphanFiles() (files entity.Files, err error) {
	err = UnscopedDb().
		Raw(`SELECT * FROM files WHERE photo_id NOT IN (SELECT id FROM photos)`).
		Find(&files).Error

	return files, err
}

// FileName identifies a file by its name and root folder, and the picture it belongs to.
type FileName struct {
	PhotoUID string
	FileUID  string
	FileRoot string
	FileName string
}

// Path returns the name with the root folder, which is a slash for originals.
func (f FileName) Path() string {
	return path.Join(f.FileRoot, f.FileName)
}

// fileNameColumns are the columns of FileName.
var fileNameColumns = []string{"photo_uid", "file_uid", "file_root", "file_name"}

// FileNames returns the names of the files by their UID, also if they are deleted.
func FileNames(fileUIDs []string) (result map[string]FileName, err error) {
	result = make(map[string]FileName, len(fileUIDs))

	for chunk := range slices.Chunk(fileUIDs, BatchSize()) {
		var rows []FileName

		if err = UnscopedDb().Model(&entity.File{}).Select(fileNameColumns).Where("file_uid IN (?)", chunk).Scan(&rows).Error; err != nil {
			return result, err
		}

		for _, row := range rows {
			result[row.FileUID] = row
		}
	}

	return result, nil
}

// PhotoFileNames returns the name of the primary file of each picture by its UID, or that of another file if there is none.
// A preview in the sidecar folder is replaced by the original. Pictures without files are missing in the result.
func PhotoFileNames(photoUIDs []string) (result map[string]FileName, err error) {
	result = make(map[string]FileName, len(photoUIDs))

	// find adds the first matching file of each picture.
	find := func(uids []string, cond string, args ...any) error {
		for chunk := range slices.Chunk(uids, BatchSize()) {
			var rows []FileName

			if err := UnscopedDb().Model(&entity.File{}).Select(fileNameColumns).Where("photo_uid IN (?) AND deleted_at IS NULL", chunk).
				Where(cond, args...).Order("id").Scan(&rows).Error; err != nil {
				return err
			}

			for _, row := range rows {
				if _, found := result[row.PhotoUID]; !found {
					result[row.PhotoUID] = row
				}
			}
		}

		return nil
	}

	if err = find(photoUIDs, "file_primary = ?", true); err != nil {
		return result, err
	}

	if len(result) < len(photoUIDs) {
		if err = find(slices.DeleteFunc(slices.Clone(photoUIDs), func(uid string) bool { return result[uid].FileUID != "" }), "file_primary = ?", false); err != nil {
			return result, err
		}
	}

	return result, findOriginalNames(result)
}

// findOriginalNames replaces the names of files outside of the originals folder by that of the original from which they were
// created, or else the first one of the picture that is no sidecar file. Names without such an original are kept.
func findOriginalNames(names map[string]FileName) error {
	var uids []string

	for uid, file := range names {
		if file.FileRoot != entity.RootOriginals {
			uids = append(uids, uid)
		}
	}

	originals := make(map[string]FileName, len(uids))

	for chunk := range slices.Chunk(uids, BatchSize()) {
		var rows []struct {
			FileName
			FileSidecar bool
		}

		if err := UnscopedDb().Model(&entity.File{}).Select(append(fileNameColumns, "file_sidecar")).
			Where("photo_uid IN (?) AND deleted_at IS NULL AND file_root = ? AND file_missing = ?", chunk, entity.RootOriginals, false).
			Order("id").Scan(&rows).Error; err != nil {
			return err
		}

		for _, row := range rows {
			file := row.FileName

			// The name of a created file is that of the original with another extension added.
			if file.FileName == fs.StripExt(names[file.PhotoUID].FileName) || !row.FileSidecar && originals[file.PhotoUID].FileUID == "" {
				originals[file.PhotoUID] = file
			}
		}
	}

	maps.Copy(names, originals)

	return nil
}
