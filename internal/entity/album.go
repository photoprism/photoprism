package entity

import (
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ulule/deepcopier"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/service/maps"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// Album types and the prefix that identifies a generated album UID.
const (
	AlbumUID    = byte('a')
	AlbumManual = "album"
	AlbumFolder = "folder"
	AlbumMoment = "moment"
	AlbumMonth  = "month"
	AlbumState  = "state"
)

// IsAlbumType reports whether s is one of the album types above.
func IsAlbumType(s string) bool {
	switch s {
	case AlbumManual, AlbumFolder, AlbumMoment, AlbumMonth, AlbumState:
		return true
	default:
		return false
	}
}

// Default sort orders, one per album type.
var (
	DefaultOrderAlbum  = sortby.NewestDesc
	DefaultOrderFolder = sortby.Added
	DefaultOrderMoment = sortby.NewestDesc
	DefaultOrderState  = sortby.Newest
	DefaultOrderMonth  = sortby.NewestDesc
)

var (
	albumGlobalLock = sync.Mutex{}
	albumLocks      sync.Map // map[string]*sync.Mutex keyed by UID or normalized title
)

// Albums is a helper slice type for working with groups of albums.
type Albums []Album

// Album represents a photo album and its metadata, including filter definitions for virtual albums.
type Album struct {
	ID               uint        `gorm:"primaryKey;size:32" json:"ID" yaml:"-"`
	AlbumUID         string      `gorm:"type:bytes;size:42;uniqueIndex:uix_albums_album_uid;" json:"UID" yaml:"UID"`
	ParentUID        string      `gorm:"type:bytes;size:42;default:'';" json:"ParentUID,omitempty" yaml:"ParentUID,omitempty"`
	AlbumSlug        string      `gorm:"type:bytes;size:160;index;" json:"Slug" yaml:"Slug"`
	AlbumPath        string      `gorm:"type:bytes;size:1024;index;" json:"Path,omitempty" yaml:"Path,omitempty"`
	AlbumType        string      `gorm:"type:bytes;size:8;default:'album';" json:"Type" yaml:"Type,omitempty"`
	AlbumTitle       string      `gorm:"size:160;index;" json:"Title" yaml:"Title"`
	AlbumLocation    string      `gorm:"size:160;" json:"Location" yaml:"Location,omitempty"`
	AlbumCategory    string      `gorm:"size:100;index;" json:"Category" yaml:"Category,omitempty"`
	AlbumCaption     string      `gorm:"size:1024;" json:"Caption" yaml:"Caption,omitempty"`
	AlbumDescription string      `gorm:"size:2048;" json:"Description" yaml:"Description,omitempty"`
	AlbumNotes       string      `gorm:"size:1024;" json:"Notes" yaml:"Notes,omitempty"`
	AlbumFilter      string      `gorm:"type:bytes;size:2048;default:'';" json:"Filter" yaml:"Filter,omitempty"`
	AlbumOrder       string      `gorm:"type:bytes;size:32;" json:"Order" yaml:"Order,omitempty"`
	AlbumTemplate    string      `gorm:"type:bytes;size:255;" json:"Template" yaml:"Template,omitempty"`
	AlbumState       string      `gorm:"size:100;index;" json:"State" yaml:"State,omitempty"`
	AlbumCountry     string      `gorm:"type:bytes;size:2;index:idx_albums_country_year_month;default:'zz';" json:"Country" yaml:"Country,omitempty"`
	AlbumYear        int         `gorm:"index:idx_albums_country_year_month;size:32;" json:"Year" yaml:"Year,omitempty"`
	AlbumMonth       int         `gorm:"index:idx_albums_country_year_month;size:32;" json:"Month" yaml:"Month,omitempty"`
	AlbumDay         int         `gorm:"index:idx_albums_ymd;size:32;" json:"Day" yaml:"Day,omitempty"`
	AlbumFavorite    bool        `json:"Favorite" yaml:"Favorite,omitempty"`
	AlbumPrivate     bool        `json:"Private" yaml:"Private,omitempty"`
	Thumb            string      `gorm:"type:bytes;size:128;index;default:'';" json:"Thumb" yaml:"Thumb,omitempty"`
	ThumbSrc         string      `gorm:"type:bytes;size:8;default:'';" json:"ThumbSrc,omitempty" yaml:"ThumbSrc,omitempty"`
	CreatedBy        string      `gorm:"type:bytes;size:42;index" json:"CreatedBy,omitempty" yaml:"CreatedBy,omitempty"`
	CreatedAt        time.Time   `json:"CreatedAt" yaml:"CreatedAt,omitempty"`
	UpdatedAt        time.Time   `json:"UpdatedAt" yaml:"UpdatedAt,omitempty"`
	PublishedAt      *time.Time  `gorm:"index" json:"PublishedAt,omitempty" yaml:"PublishedAt,omitempty"`
	DeletedAt        DeletedAt   `gorm:"index" json:"DeletedAt" yaml:"DeletedAt,omitempty"`
	Photos           PhotoAlbums `gorm:"foreignKey:AlbumUID;references:AlbumUID;-:migration" json:"-" yaml:"Photos,omitempty"`
}

// AfterUpdate flushes the album cache when an album is updated.
func (m *Album) AfterUpdate(tx *gorm.DB) (err error) {
	FlushAlbumCache()
	return
}

// AfterDelete flushes the album cache when an album is deleted.
func (m *Album) AfterDelete(tx *gorm.DB) (err error) {
	FlushAlbumCache()
	return
}

// TableName returns the entity table name.
func (Album) TableName() string {
	return "albums"
}

// UpdateAlbum updates album attributes directly in the database by UID.
func UpdateAlbum(albumUID string, values any) (err error) {
	if rnd.InvalidUID(albumUID, AlbumUID) {
		return fmt.Errorf("album: invalid uid %s", clean.Log(albumUID))
	} else if err = Db().Model(&Album{}).Where("album_uid = ?", albumUID).UpdateColumns(values).Error; err != nil {
		return err
	}

	return nil
}

// AddPhotoToAlbums adds a photo UID to multiple albums and automatically creates them with default ownership when required.
func AddPhotoToAlbums(uid string, albums []string) (err error) {
	return AddPhotoToUserAlbums(uid, albums, DefaultOrderAlbum, OwnerUnknown)
}

// AddPhotoToUserAlbums adds a photo UID to multiple albums while creating any missing albums for the given user.
func AddPhotoToUserAlbums(photoUid string, albums []string, sortOrder, userUid string) (err error) {
	if photoUid == "" || len(albums) == 0 {
		// Do nothing.
		return nil
	}

	if !rnd.IsUID(photoUid, PhotoUID) {
		return fmt.Errorf("album: can not add invalid photo uid %s", clean.Log(photoUid))
	}

	for _, album := range albums {
		if album == "" {
			log.Debugf("album: cannot add photo uid %s because album id was not specified", clean.Log(photoUid))
			continue
		}

		unlock := lockAlbumKey(album)
		if lockErr := addPhotoToAlbumLocked(photoUid, album, sortOrder, userUid); lockErr != nil {
			err = lockErr
		}
		unlock()
	}

	return err
}

// lockAlbumKey acquires a per-album mutex keyed by UID or normalized title to avoid
// serializing unrelated album updates while still preventing duplicate creation when
// multiple goroutines target the same album concurrently.
func lockAlbumKey(album string) func() {
	key := strings.TrimSpace(album)

	if key == "" {
		albumGlobalLock.Lock()
		return albumGlobalLock.Unlock
	}

	if rnd.IsUID(key, AlbumUID) {
		// keep UID as-is so existing albums share the same lock
	} else {
		key = strings.ToLower(key)
	}

	locker, _ := albumLocks.LoadOrStore(key, &sync.Mutex{})
	mu := locker.(*sync.Mutex)
	mu.Lock()

	return mu.Unlock
}

// addPhotoToAlbumLocked looks up or creates the album and adds the picture with Album.addPhoto,
// assuming the caller already holds the per-album mutex.
func addPhotoToAlbumLocked(photoUid, album, sortOrder, userUid string) (err error) {
	var target *Album

	if rnd.IsUID(album, AlbumUID) {
		// Deleted albums are included, so their filter applies; an unknown album gets an entry.
		var found []Album
		if err = UnscopedDb().Where("album_uid = ?", album).Limit(1).Find(&found).Error; err != nil {
			log.Errorf("album: %s (add photo %s to albums)", err.Error(), photoUid)
			return err
		} else if len(found) > 0 {
			target = &found[0]
		} else {
			target = &Album{AlbumUID: album}
		}
	} else {
		a := NewUserAlbum(album, AlbumManual, sortOrder, userUid)

		if found := a.Find(); found != nil {
			target = found
		} else if err = a.Create(); err == nil {
			target = a
		} else {
			log.Errorf("album: %s (add photo %s to albums)", err.Error(), photoUid)
		}
	}

	if target == nil || target.AlbumUID == "" {
		return err
	}

	albumUid := target.AlbumUID

	if _, _, err = target.addPhoto(photoUid); err != nil {
		log.Errorf("album: %s (add photo %s to albums)", err.Error(), photoUid)
	}

	if updateErr := UpdateAlbum(albumUid, Values{"updated_at": TimeStamp()}); updateErr != nil {
		if err == nil {
			err = updateErr
		}
	}

	return err
}

// NewAlbum creates a new album of the given type using default ownership.
func NewAlbum(albumTitle, albumType string) *Album {
	return NewUserAlbum(albumTitle, albumType, sortby.NewestDesc, OwnerUnknown)
}

// NewUserAlbum creates a new album owned by a user and pre-fills timestamps/order defaults.
func NewUserAlbum(albumTitle, albumType, sortOrder, userUid string) *Album {
	now := Now()

	// Set default type.
	if albumType == "" {
		albumType = AlbumManual
	}

	// Set default sort order.
	if sortOrder == "" {
		sortOrder = DefaultOrderAlbum
	}

	// Set default values.
	result := &Album{
		AlbumOrder: sortOrder,
		AlbumType:  albumType,
		CreatedAt:  now,
		UpdatedAt:  now,
		CreatedBy:  userUid,
	}

	result.normalizeOrder()

	// Set album title.
	result.SetTitle(albumTitle)

	return result
}

// NewFolderAlbum creates a new album representing a filesystem folder.
func NewFolderAlbum(albumTitle, albumPath, albumFilter string) *Album {
	albumSlug := txt.SlugUnique(albumPath)

	if albumTitle == "" || albumSlug == "" || albumPath == "" || albumFilter == "" {
		return nil
	}

	now := Now()

	result := &Album{
		AlbumOrder:  DefaultOrderFolder,
		AlbumType:   AlbumFolder,
		AlbumSlug:   txt.Clip(albumSlug, txt.ClipSlug),
		AlbumPath:   ClipPath(albumPath),
		AlbumFilter: albumFilter,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	result.SetTitle(albumTitle)

	return result
}

// NewMomentsAlbum creates a new automatically generated moment album.
func NewMomentsAlbum(albumTitle, albumSlug, albumFilter string) *Album {
	if albumTitle == "" || albumSlug == "" || albumFilter == "" {
		return nil
	}

	now := Now()

	result := &Album{
		AlbumOrder:  DefaultOrderMoment,
		AlbumType:   AlbumMoment,
		AlbumSlug:   txt.Clip(albumSlug, txt.ClipSlug),
		AlbumFilter: albumFilter,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	result.SetTitle(albumTitle)

	return result
}

// NewStateAlbum creates an automatically generated album for a specific state or region.
func NewStateAlbum(albumTitle, albumSlug, albumFilter string) *Album {
	albumTitle = strings.TrimSpace(albumTitle)
	albumSlug = strings.TrimSpace(albumSlug)

	if albumTitle == "" || albumSlug == "" || albumFilter == "" {
		return nil
	}

	now := Now()

	result := &Album{
		AlbumOrder:  DefaultOrderState,
		AlbumType:   AlbumState,
		AlbumSlug:   txt.Clip(albumSlug, txt.ClipSlug),
		AlbumFilter: albumFilter,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	result.SetTitle(albumTitle)

	return result
}

// NewMonthAlbum creates an automatically generated album for a specific month.
func NewMonthAlbum(albumTitle, albumSlug string, year, month int) *Album {
	albumTitle = strings.TrimSpace(albumTitle)
	albumSlug = strings.TrimSpace(albumSlug)

	if albumTitle == "" || albumSlug == "" || year < 1 || month < 1 || month > 12 {
		return nil
	}

	f := form.SearchPhotos{
		Year:   strconv.Itoa(year),
		Month:  strconv.Itoa(month),
		Public: true,
	}

	now := Now()

	result := &Album{
		AlbumOrder:  DefaultOrderMonth,
		AlbumType:   AlbumMonth,
		AlbumSlug:   albumSlug,
		AlbumFilter: f.Serialize(),
		AlbumYear:   year,
		AlbumMonth:  month,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	result.SetTitle(albumTitle)

	return result
}

// FindMonthAlbum returns the matching month album or nil if none exists.
func FindMonthAlbum(year, month int) *Album {
	m := Album{}

	if year < 1 || month < 1 || month > 12 {
		return nil
	}

	if UnscopedDb().First(&m, "album_year = ? AND album_month = ? AND album_type = ?", year, month, AlbumMonth).Error != nil {
		return nil
	}

	return &m
}

// FindAlbumBySlug returns the album with the given slug/type combination.
func FindAlbumBySlug(albumSlug, albumType string) *Album {
	m := Album{}

	if albumSlug == "" || albumSlug == UnknownSlug {
		return nil
	}

	if UnscopedDb().First(&m, "album_slug = ? AND album_type = ?", albumSlug, albumType).Error != nil {
		return nil
	}

	return &m
}

// FindAlbumByAttr returns an album matching any of the provided slugs or filters.
func FindAlbumByAttr(slugs, filters []string, albumType string) *Album {
	m := Album{}

	if len(slugs) == 0 && len(filters) == 0 {
		return nil
	}

	stmt := UnscopedDb()

	if albumType != "" {
		stmt = stmt.Where("album_type = ?", albumType)
	}

	if len(filters) == 0 {
		stmt = stmt.Where("album_slug IN (?)", slugs)
	} else {
		stmt = stmt.Where("album_slug IN (?) OR album_filter IN (?)", slugs, filters)
	}

	if stmt.First(&m).Error != nil {
		return nil
	}

	return &m
}

// FindFolderAlbum looks up a folder album by its canonical path or slug.
func FindFolderAlbum(albumPath string) *Album {
	albumPath = clean.SlashPath(albumPath)
	albumSlugs := folderAlbumSlugCandidates(albumPath)

	if len(albumSlugs) == 0 {
		return nil
	}

	// Prefer an exact path match so emoji child folders do not collide with parent
	// slugs (e.g. "ins/🍷" and "ins" both normalize to "ins").
	if m := findFolderAlbumByPath(albumPath); m != nil {
		return m
	}

	// Fallback for legacy rows created before album_path was persisted.
	m := Album{}
	stmt := UnscopedDb().Where("album_type = ? AND album_slug IN (?)", AlbumFolder, albumSlugs).
		Where("(album_path IS NULL OR album_path = '')")

	if stmt.First(&m).Error == nil {
		return &m
	}

	return nil
}

// findFolderAlbumByPath returns the folder album whose path matches byte-exact.
// MariaDB's utf8mb4_unicode_ci collation gives most emoji the same weight, so the
// "album_path = ?" query can also return a sibling folder that differs only by
// emoji; each candidate row is therefore re-checked in Go before it is accepted.
func findFolderAlbumByPath(albumPath string) *Album {
	if albumPath == "" {
		return nil
	}

	var matches Albums

	if err := UnscopedDb().
		Where("album_type = ? AND album_path = ?", AlbumFolder, albumPath).
		Find(&matches).Error; err != nil {
		return nil
	}

	for i := range matches {
		if matches[i].AlbumPath == albumPath {
			return &matches[i]
		}
	}

	return nil
}

// AlbumSearch creates a new Album to be used as parameter for FindAlbum.
func AlbumSearch(albumUid, albumTitle, albumType string) Album {
	// Set default type.
	if albumType == "" {
		albumType = AlbumManual
	}

	// Set default values.
	result := Album{
		AlbumType: albumType,
		AlbumUID:  albumUid,
	}

	// Set album title.
	if albumTitle != "" {
		result.SetTitle(albumTitle)
	}

	return result
}

// FindAlbum retrieves the matching record from the database and updates the entity.
func FindAlbum(find Album) *Album {
	m := Album{}

	// Search by UID.
	if rnd.IsUID(find.AlbumUID, AlbumUID) {
		if UnscopedDb().First(&m, "album_uid = ?", find.AlbumUID).Error != nil {
			return nil
		} else if m.AlbumUID != "" {
			albumCache.SetDefault(m.AlbumUID, m)
			return &m
		}
	}

	// Otherwise, album type and slug are required.
	if find.AlbumType == "" || find.AlbumSlug == "" {
		return nil
	}

	// Create search condition.
	stmt := UnscopedDb().Where("album_type = ?", find.AlbumType)

	// Search by slug and filter or title.
	namedSlug := find.AlbumSlug != "" && find.AlbumSlug != UnknownSlug

	if find.AlbumType != AlbumManual {
		switch {
		case find.AlbumFilter != "" && namedSlug:
			stmt = stmt.Where("album_slug = ? OR album_filter = ?", find.AlbumSlug, find.AlbumFilter)
		case find.AlbumFilter != "":
			stmt = stmt.Where("album_filter = ?", find.AlbumFilter)
		case namedSlug:
			stmt = stmt.Where("album_slug = ?", find.AlbumSlug)
		default:
			return nil
		}
	} else {
		switch {
		case find.AlbumTitle != "" && namedSlug:
			stmt = stmt.Where("album_slug = ? OR "+clean.SqlLikeCond(DbDialect(), false, "album_title"), find.AlbumSlug, clean.SqlLike(find.AlbumTitle))
		case namedSlug:
			stmt = stmt.Where("album_slug = ?", find.AlbumSlug)
		case find.AlbumTitle != "":
			stmt = stmt.Where(clean.SqlLikeCond(DbDialect(), false, "album_title"), clean.SqlLike(find.AlbumTitle))
		default:
			return nil
		}
	}

	// Filter by creator if the album has not been published yet.
	if find.CreatedBy != "" {
		stmt = stmt.Where("published_at > ? OR created_by = ?", Now(), find.CreatedBy)
	}

	// Find first matching record.
	if stmt.First(&m).Error != nil {
		return nil
	}

	// Cache result.
	if m.AlbumUID != "" {
		albumCache.SetDefault(m.AlbumUID, m)
	}

	return &m
}

// HasID tests if the album has a valid id and uid.
func (m *Album) HasID() bool {
	if m == nil {
		return false
	}

	return m.ID > 0 && rnd.IsUID(m.AlbumUID, AlbumUID)
}

// Find retrieves the matching record from the database and updates the entity.
func (m *Album) Find() *Album {
	return FindAlbum(*m)
}

// BeforeCreate creates a random UID if needed before inserting a new row to the database.
func (m *Album) BeforeCreate(tx *gorm.DB) error {
	if rnd.IsUID(m.AlbumUID, AlbumUID) {
		return nil
	}

	m.AlbumUID = rnd.GenerateUID(AlbumUID)

	tx.Statement.SetColumn("AlbumUID", m.AlbumUID)

	return nil
}

// String returns the id or name as string.
func (m *Album) String() string {
	if m == nil {
		return "Album<nil>"
	}

	if m.AlbumSlug != "" && m.AlbumSlug != UnknownSlug {
		return clean.Log(m.AlbumSlug)
	}

	if m.AlbumTitle != "" {
		return clean.Log(m.AlbumTitle)
	}

	if m.AlbumUID != "" {
		return clean.Log(m.AlbumUID)
	}

	return "*Album"
}

// IsMoment tests if the album is of type moment.
func (m *Album) IsMoment() bool {
	return m.AlbumType == AlbumMoment
}

// IsState tests if the album is of type state.
func (m *Album) IsState() bool {
	return m.AlbumType == AlbumState
}

// IsDefault tests if the album is a regular album.
func (m *Album) IsDefault() bool {
	return m.AlbumType == AlbumManual
}

// SetTitle changes the album name.
func (m *Album) SetTitle(title string) *Album {
	title = strings.Trim(clean.StripControl(title), "_&|{}<>: \n\r\t\\")
	title = strings.ReplaceAll(title, "\"", "“")
	title = txt.Shorten(title, txt.ClipDefault, txt.Ellipsis)

	if title == "" {
		title = m.CreatedAt.Format("January 2006")
	}

	m.AlbumTitle = title

	if m.AlbumType == AlbumManual || m.AlbumSlug == "" {
		if len(m.AlbumTitle) < txt.ClipSlug {
			m.AlbumSlug = txt.Slug(m.AlbumTitle)
		} else {
			m.AlbumSlug = txt.Slug(m.AlbumTitle) + "-" + m.AlbumUID
		}
	}

	if m.AlbumSlug == "" {
		m.AlbumSlug = UnknownSlug
	}

	return m
}

// SetLocation sets a new album location.
func (m *Album) SetLocation(location, state, country string) *Album {
	if location = clean.StripControl(location); location != "" {
		m.AlbumLocation = txt.Shorten(location, txt.ClipDefault, txt.Ellipsis)
	}

	if state != "" || country != "" && country != "zz" {
		m.AlbumCountry = txt.Clip(country, txt.ClipCountry)
		m.AlbumState = txt.Clip(clean.State(state, country), txt.ClipCategory)
	}

	return m
}

// UpdateTitleAndLocation updates title, location, and slug of generated albums if needed.
func (m *Album) UpdateTitleAndLocation(title, location, state, country, slug string) error {
	if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	title = txt.Clip(title, txt.ClipDefault)
	slug = txt.Clip(slug, txt.ClipSlug)

	if title == "" || slug == "" {
		return nil
	}

	changed := false

	if m.AlbumSlug != slug {
		m.AlbumSlug = slug
		changed = true
	}

	if !changed && state == m.AlbumState && (country == m.AlbumCountry || country == "" && m.AlbumCountry == "zz") {
		return nil
	}

	m.SetTitle(title)

	// Skip location?
	if location == "" && state == "" && (country == "" || country == "zz") {
		return m.Updates(Values{
			"album_title": m.AlbumTitle,
			"album_slug":  m.AlbumSlug,
		})
	}

	m.SetLocation(location, state, country)

	return m.Updates(Values{
		"album_title":    m.AlbumTitle,
		"album_location": m.AlbumLocation,
		"album_state":    m.AlbumState,
		"album_country":  m.AlbumCountry,
		"album_slug":     m.AlbumSlug,
	})
}

// UpdateTitleAndState updates the album location.
func (m *Album) UpdateTitleAndState(title, slug, stateName, countryCode string) error {
	if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	title = txt.Clip(title, txt.ClipDefault)
	slug = txt.Clip(slug, txt.ClipSlug)

	if title == "" || slug == "" || stateName == "" || countryCode == "" {
		return nil
	}

	changed := false
	countryName := maps.CountryName(countryCode)

	if m.AlbumCountry != countryCode {
		m.AlbumCountry = countryCode
		changed = true
	}

	if changed || m.AlbumLocation == "" {
		m.AlbumLocation = countryName
		changed = true
	}

	if m.AlbumState != stateName {
		m.AlbumState = stateName
		changed = true
	}

	if m.AlbumSlug != slug {
		m.AlbumSlug = slug
		changed = true
	}

	if !changed {
		return nil
	}

	m.SetTitle(title)

	return m.Updates(Values{"album_title": m.AlbumTitle, "album_slug": m.AlbumSlug, "album_location": m.AlbumLocation, "album_country": m.AlbumCountry, "album_state": m.AlbumState})
}

// SaveForm updates the entity using form data and stores it in the database.
func (m *Album) SaveForm(f *form.Album) error {
	if m == nil {
		return errors.New("album must not be nil - you may have found a bug")
	} else if f == nil {
		return fmt.Errorf("form is nil")
	}

	order := m.AlbumOrder

	// Checked before the form is copied, so a refused value leaves the album unchanged.
	if thumb, err := coverThumb(f.Thumb, m.Thumb); err != nil {
		return err
	} else {
		f.Thumb = thumb
	}

	if err := deepcopier.Copy(m).From(f); err != nil {
		return err
	}

	m.AlbumCountry = clean.Country(m.AlbumCountry)
	m.normalizeText()

	// Keeps a stored order as it is unless the form changes it.
	if m.AlbumOrder != order {
		m.normalizeOrder()
	}

	if m.AlbumCategory != "" {
		m.AlbumCategory = txt.Clip(txt.Title(m.AlbumCategory), txt.ClipCategory)
	}

	if f.AlbumTitle != "" {
		m.SetTitle(f.AlbumTitle)
	}

	return m.Save()
}

// normalizeOrder stores the sort order in its canonical form if that fits the column.
func (m *Album) normalizeOrder() {
	m.AlbumOrder = sortby.Normalize(m.AlbumOrder)
}

// normalizeText removes control characters from the text values a form or backup file sets directly,
// keeping line breaks in the caption, description and notes.
func (m *Album) normalizeText() {
	for _, s := range []*string{&m.ParentUID, &m.AlbumSlug, &m.AlbumType, &m.AlbumTitle, &m.AlbumLocation,
		&m.AlbumCategory, &m.AlbumFilter, &m.AlbumOrder, &m.AlbumTemplate, &m.AlbumState, &m.AlbumCountry,
		&m.Thumb, &m.ThumbSrc, &m.CreatedBy} {
		*s = clean.StripControl(*s)
	}

	for _, s := range []*string{&m.AlbumCaption, &m.AlbumDescription, &m.AlbumNotes} {
		*s = clean.Text(*s)
	}
}

// Update sets a new value for a database column.
func (m *Album) Update(attr string, value any) error {
	if m == nil {
		return errors.New("album must not be nil - you may have found a bug")
	} else if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	return UnscopedDb().Model(m).Update(attr, value).Error
}

// Updates multiple columns in the database.
func (m *Album) Updates(values any) error {
	if m == nil {
		return errors.New("album must not be nil - you may have found a bug")
	} else if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	return UnscopedDb().Model(m).Updates(values).Error
}

// extractAlbumFilterPath extracts a normalized path value from a serialized search filter.
func extractAlbumFilterPath(albumFilter string) string {
	if strings.TrimSpace(albumFilter) == "" {
		return ""
	}

	frm := form.SearchPhotos{Query: albumFilter}

	if err := frm.ParseQueryString(); err != nil || frm.Path == "" {
		return ""
	}

	return clean.SlashPath(frm.Path)
}

// shouldRepairFolderAlbumTitle reports whether a folder album title likely
// still reflects a collision state and should be repaired.
func shouldRepairFolderAlbumTitle(currentTitle, folderTitle, albumPath, albumFilter string) bool {
	albumPath = clean.SlashPath(albumPath)
	folderTitle = strings.TrimSpace(folderTitle)
	currentTitle = strings.TrimSpace(currentTitle)

	switch {
	case folderTitle == "":
		return false
	case currentTitle == "":
		return true
	case currentTitle == folderTitle:
		return false
	}

	parentPath := path.Dir(albumPath)

	if parentPath == "" || parentPath == "." || parentPath == "/" {
		return false
	}

	parentPath = clean.SlashPath(parentPath)

	parentTitle := txt.Title(path.Base(parentPath))

	if parentTitle == "" {
		return false
	}

	if strings.EqualFold(currentTitle, parentTitle) && !strings.EqualFold(folderTitle, parentTitle) {
		return true
	}

	filterPath := extractAlbumFilterPath(albumFilter)

	if filterPath == "" || filterPath == albumPath {
		return false
	}

	filterTitle := txt.Title(path.Base(filterPath))

	if filterTitle == "" {
		return false
	}

	return strings.EqualFold(currentTitle, filterTitle) && !strings.EqualFold(folderTitle, filterTitle)
}

// UpdateFolder updates the path, filter, slug, and repairable title for a folder album.
func (m *Album) UpdateFolder(albumPath, albumFilter, albumTitle string) error {
	if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	albumPath = ClipPath(clean.SlashPath(albumPath))
	albumSlug := txt.SlugUnique(albumPath)
	repairTitle := shouldRepairFolderAlbumTitle(m.AlbumTitle, albumTitle, albumPath, m.AlbumFilter)

	if albumSlug == "" || albumPath == "" || albumFilter == "" || !m.HasID() {
		return fmt.Errorf("folder album must have a path and filter")
	} else if m.AlbumPath == albumPath && m.AlbumFilter == albumFilter && m.AlbumSlug == albumSlug && !repairTitle {
		// Nothing changed.
		return nil
	}

	values := Values{
		"AlbumPath":   albumPath,
		"AlbumFilter": albumFilter,
		"AlbumSlug":   albumSlug,
	}

	if repairTitle {
		m.SetTitle(albumTitle)
		values["AlbumTitle"] = m.AlbumTitle
	}

	if err := m.Updates(values); err != nil {
		return err
	} else if err = clearDuplicateFolderAlbumPaths(albumPath, m.ID); err != nil {
		return err
	}

	return nil
}

// clearDuplicateFolderAlbumPaths nulls album_path on other folder albums that share
// the exact same path so a single album owns it. The candidate query is collation-
// fuzzy on MariaDB (see findFolderAlbumByPath), so each row is re-checked byte-exact
// before its path is cleared to avoid wiping an emoji sibling's path.
func clearDuplicateFolderAlbumPaths(albumPath string, keepID uint) error {
	if albumPath == "" {
		return nil
	}

	var matches Albums

	if err := UnscopedDb().
		Where("album_type = ? AND album_path = ? AND id <> ?", AlbumFolder, albumPath, keepID).
		Find(&matches).Error; err != nil {
		return err
	}

	duplicateIDs := make([]uint, 0, len(matches))

	for i := range matches {
		if matches[i].AlbumPath == albumPath {
			duplicateIDs = append(duplicateIDs, matches[i].ID)
		}
	}

	if len(duplicateIDs) == 0 {
		return nil
	}

	return UnscopedDb().Exec("UPDATE albums SET album_path = NULL WHERE id IN (?)", duplicateIDs).Error
}

// Save updates the record in the database or inserts a new record if it does not already exist.
func (m *Album) Save() error {
	if err := Db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(m).Error; err != nil {
			return err
		}

		return m.savePhotos(tx)
	}); err != nil {
		return err
	} else {
		event.PublishUserEntities("albums", event.EntityUpdated, []string{m.AlbumUID}, m.CreatedBy)
		return nil
	}
}

// Create inserts a new row to the database.
func (m *Album) Create() error {
	if err := Db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return err
		}

		return m.savePhotos(tx)
	}); err != nil {
		return err
	}

	m.PublishCountChange(1)
	event.PublishUserEntities("albums", event.EntityCreated, []string{m.AlbumUID}, m.CreatedBy)

	return nil
}

// savePhotos saves the picture references of the album, e.g. those restored from a backup file.
func (m *Album) savePhotos(tx *gorm.DB) error {
	for i := range m.Photos {
		m.Photos[i].AlbumUID = m.AlbumUID

		if err := tx.Save(&m.Photos[i]).Error; err != nil {
			return err
		}
	}

	return nil
}

// PublishCountChange publishes an event with the added or removed number of albums.
func (m *Album) PublishCountChange(n int) {
	data := event.Data{"count": n}

	switch m.AlbumType {
	case AlbumManual:
		event.Publish("count.albums", data)
	case AlbumMoment:
		event.Publish("count.moments", data)
	case AlbumMonth:
		event.Publish("count.months", data)
	case AlbumFolder:
		event.Publish("count.folders", data)
	}
}

// Delete marks the entity as deleted in the database.
func (m *Album) Delete() error {
	if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	if m.Deleted() {
		return nil
	}

	now := Now()

	if err := UnscopedDb().Model(m).UpdateColumns(Values{"updated_at": now, "deleted_at": now}).Error; err != nil {
		return err
	} else {
		m.UpdatedAt = now
		m.DeletedAt = DeletedAtTime(now)
		FlushAlbumCache()
	}

	m.PublishCountChange(-1)
	event.EntitiesDeleted("albums", []string{m.AlbumUID})

	return DeleteShareLinks(m.AlbumUID)
}

// DeletePermanently permanently removes an album from the index.
func (m *Album) DeletePermanently() error {
	if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	wasDeleted := m.Deleted()

	if err := UnscopedDb().Delete(m).Error; err != nil {
		return err
	}

	// Remove the photo links only once the album row is gone, so a failed delete keeps them.
	if err := UnscopedDb().Where("album_uid = ?", m.AlbumUID).Delete(&PhotoAlbum{}).Error; err != nil {
		log.Warnf("album: %s (remove photo links of %s)", clean.Error(err), clean.Log(m.AlbumUID))
	}

	if !wasDeleted {
		m.PublishCountChange(-1)
		event.EntitiesDeleted("albums", []string{m.AlbumUID})
	}

	return DeleteShareLinks(m.AlbumUID)
}

// Deleted tests if the entity is deleted.
func (m *Album) Deleted() bool {
	if !m.DeletedAt.Valid {
		return false
	}

	return !m.DeletedAt.Time.IsZero()
}

// Restore restores the entity in the database.
func (m *Album) Restore() error {
	if !m.HasID() {
		return fmt.Errorf("album does not exist")
	}

	if !m.Deleted() {
		return nil
	}

	if err := UnscopedDb().Model(m).Update("DeletedAt", nil).Error; err != nil {
		return err
	}

	m.DeletedAt = DeletedAt{}

	m.PublishCountChange(1)
	event.PublishUserEntities("albums", event.EntityCreated, []string{m.AlbumUID}, m.CreatedBy)

	return nil
}

// Title returns the album title.
func (m *Album) Title() string {
	return m.AlbumTitle
}

// ZipName returns the zip download filename.
func (m *Album) ZipName() string {
	s := txt.Slug(m.AlbumTitle)

	if len(s) < 2 {
		s = fmt.Sprintf("photoprism-album-%s", m.AlbumUID)
	}

	return fmt.Sprintf("%s.zip", s)
}

// AddPhotos adds photos to an existing album.
func (m *Album) AddPhotos(photos PhotosInterface) (added PhotoAlbums) {
	if !m.HasID() {
		return added
	}

	// Add album entries.
	for _, photoUid := range photos.UIDs() {
		if !rnd.IsUID(photoUid, PhotoUID) {
			continue
		}

		// Add photo to album.
		if entry, changed, err := m.addPhoto(photoUid); err != nil {
			log.Errorf("album: %s (add to album %s)", err.Error(), m)
		} else if changed {
			added = append(added, entry)
		}
	}

	// Refresh updated timestamp.
	if err := UpdateAlbum(m.AlbumUID, Values{"updated_at": TimeStamp()}); err != nil {
		log.Errorf("album: %s (update %s)", err.Error(), m)
	}

	return added
}

// addPhoto adds a picture to the album and reports whether its entries changed. An album with a filter
// stores no entry for it, since the filter decides its pictures, and only removes an entry that hides it.
func (m *Album) addPhoto(photoUid string) (entry PhotoAlbum, changed bool, err error) {
	entry = PhotoAlbum{AlbumUID: m.AlbumUID, PhotoUID: photoUid, Hidden: false}

	if m.AlbumFilter == "" {
		err = entry.Save()
		return entry, true, err
	}

	res := UnscopedDb().Where("album_uid = ? AND photo_uid = ? AND hidden = TRUE", m.AlbumUID, photoUid).Delete(&PhotoAlbum{})

	return entry, res.RowsAffected > 0, res.Error
}

// RemovePhotos removes photos from an album.
func (m *Album) RemovePhotos(uids []string) (removed PhotoAlbums) {
	if !m.HasID() {
		return removed
	}

	for _, uid := range uids {
		if !rnd.IsUID(uid, PhotoUID) {
			continue
		}

		entry := PhotoAlbum{AlbumUID: m.AlbumUID, PhotoUID: uid, Hidden: true}

		if err := entry.Save(); err != nil {
			log.Errorf("album: %s (remove from album %s)", err.Error(), m)
		} else {
			removed = append(removed, entry)
		}
	}

	// Refresh updated timestamp.
	if err := UpdateAlbum(m.AlbumUID, Values{"updated_at": TimeStamp()}); err != nil {
		log.Errorf("album: %s (update %s)", err.Error(), m)
	}

	return removed
}

// Links returns all share links for this entity.
func (m *Album) Links() Links {
	return FindLinks("", m.AlbumUID)
}
