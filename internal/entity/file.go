package entity

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dustin/go-humanize/english"
	"github.com/gosimple/slug"
	"github.com/ulule/deepcopier"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/colors"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/media/video"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// File constants, including the prefix that identifies a generated file UID.
const (
	FileUID = byte('f')

	// InstanceIDBytes is the byte budget for the instance_id column (VARBINARY(255)).
	// XMP xmpMM:InstanceID values are clipped to it on write so an oversized identifier
	// cannot overflow the column and abort indexing.
	InstanceIDBytes = 255
)

// Files represents a file result set.
type Files []File

// Index updates should not run simultaneously.
var fileIndexMutex = sync.Mutex{}
var filePrimaryMutex = sync.Mutex{}

// File represents an image or sidecar file that belongs to a photo.
type File struct {
	ID                 uint          `gorm:"primaryKey;size:32" json:"-" yaml:"-"`
	Photo              *Photo        `gorm:"-:migration" json:"-" yaml:"-"`
	PhotoID            uint          `gorm:"index:idx_files_photo_id;size:32;" json:"-" yaml:"-"`
	PhotoUID           string        `gorm:"type:bytes;size:42;index;" json:"PhotoUID" yaml:"PhotoUID"`
	PhotoTakenAt       time.Time     `gorm:"index;" json:"TakenAt" yaml:"TakenAt"`
	TimeIndex          *string       `gorm:"type:bytes;size:64;uniqueIndex:idx_files_search_timeline;" json:"TimeIndex" yaml:"TimeIndex"`
	MediaID            *string       `gorm:"type:bytes;size:32;uniqueIndex:idx_files_search_media;" json:"MediaID" yaml:"MediaID"`
	MediaUTC           int64         `gorm:"column:media_utc;index;" json:"MediaUTC" yaml:"MediaUTC,omitempty"`
	InstanceID         string        `gorm:"type:bytes;size:255;index;" json:"InstanceID,omitempty" yaml:"InstanceID,omitempty"`
	FileUID            string        `gorm:"type:bytes;size:42;uniqueIndex:uix_files_file_uid;" json:"UID" yaml:"UID"`
	FileName           string        `gorm:"type:bytes;size:1024;uniqueIndex:idx_files_name_root;" json:"Name" yaml:"Name"`
	FileRoot           string        `gorm:"type:bytes;size:16;default:'/';uniqueIndex:idx_files_name_root;" json:"Root" yaml:"Root,omitempty"`
	OriginalName       string        `gorm:"type:bytes;size:755;" json:"OriginalName" yaml:"OriginalName,omitempty"`
	FileHash           string        `gorm:"type:bytes;size:128;index" json:"Hash" yaml:"Hash,omitempty"`
	FileSize           int64         `json:"Size" yaml:"Size,omitempty"`
	FileCodec          string        `gorm:"type:bytes;size:32" json:"Codec" yaml:"Codec,omitempty"`
	FileType           string        `gorm:"type:bytes;size:16" json:"FileType" yaml:"FileType,omitempty"`
	MediaType          string        `gorm:"type:bytes;size:16" json:"MediaType" yaml:"MediaType,omitempty"`
	FileMime           string        `gorm:"type:bytes;size:64" json:"Mime" yaml:"Mime,omitempty"`
	FilePrimary        bool          `gorm:"index:idx_files_photo_id;" json:"Primary" yaml:"Primary,omitempty"`
	FileSidecar        bool          `json:"Sidecar" yaml:"Sidecar,omitempty"`
	FileMissing        bool          `json:"Missing" yaml:"Missing,omitempty"`
	FilePortrait       bool          `json:"Portrait" yaml:"Portrait,omitempty"`
	FileVideo          bool          `json:"Video" yaml:"Video,omitempty"`
	FileDuration       time.Duration `json:"Duration" yaml:"Duration,omitempty"`
	FileFPS            float64       `gorm:"column:file_fps;" json:"FPS" yaml:"FPS,omitempty"`
	FileFrames         int           `gorm:"column:file_frames;size:32;" json:"Frames" yaml:"Frames,omitempty"`
	FilePages          int           `gorm:"column:file_pages;default:0;size:32;" json:"Pages" yaml:"Pages,omitempty"`
	FileWidth          int           `gorm:"column:file_width;size:32;" json:"Width" yaml:"Width,omitempty"`
	FileHeight         int           `gorm:"column:file_height;size:32;" json:"Height" yaml:"Height,omitempty"`
	FileOrientation    int           `gorm:"column:file_orientation;size:32;" json:"Orientation" yaml:"Orientation,omitempty"`
	FileOrientationSrc string        `gorm:"column:file_orientation_src;type:bytes;size:8;default:'';" json:"OrientationSrc" yaml:"OrientationSrc,omitempty"`
	FileProjection     string        `gorm:"column:file_projection;type:bytes;size:64;" json:"Projection,omitempty" yaml:"Projection,omitempty"`
	FileAspectRatio    float32       `gorm:"column:file_aspect_ratio;" json:"AspectRatio" yaml:"AspectRatio,omitempty"`
	FileHDR            bool          `gorm:"column:file_hdr;" json:"HDR" yaml:"HDR,omitempty"`
	FileWatermark      bool          `gorm:"column:file_watermark;" json:"Watermark" yaml:"Watermark,omitempty"`
	FileColorProfile   string        `gorm:"type:bytes;size:64;" json:"ColorProfile,omitempty" yaml:"ColorProfile,omitempty"`
	FileMainColor      string        `gorm:"type:bytes;size:16;" json:"MainColor" yaml:"MainColor,omitempty"`
	FileColors         string        `gorm:"type:bytes;size:18;" json:"Colors" yaml:"Colors,omitempty"`
	FileLuminance      string        `gorm:"type:bytes;size:18;" json:"Luminance" yaml:"Luminance,omitempty"`
	FileDiff           int           `gorm:"default:-1;size:32;" json:"Diff" yaml:"Diff,omitempty"`
	FileChroma         int16         `gorm:"default:-1;" json:"Chroma" yaml:"Chroma,omitempty"`
	FileSoftware       string        `gorm:"size:64" json:"Software" yaml:"Software,omitempty"`
	FileError          string        `gorm:"type:bytes;size:512;index;" json:"Error" yaml:"Error,omitempty"`
	ModTime            int64         `json:"ModTime" yaml:"-"`
	CreatedAt          time.Time     `json:"CreatedAt" yaml:"-"`
	CreatedIn          int64         `json:"CreatedIn" yaml:"-"`
	UpdatedAt          time.Time     `json:"UpdatedAt" yaml:"-"`
	UpdatedIn          int64         `json:"UpdatedIn" yaml:"-"`
	PublishedAt        *time.Time    `gorm:"index" json:"PublishedAt,omitempty" yaml:"PublishedAt,omitempty"`
	DeletedAt          DeletedAt     `gorm:"index" json:"DeletedAt,omitzero" yaml:"-"`
	Share              []FileShare   `gorm:"-:migration" json:"-" yaml:"-"`
	Sync               []FileSync    `gorm:"-:migration" json:"-" yaml:"-"`
	OmitMarkers        bool          `gorm:"-" json:"-" yaml:"-"`
	OmitWithheldPeople bool          `gorm:"-" json:"-" yaml:"-"`
	markers            *Markers
	visibleMarkers     *Markers
}

// TableName returns the entity table name.
func (File) TableName() string {
	return "files"
}

// RegenerateIndex recalculates the denormalized search index columns for the matching files.
// Calls acquire a mutex so concurrent writers do not stomp on shared indexes.
func (m File) RegenerateIndex() {
	var updateWhere clause.Expr
	var scope string

	if m.PhotoID > 0 {
		updateWhere = gorm.Expr("files.photo_id = ?", m.PhotoID)
		scope = "index by photo id"
	} else if m.PhotoUID != "" {
		updateWhere = gorm.Expr("files.photo_uid = ?", m.PhotoUID)
		scope = "index by photo uid"
	} else if m.ID > 0 {
		updateWhere = gorm.Expr("files.id = ?", m.ID)
		scope = "index by file id"
	} else {
		updateWhere = gorm.Expr("files.photo_id IS NOT NULL")
		scope = "index"
	}

	regenerateFileIndex(updateWhere, scope)
}

// RegenerateIndexForPhotoIDs recalculates the denormalized search index columns for the files of
// the given photos in a single pass. Batch edits use it to refresh sorting immediately, since
// newest/oldest keys off files.time_index / files.photo_taken_at rather than photos.taken_at.
func RegenerateIndexForPhotoIDs(photoIDs []uint) {
	if len(photoIDs) == 0 {
		return
	}

	// Inline the numeric IDs: a nested slice placeholder inside the shared WHERE
	// expression is not expanded, and uint values are safe from SQL injection.
	inList := ""
	for i, id := range photoIDs {
		if i > 0 {
			inList += ","
		}
		inList += fmt.Sprintf("%d", id)
	}

	regenerateFileIndex(gorm.Expr("files.photo_id IN ("+inList+")"), "index by photo ids")
}

// regenerateFileIndex runs the denormalized index UPDATEs for the files matched by updateWhere.
// Calls acquire a mutex so concurrent writers do not stomp on shared indexes.
func regenerateFileIndex(updateWhere clause.Expr, scope string) {
	fileIndexMutex.Lock()
	defer fileIndexMutex.Unlock()

	start := time.Now()

	photosTable := Photo{}.TableName()

	switch DbDialect() {
	case dsn.DialectMySQL:
		Log("files", "regenerate photo_taken_at",
			Db().Exec("UPDATE files JOIN ? p ON p.id = files.photo_id SET files.photo_taken_at = p.taken_at_local WHERE ?",
				gorm.Expr(photosTable), updateWhere).Error)

		Log("files", "regenerate media_id",
			Db().Exec("UPDATE files SET media_id = CASE WHEN file_missing = FALSE AND deleted_at IS NULL THEN CONCAT((10000000000 - photo_id), '-', 1 + file_sidecar - file_primary, '-', file_uid) ELSE NULL END WHERE ?",
				updateWhere).Error)

		Log("files", "regenerate time_index",
			Db().Exec("UPDATE files SET time_index = CASE WHEN media_id IS NOT NULL AND photo_taken_at IS NOT NULL THEN CONCAT(100000000000000 - CAST(photo_taken_at AS UNSIGNED), '-', media_id) ELSE NULL END WHERE ?",
				updateWhere).Error)
	case dsn.DialectSQLite:
		Log("files", "regenerate photo_taken_at",
			Db().Exec("UPDATE files SET photo_taken_at = (SELECT p.taken_at_local FROM ? p WHERE p.id = photo_id) WHERE ?",
				gorm.Expr(photosTable), updateWhere).Error)

		Log("files", "regenerate media_id",
			Db().Exec("UPDATE files SET media_id = CASE WHEN file_missing = FALSE AND deleted_at IS NULL THEN ((10000000000 - photo_id) || '-' || (1 + file_sidecar - file_primary) || '-' || file_uid) ELSE NULL END WHERE ?",
				updateWhere).Error)

		Log("files", "regenerate time_index",
			Db().Exec("UPDATE files SET time_index = CASE WHEN media_id IS NOT NULL AND photo_taken_at IS NOT NULL THEN ((100000000000000 - strftime('%Y%m%d%H%M%S', photo_taken_at)) || '-' || media_id) ELSE NULL END WHERE ?",
				updateWhere).Error)
	case dsn.DialectPostgreSQL:
		// Rows whose values do not change are not written, as on MariaDB, and times are formatted in UTC
		// whatever the session time zone.
		Log("files", "regenerate photo_taken_at",
			Db().Exec("UPDATE files SET photo_taken_at = p.taken_at_local FROM ? p WHERE p.id = files.photo_id AND (?) "+
				"AND files.photo_taken_at IS DISTINCT FROM p.taken_at_local", gorm.Expr(photosTable), updateWhere).Error)

		mediaID := "CASE WHEN file_missing = FALSE AND deleted_at IS NULL THEN (10000000000 - photo_id) || '-' || " +
			"(1 + file_sidecar::int - file_primary::int) || '-' || file_uid ELSE NULL END"

		Log("files", "regenerate media_id",
			Db().Exec("UPDATE files SET media_id = "+mediaID+" WHERE (?) AND media_id IS DISTINCT FROM "+mediaID, updateWhere).Error)

		timeIndex := "CASE WHEN media_id IS NOT NULL AND photo_taken_at IS NOT NULL THEN (100000000000000 - " +
			"to_char(photo_taken_at AT TIME ZONE 'UTC', 'YYYYMMDDHH24MISS')::bigint) || '-' || media_id ELSE NULL END"

		Log("files", "regenerate time_index",
			Db().Exec("UPDATE files SET time_index = "+timeIndex+" WHERE (?) AND time_index IS DISTINCT FROM "+timeIndex, updateWhere).Error)
	default:
		log.Warnf("sql: unsupported dialect %s", DbDialect())
	}

	log.Debugf("search: updated %s [%s]", scope, time.Since(start))
}

// FirstFileByHash fetches the first file with the given hash, including soft-deleted rows via UnscopedDb.
func FirstFileByHash(fileHash string) (File, error) {
	var file File

	res := Db().Unscoped().First(&file, "file_hash = ?", fileHash)

	return file, res.Error
}

// FilesByHash returns all files with the given hash in the order they were added, including soft-deleted rows.
func FilesByHash(fileHash string) (files Files, err error) {
	if fileHash == "" {
		return files, nil
	}

	err = Db().Unscoped().Where("file_hash = ?", fileHash).Order("id").Find(&files).Error

	return files, err
}

// FileHashExists reports whether a file that is not deleted has the hash.
func FileHashExists(hash string) (bool, error) {
	if hash == "" {
		return false, nil
	}

	var ids []uint

	if err := UnscopedDb().Table(File{}.TableName()).
		Where("file_hash = ? AND deleted_at IS NULL", hash).
		Limit(1).Pluck("id", &ids).Error; err != nil {
		return false, err
	}

	return len(ids) > 0, nil
}

// FilesByName returns the file with the given root and name, if any, including a soft-deleted row.
func FilesByName(fileRoot, fileName string) (files Files, err error) {
	if fileName == "" {
		return files, nil
	}

	err = Db().Unscoped().Where("file_root = ? AND file_name = ?", fileRoot, fileName).Order("id").Find(&files).Error

	return files, err
}

// PrimaryFile finds the photo's primary file (primary flag set) regardless of soft-delete state.
func PrimaryFile(photoUid string) (*File, error) {
	file := File{}

	res := Db().Unscoped().First(&file, "file_primary = TRUE AND photo_uid = ?", photoUid)

	return &file, res.Error
}

// BeforeCreate creates a random UID if needed before inserting a new row to the database.
func (m *File) BeforeCreate(tx *gorm.DB) error {
	// Set MediaType based on FileName if empty.
	if m.MediaType == "" && m.FileName != "" {
		m.MediaType = media.FromName(m.FileName).String()
	}

	// Set MediaUTC based on PhotoTakenAt if empty.
	if m.MediaUTC == 0 && !m.PhotoTakenAt.IsZero() {
		m.MediaUTC = m.PhotoTakenAt.UnixMilli()
	}

	// Return if uid exists.
	if rnd.IsUnique(m.FileUID, FileUID) {
		return nil
	}

	tx.Statement.SetColumn("FileUID", rnd.GenerateUID(FileUID))

	return nil
}

// DownloadName selects a download filename according to the configured naming policy,
// sanitized with clean.AttachmentName for use in a response header or archive entry.
// AVC transcodes outside the originals folder are named with the extension of their MPEG-4 container.
func (m *File) DownloadName(n customize.DownloadName, seq int) string {
	var name string

	switch n {
	case customize.DownloadNameFile:
		name = m.Base(seq)
	case customize.DownloadNameOriginal:
		name = m.OriginalBase(seq)
	default:
		name = m.ShareBase(seq)
	}

	if fs.VideoAvc.Equal(m.FileType) && m.FileRoot != RootOriginals {
		name = fs.StripKnownExt(name) + fs.ExtMp4
	}

	return clean.AttachmentName(name)
}

// Base returns the file name without path.
func (m *File) Base(seq int) string {
	if m.FileName == "" {
		return m.ShareBase(seq)
	}

	base := filepath.Base(m.FileName)

	if seq > 0 {
		return fmt.Sprintf("%s (%d)%s", fs.StripExt(base), seq, filepath.Ext(base))
	}

	return base
}

// OriginalBase returns the original file name without path.
func (m *File) OriginalBase(seq int) string {
	if m.OriginalName == "" {
		return m.Base(seq)
	}

	base := filepath.Base(m.OriginalName)

	if seq > 0 {
		return fmt.Sprintf("%s (%d)%s", fs.StripExt(base), seq, filepath.Ext(base))
	}

	return base
}

// ShareBase builds a stable share filename derived from capture time and title, falling back to hash-based names.
func (m *File) ShareBase(seq int) string {
	// Return fallback share name if the file hash is empty.
	if len(m.FileHash) < 8 {
		return fmt.Sprintf("%s.%s", rnd.UUID(), m.FileType)
	}

	photo := m.RelatedPhoto()

	// Return fallback share name if the related photo could not be found.
	if photo == nil {
		return fmt.Sprintf("%s.%s", m.FileHash, m.FileType)
	}

	var (
		takenAt   time.Time
		fileTitle string
	)

	// Get time when the photo was taken.
	if !photo.TakenAtLocal.IsZero() {
		takenAt = photo.TakenAtLocal
	} else if !photo.TakenAt.IsZero() {
		takenAt = photo.TakenAt
	} else if !m.PhotoTakenAt.IsZero() {
		takenAt = m.PhotoTakenAt
	} else {
		takenAt = time.Unix(m.ModTime, 0)
	}

	// Get title to use in the share file name.
	if photo.PhotoTitle != "" {
		fileTitle = photo.PhotoTitle
	} else if m.OriginalName != "" && fs.NonCanonical(m.OriginalName) {
		fileTitle = m.OriginalName
	} else if m.FileName != "" && fs.NonCanonical(m.FileName) {
		fileTitle = m.FileName
	} else if photo.OriginalName != "" && fs.NonCanonical(photo.OriginalName) {
		fileTitle = photo.OriginalName
	} else if photo.PhotoName != "" && fs.NonCanonical(photo.PhotoName) {
		fileTitle = photo.PhotoName
	} else {
		fileTitle = m.FileHash
	}

	// Compose a file share name based on time and title.
	fileTime := takenAt.Format("20060102-150405")
	fileTitle = txt.Title(slug.MakeLang(fileTitle, "en"))

	return ShareName(fileTime, fileTitle, seq, m.FileType)
}

// ShareName returns a file name composed of a capture time, a title, a sequence number if it is positive, and a
// file type, shortening the title so that the name is at most fs.NameMaxLen bytes, which common file systems accept.
func ShareName(taken, title string, seq int, fileType string) string {
	suffix := "." + fileType

	if seq > 0 {
		suffix = fmt.Sprintf(" (%d).%s", seq, fileType)
	}

	if room := fs.NameMaxLen - len(taken) - 1 - len(suffix); len(title) > room {
		cut := max(room, 0)

		for cut > 0 && !utf8.RuneStart(title[cut]) {
			cut--
		}

		title = strings.TrimRight(title[:cut], "-")
	}

	// A file type that leaves no room for a title is cut as well, so the name always fits.
	return fs.ClipName(taken+"-"+title+suffix, fs.NameMaxLen)
}

// Changed reports whether the given size or modification time differs from the stored metadata.
func (m File) Changed(fileSize int64, modTime time.Time) bool {
	// File size has changed.
	if m.FileSize != fileSize {
		return true
	}

	// Modification time has changed.
	if m.ModTime == modTime.UTC().Truncate(time.Second).Unix() {
		return false
	}

	return true
}

// Missing reports whether the file is flagged missing or has been soft-deleted.
func (m File) Missing() bool {
	return m.FileMissing || m.DeletedAt.Valid
}

// DeletePermanently removes the file and its ancillary rows (markers, shares, sync jobs) from the database.
func (m *File) DeletePermanently() error {
	if m.ID < 1 || m.FileUID == "" {
		return fmt.Errorf("invalid file id %d / uid %s", m.ID, clean.Log(m.FileUID))
	}

	if err := UnscopedDb().Delete(&Marker{}, "file_uid = ?", m.FileUID).Error; err != nil {
		log.Errorf("file %s: %s while removing markers", clean.Log(m.FileUID), err)
	}

	if err := UnscopedDb().Delete(&FileShare{}, "file_id = ?", m.ID).Error; err != nil {
		log.Errorf("file %s: %s while removing share info", clean.Log(m.FileUID), err)
	}

	if err := UnscopedDb().Delete(&FileSync{}, "file_id = ?", m.ID).Error; err != nil {
		log.Errorf("file %s: %s while removing remote sync info", clean.Log(m.FileUID), err)
	}

	if err := m.ReplaceHash(""); err != nil {
		log.Errorf("file %s: %s while removing covers", clean.Log(m.FileUID), err)
	}

	return UnscopedDb().Delete(m).Error
}

// ReplaceHash updates the file hash and rewrites dependent cover references when appropriate.
func (m *File) ReplaceHash(newHash string) error {
	if m.FileHash == newHash {
		// Nothing to do.
		return nil
	}

	// Log values.
	if m.FileHash != "" && newHash == "" {
		log.Tracef("file %s: removing hash %s", clean.Log(m.FileUID), clean.Log(m.FileHash))
	} else if m.FileHash != "" && newHash != "" {
		log.Tracef("file %s: hash %s changed to %s", clean.Log(m.FileUID), clean.Log(m.FileHash), clean.Log(newHash))
		// Reset error when hash changes.
		m.FileError = ""
	}

	// Set file hash to new value.
	oldHash := m.FileHash
	m.FileHash = newHash

	// Ok to skip updating related tables?
	if m.NoJpeg() || m.FileHash == "" {
		return nil
	}

	entities := Tables{
		"albums": Album{},
		"labels": Label{},
	}

	// Search related tables for references and update them.
	for name, entity := range entities {
		start := time.Now()

		if res := UnscopedDb().Model(entity).Where("thumb = ?", oldHash).UpdateColumn("thumb", newHash); res.Error != nil {
			return res.Error
		} else if res.RowsAffected > 0 {
			log.Infof("%s: updated %s [%s]", name, english.Plural(int(res.RowsAffected), "cover", "covers"), time.Since(start))
		}
	}

	return nil
}

// Delete deletes the entity from the database.
func (m *File) Delete(permanently bool) error {
	if m.ID < 1 || m.FileUID == "" {
		return fmt.Errorf("invalid file id %d / uid %s", m.ID, clean.Log(m.FileUID))
	}

	if permanently {
		return m.DeletePermanently()
	}

	return Db().Delete(m).Error
}

// Purge marks the file as missing without deleting the database row, preserving historical references.
func (m *File) Purge() error {
	deletedAt := Now()
	m.FileMissing = true
	m.FilePrimary = false
	m.DeletedAt = DeletedAtTime(deletedAt)
	return UnscopedDb().Exec("UPDATE files SET file_missing = TRUE, file_primary = FALSE, deleted_at = ? WHERE id = ?", &deletedAt, m.ID).Error
}

// Found clears the missing flag set by Purge and brings the row back into active rotation.
func (m *File) Found() error {
	m.FileMissing = false
	m.DeletedAt = DeletedAt{}
	return UnscopedDb().Exec("UPDATE files SET file_missing = FALSE, deleted_at = NULL WHERE id = ?", m.ID).Error
}

// AllFilesMissing reports whether the owning photo has any remaining files that are not marked missing.
func (m *File) AllFilesMissing() bool {
	var count int64

	if err := Db().Model(&File{}).
		Where("photo_id = ? AND file_missing = FALSE", m.PhotoID).
		Count(&count).Error; err != nil {
		log.Errorf("file: %s", err.Error())
	}

	return count == 0
}

// Create inserts a new row and immediately persists associated markers to keep AI data in sync.
func (m *File) Create() error {
	if m.PhotoID == 0 {
		return fmt.Errorf("file: cannot create file with empty photo id")
	}

	if err := UnscopedDb().Create(m).Error; err != nil {
		log.Errorf("file: %s while saving", err)
		return err
	}

	if _, err := m.SaveMarkers(); err != nil {
		log.Errorf("file %s: %s while saving markers", clean.Log(m.FileUID), err)
		return err
	}

	return m.ResolvePrimary()
}

// ResolvePrimary ensures there is only one primary file for a photo.
func (m *File) ResolvePrimary() (err error) {
	filePrimaryMutex.Lock()
	defer filePrimaryMutex.Unlock()

	if !m.FilePrimary {
		return nil
	}

	err = UnscopedDb().
		Exec("UPDATE files SET file_primary = (id = ?) WHERE photo_id = ?", m.ID, m.PhotoID).Error

	if err == nil {
		m.RegenerateIndex()
	}

	return err
}

// Save upserts the file and synchronizes markers before enforcing a single primary flag.
func (m *File) Save() error {
	if m.PhotoID == 0 {
		return fmt.Errorf("file %s: cannot save file with empty photo id", m.FileUID)
	}

	if err := UnscopedDb().Save(m).Error; err != nil {
		log.Errorf("file %s: %s while saving", clean.Log(m.FileUID), err)
		return err
	}

	if _, err := m.SaveMarkers(); err != nil {
		log.Errorf("file %s: %s while saving markers", clean.Log(m.FileUID), err)
		return err
	}

	return m.ResolvePrimary()
}

// UpdateVideoInfos updated related video files so they are properly grouped with the primary image in search results.
// see https://github.com/photoprism/photoprism/pull/3588#issuecomment-1683429455
func (m *File) UpdateVideoInfos() error {
	if m.PhotoID <= 0 {
		return fmt.Errorf("file has invalid photo id")
	}

	// Set the video dimensions from the primary image if it could not be determined from the video metadata.
	// see https://github.com/photoprism/photoprism/blob/develop/internal/photoprism/index_mediafile.go
	dimensions := FileDimensions{}

	if err := deepcopier.Copy(&dimensions).From(m); err != nil {
		return err
	} else if err = Db().Model(&File{}).Where("photo_id = ? AND file_video = TRUE AND file_width <= 0", m.PhotoID).Updates(dimensions).Error; err != nil {
		return err
	}

	// Set the video appearance from the primary file if it could not be detected e.g. from a JPEG sidecar file.
	// see https://github.com/photoprism/photoprism/blob/develop/internal/photoprism/index_mediafile.go
	appearance := FileAppearance{}

	if err := deepcopier.Copy(&appearance).From(m); err != nil {
		return err
	} else if err = Db().Model(&File{}).Where("photo_id = ? AND file_video = TRUE", m.PhotoID).Updates(appearance).Error; err != nil {
		return err
	}

	return nil
}

// Update updates a column in the database.
func (m *File) Update(attr string, value any) error {
	return UnscopedDb().Model(m).UpdateColumn(attr, value).Error
}

// Updates multiple columns in the database.
func (m *File) Updates(values any) error {
	return UnscopedDb().Model(m).UpdateColumns(values).Error
}

// Rename updates the name and path of this file.
func (m *File) Rename(fileName, rootName, filePath, fileBase string) error {
	log.Debugf("file %s: renaming %s to %s", clean.Log(m.FileUID), clean.Log(m.FileName), clean.Log(fileName))

	// Update database row.
	if err := m.Updates(Values{
		"FileName":    fileName,
		"FileRoot":    rootName,
		"FileMissing": false,
		"DeletedAt":   nil,
	}); err != nil {
		return err
	}

	m.FileName = fileName
	m.FileRoot = rootName
	m.FileMissing = false
	m.DeletedAt = DeletedAt{}

	// Update photo path and name if possible.
	if p := m.RelatedPhoto(); p != nil {
		return p.Updates(Values{
			"PhotoPath": ClipPath(filePath),
			"PhotoName": fileBase,
		})
	}

	return nil
}

// captureName returns the file name that identifies a capture original: its current name, or its
// original name as long as the file type has not changed since import.
func (m *File) captureName() string {
	switch {
	case m == nil:
		return ""
	case fs.StackGroup(m.FileName) != "":
		return m.FileName
	case m.OriginalName != "" && fs.FileType(m.FileName) == fs.FileType(m.OriginalName):
		return m.OriginalName
	}

	return m.FileName
}

// StackGroup returns the shared stack name of a lens or proxy original of a multi-file capture.
func (m *File) StackGroup() string {
	return fs.StackGroup(m.captureName())
}

// KeepStacked reports whether the file is stacked under the name of another file of its capture,
// such as a right lens or proxy, so it must not be separated from it.
func (m *File) KeepStacked() bool {
	return fs.KeepStacked(m.captureName())
}

// KeepStackedWith reports whether the file must stay with the given files of its photo: it is
// stacked under another file's name, or another original of its capture is stacked under its name.
func (m *File) KeepStackedWith(files Files) bool {
	if m == nil {
		return false
	} else if m.KeepStacked() {
		return true
	}

	group := m.StackGroup()

	if group == "" {
		return false
	}

	for i := range files {
		if f := &files[i]; f.FileUID != m.FileUID && f.FileRoot == RootOriginals && !f.FileSidecar && !f.FileMissing && f.KeepStacked() && f.StackGroup() == group {
			return true
		}
	}

	return false
}

// Undelete removes the missing flag from this file.
func (m *File) Undelete() error {
	if !m.Missing() {
		return nil
	}

	// Update database row.
	err := m.Updates(Values{
		"FileMissing": false,
		"DeletedAt":   nil,
	})

	if err != nil {
		return err
	}

	log.Debugf("file %s: removed missing flag from %s", clean.Log(m.FileUID), clean.Log(m.FileName))

	m.FileMissing = false
	m.DeletedAt = DeletedAt{}

	return nil
}

// RelatedPhoto returns the related photo entity.
func (m *File) RelatedPhoto() *Photo {
	if m.Photo != nil {
		return m.Photo
	}

	photo := Photo{}

	if m.PhotoID > 0 {
		UnscopedDb().Where("id = ?", m.PhotoID).Take(&photo)
	}

	return &photo
}

// NoJpeg returns true if the file is not a JPEG image.
func (m *File) NoJpeg() bool {
	return fs.ImageJpeg.NotEqual(m.FileType)
}

// NoPng returns true if the file is not a PNG image.
func (m *File) NoPng() bool {
	return fs.ImagePng.NotEqual(m.FileType)
}

// Type returns the file type.
func (m *File) Type() fs.Type {
	return fs.Type(m.FileType)
}

// Links returns all share links for this entity.
func (m *File) Links() Links {
	return FindLinks("", m.FileUID)
}

// Panorama checks if the file appears to be a panoramic image.
func (m *File) Panorama() bool {
	if m.FileSidecar || m.FileWidth <= 1000 || m.FileHeight <= 500 {
		// Too small.
		return false
	} else if m.Projection() != projection.Unknown {
		// Panoramic projection.
		return true
	}

	// Decide based on aspect ratio.
	return float64(m.FileWidth)/float64(m.FileHeight) > 1.9
}

// Bounds returns the file dimensions as image.Rectangle.
func (m *File) Bounds() image.Rectangle {
	return image.Rectangle{Min: image.Point{}, Max: image.Point{X: m.FileWidth, Y: m.FileHeight}}
}

// Projection returns the panorama projection name if any.
func (m *File) Projection() projection.Type {
	return projection.New(m.FileProjection)
}

// SetProjection sets the panorama projection name.
func (m *File) SetProjection(s string) {
	if s == "" {
		return
	} else if t := projection.New(s); !t.Unknown() {
		m.FileProjection = t.String()
	}
}

// IsHDR returns true if it is a high dynamic range file.
func (m *File) IsHDR() bool {
	return m.FileHDR
}

// SetHDR sets the high dynamic range flag.
func (m *File) SetHDR(isHdr bool) {
	if isHdr {
		m.FileHDR = true
	}
}

// ResetHDR removes the high dynamic range flag.
func (m *File) ResetHDR() {
	m.FileHDR = false
}

// HasWatermark returns true if the file has a watermark.
func (m *File) HasWatermark() bool {
	return m.FileWatermark
}

// IsAnimated returns true if the file has animated image frames.
func (m *File) IsAnimated() bool {
	return (m.FileFrames > 1 || m.FileDuration > 0) && media.Image.Equal(m.MediaType)
}

// ColorProfile returns the ICC color profile name if any.
func (m *File) ColorProfile() string {
	return ClipType(m.FileColorProfile)
}

// HasColorProfile tests if the file has a matching color profile.
func (m *File) HasColorProfile(profile colors.Profile) bool {
	return profile.Equal(m.FileColorProfile)
}

// SetColorProfile sets the ICC color profile name such as "Display P3".
func (m *File) SetColorProfile(name string) {
	if name = ClipType(name); name != "" {
		m.FileColorProfile = ClipType(name)
	}
}

// ResetColorProfile removes the ICC color profile name.
func (m *File) ResetColorProfile() {
	m.FileColorProfile = ""
}

// SetSoftware sets the software name.
func (m *File) SetSoftware(name string) {
	if name = ClipType(name); name != "" {
		m.FileSoftware = name
	}
}

// SetInstanceID sets the file instance identifier, clipping it to the column byte
// budget on a rune boundary so an oversized XMP xmpMM:InstanceID cannot overflow the
// instance_id column. An empty value leaves the current identifier unchanged.
func (m *File) SetInstanceID(id string) {
	if id = Clip(clean.StripControl(id), InstanceIDBytes); id != "" {
		m.InstanceID = id
	}
}

// RedactForSession removes identifying per-file metadata a session without whole-library reach must
// not see: the XMP InstanceID is cleared and markers are omitted. The resource names the context
// the file is answered in - the picture that carries it, or the file itself. Withheld people are
// flagged first, as that applies to every session.
func (m *File) RedactForSession(sess *Session, resource acl.Resource) *File {
	if m == nil || sess == nil {
		return m
	}

	if omit := !sess.SeesPrivatePeople(); omit != m.OmitWithheldPeople {
		m.OmitWithheldPeople = omit
		m.visibleMarkers = nil
	}

	// Markers and the XMP identifier are picture data, so the role must reach the whole library of
	// pictures as well, whichever resource this file was answered on.
	if sess.SeesFullDetail(resource) &&
		sess.GrantsAny(acl.ResourcePhotos, acl.Permissions{acl.AccessAll, acl.AccessLibrary}) {
		return m
	}

	m.OmitMarkers = true
	m.InstanceID = ""

	return m
}

// updateFrames recalculates FileFrames from FileFPS and FileDuration when
// both are positive and the result fits in a signed 32-bit column.
func (m *File) updateFrames() {
	if m.FileFPS <= 0 || m.FileDuration <= 0 {
		return
	}

	frames := math.Round(m.FileFPS * m.FileDuration.Seconds())

	if math.IsNaN(frames) || math.IsInf(frames, 0) || frames < 0 || frames > math.MaxInt32 {
		m.FileFrames = 0
		return
	}

	m.FileFrames = int(frames)
}

// SetDuration sets the video/animation duration.
func (m *File) SetDuration(d time.Duration) {
	if d <= 0 {
		return
	}

	m.FileDuration = d.Round(10e6)

	// Update number of frames or frame rate.
	if m.FileFPS > 0 {
		m.updateFrames()
	} else if m.FileFPS == 0 && m.FileFrames > 1 && m.FileDuration > 0 {
		m.FileFPS = float64(m.FileFrames) / m.FileDuration.Seconds()
	}
}

// Bitrate returns the average bitrate in Mbps if the file has a duration.
func (m *File) Bitrate() float64 {
	// Return 0 if file size or video duration are unknown.
	if m.FileSize <= 0 || m.FileDuration <= 0 {
		return 0
	}

	// Divide number of bits through the duration in seconds.
	return ((float64(m.FileSize) * 8) / m.FileDuration.Seconds()) / 1e6
}

// SetFPS sets the average number of frames per second.
func (m *File) SetFPS(frameRate float64) {
	if frameRate <= 0 || math.IsNaN(frameRate) || math.IsInf(frameRate, 0) {
		return
	}

	m.FileFPS = frameRate
	m.updateFrames()
}

// SetFrames sets the number of video/animation frames.
func (m *File) SetFrames(n int) {
	if n <= 0 || n > math.MaxInt32 {
		return
	}

	m.FileFrames = n

	// Update FPS.
	if m.FileFPS <= 0 && m.FileDuration > 0 {
		m.FileFPS = float64(m.FileFrames) / m.FileDuration.Seconds()
	} else if m.FileFPS == 0 && m.FileDuration == 0 {
		m.FileFPS = 30.0 // Assume 30 frames per second.
		m.FileDuration = time.Duration(float64(m.FileFrames)/m.FileFPS) * time.Second
	}
}

// SetPages sets the number of document pages.
func (m *File) SetPages(n int) {
	if n <= 0 {
		return
	}

	m.FilePages = n
}

// SetMediaUTC sets the media creation date from metadata as unix time in ms.
func (m *File) SetMediaUTC(taken time.Time) {
	if taken.IsZero() {
		return
	}

	m.MediaUTC = taken.UTC().UnixMilli()
}

// AddFaces adds face markers to the file.
func (m *File) AddFaces(faces face.Faces) {
	sort.Slice(faces, func(i, j int) bool {
		return faces[i].Size() > faces[j].Size()
	})

	for _, f := range faces {
		m.AddFace(f, "")
	}
}

// validFaceEmbeddings reports whether the face holds one finite embedding of the width its model
// produces. A remote service can return either defect, and a vector that records no model is
// checked against no expected width.
func validFaceEmbeddings(f face.Face) bool {
	if !f.Embeddings.One() {
		return false
	}

	dims := f.Embeddings.Dims()

	if producer := face.FindEmbeddingModel(f.EmbedModel); producer != nil {
		dims = producer.Dims
	}

	return face.ValidEmbeddings(f.Embeddings, dims)
}

// AddFace adds a face marker to the file.
func (m *File) AddFace(f face.Face, subjUid string) {
	// Only add faces with exactly one embedding so that they can be compared and clustered.
	if !f.Embeddings.One() {
		return
	}

	if !validFaceEmbeddings(f) {
		log.Warnf("faces: skipped invalid %d-value embedding for file %s", f.Embeddings.Dims(), clean.Log(m.FileUID))
		return
	}

	// Create new marker from face.
	marker := NewFaceMarker(f, *m, subjUid)

	// Failed creating new marker?
	if marker == nil {
		return
	}

	markers := m.Markers()

	// Upgrade an embedding-less marker (e.g. one imported from XMP in a prior
	// pass) in place with the detected embedding instead of letting the overlap
	// check below drop the face and lose its embedding. Overlapping skips
	// rejected markers, so a rejected face is not resurrected here.
	if existing := markers.Overlapping(*marker); existing != nil {
		if existing.Embeddings().Empty() {
			landmarks := f.RelativeLandmarksJSON()

			// From the marker this detection would have created, so an upgrade records the
			// sampling exactly as a new marker does. Unmeasured stays at the sentinel rather
			// than keeping a value recorded for another sampling.
			thumbSize, embedDetail := marker.ThumbSize, marker.EmbedDetail

			// For an already-saved marker, persist first and mutate in-memory
			// only on success: a failed write must not leave an unpersisted
			// embedding (Markers.Save does not re-write existing markers), so the
			// marker stays embedding-less and is retried on the next pass.
			if existing.MarkerUID != "" {
				// thumb_size and score travel with the detector that produced them, or both gates
				// read the half this upgrade did not replace: the size bar would fall back to an
				// XMP-declared box extent, and the score bar is looked up by detect_model.
				values := Values{
					"embeddings_json": f.Embeddings.JSON(),
					"embed_model":     f.EmbedModel,
					"detect_model":    f.DetectModel,
					"landmarks_json":  landmarks,
					"thumb_size":      thumbSize,
					"embed_detail":    embedDetail,
					"score":           f.Score,
				}

				if err := existing.Updates(values); err != nil {
					log.Warnf("faces: %s while adding embedding to marker %s", err, clean.Log(existing.MarkerUID))
					return
				}
			}

			existing.SetEmbeddings(f.Embeddings, f.EmbedModel, f.DetectModel)
			existing.LandmarksJSON = landmarks
			existing.ThumbSize = thumbSize
			existing.EmbedDetail = embedDetail
			existing.Score = f.Score
		}

		return
	}

	// Append marker if it doesn't conflict with an existing (including rejected) marker.
	if !markers.Contains(*marker) {
		markers.AppendWithEmbedding(*marker)
	}
}

// ValidFaceCount returns the number of valid face markers.
func (m *File) ValidFaceCount() (c int) {
	return ValidFaceCount(m.FileUID)
}

// UpdatePhotoFaceCount updates the faces count in the index and returns it if the file is primary.
func (m *File) UpdatePhotoFaceCount() (c int, err error) {
	// Previews file of an existing photo?
	if !m.FilePrimary || m.PhotoID == 0 {
		return 0, nil
	}

	c = m.ValidFaceCount()

	err = UnscopedDb().Model(&Photo{}).
		Where("id = ?", m.PhotoID).
		UpdateColumn("photo_faces", c).Error

	return c, err
}

// SaveMarkers updates markers in the index.
func (m *File) SaveMarkers() (count int, err error) {
	if m.markers == nil {
		return 0, nil
	}

	return m.markers.Save(m)
}

// Markers finds and returns existing file markers.
func (m *File) Markers() *Markers {
	if m.markers != nil {
		return m.markers
	} else if m.FileUID == "" || m.OmitMarkers {
		m.markers = &Markers{}
	} else if res, err := FindMarkers(m.FileUID); err != nil {
		log.Warnf("file %s: %s while loading markers", clean.Log(m.FileUID), err)
		m.markers = &Markers{}
	} else {
		m.markers = &res
	}

	return m.markers
}

// MarkersForJSON returns the markers to serialize, leaving out the people whose name is withheld
// from the session reading the file. It caches its own query result, so the list Markers hands to
// SaveMarkers and AddFace stays complete. A failed query yields no markers.
func (m *File) MarkersForJSON() *Markers {
	if !m.OmitWithheldPeople {
		return m.Markers()
	}

	if m.visibleMarkers != nil {
		return m.visibleMarkers
	} else if m.FileUID == "" || m.OmitMarkers {
		m.visibleMarkers = &Markers{}
	} else if res, err := FindVisibleMarkers(m.FileUID, true); err != nil {
		log.Warnf("file %s: %s while loading markers", clean.Log(m.FileUID), err)
		m.visibleMarkers = &Markers{}
	} else {
		m.visibleMarkers = &res
	}

	return m.visibleMarkers
}

// UnsavedMarkers tests if any marker hasn't been saved yet.
func (m *File) UnsavedMarkers() bool {
	if m.markers == nil {
		return false
	}

	return m.markers.Unsaved()
}

// SubjectNames returns all known subject names.
func (m *File) SubjectNames() []string {
	return m.Markers().SubjectNames()
}

// Orientation returns the file's Exif orientation value.
func (m *File) Orientation() int {
	return clean.Orientation(m.FileOrientation)
}

// SetOrientation sets the file's Exif orientation value.
func (m *File) SetOrientation(val int, src string) *File {
	// Ignore invalid values.
	val = clean.Orientation(val)
	if val == 0 {
		return m
	}

	// Only set values with a matching or higher priority.
	if SrcPriority[src] >= SrcPriority[m.FileOrientationSrc] {
		m.FileOrientation = val
		m.FileOrientationSrc = src
	}

	return m
}

// ContentType returns the HTTP content type of the file including the codec as a parameter, if known.
func (m *File) ContentType() (contentType string) {
	if m.FileVideo {
		contentType = video.ContentType(m.FileMime, m.FileType, m.FileCodec, m.IsHDR())
	} else {
		contentType = clean.ContentType(m.FileMime)
	}

	return contentType
}
