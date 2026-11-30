package search

import (
	"strings"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// limitPhotoFilters reports whether a search applies only the allowed filters of its request, and returns
// the album named by the scope, if any. It applies to sessions without full photo detail, the share path,
// and albums with a stored filter; searches without a session keep all filters.
func limitPhotoFilters(scope string, sess *entity.Session, shared bool) (limit bool, album entity.Album) {
	if sess == nil && !shared {
		return false, album
	}

	limit = shared || !sess.SeesFullDetail(acl.ResourcePhotos)

	// An album UID whose lookup fails applies the allowed filters as well.
	if rnd.IsUID(scope, entity.AlbumUID) {
		if found, err := entity.CachedAlbumByUID(scope); err != nil {
			limit = true
		} else {
			album = found
			limit = limit || album.AlbumFilter != ""
		}
	}

	return limit, album
}

// LimitsPhotoFilters reports whether a photo search by the session in the given scope applies only the
// allowed filters of its request.
func LimitsPhotoFilters(scope string, sess *entity.Session) bool {
	limit, _ := limitPhotoFilters(strings.ToLower(scope), sess, false)
	return limit
}

// scopeAlbum returns the album with the given UID, reusing found when it already is that album. A limited
// search has already looked the album up, so it does not look it up again.
func scopeAlbum(uid string, found entity.Album, limit bool) (entity.Album, error) {
	if found.AlbumUID != "" && found.AlbumUID == uid {
		return found, nil
	} else if limit {
		return entity.Album{}, ErrNotFound
	}

	return entity.CachedAlbumByUID(uid)
}

// allowedFaces returns a face filter that sets a minimum number of faces, or yes or no, and an empty
// string for any other value.
func allowedFaces(s string) string {
	if txt.IsUInt(s) || txt.Yes(s) || txt.No(s) {
		return s
	}

	return ""
}

// allowedPhotoFilters returns a form with the plain words, scope, paging and sort of a request, and the
// filters listed below. Other filters are dropped.
func allowedPhotoFilters(f form.SearchPhotos) form.SearchPhotos {
	return form.SearchPhotos{
		Query:     f.Query,
		Scope:     f.Scope,
		UID:       f.UID,
		Primary:   f.Primary,
		Count:     f.Count,
		Offset:    f.Offset,
		Order:     f.Order,
		Reverse:   f.Reverse,
		Merged:    f.Merged,
		Details:   f.Details,
		Type:      f.Type,
		Photo:     f.Photo,
		Image:     f.Image,
		Raw:       f.Raw,
		Live:      f.Live,
		Video:     f.Video,
		Animated:  f.Animated,
		Audio:     f.Audio,
		Vector:    f.Vector,
		Document:  f.Document,
		Media:     f.Media,
		Panorama:  f.Panorama,
		Portrait:  f.Portrait,
		Landscape: f.Landscape,
		Square:    f.Square,
		Fisheye:   f.Fisheye,
		Scan:      f.Scan,
		Mp:        f.Mp,
		Color:     f.Color,
		Mono:      f.Mono,
		Chroma:    f.Chroma,
		Favorite:  f.Favorite,
		Taken:     f.Taken,
		Year:      f.Year,
		Month:     f.Month,
		Day:       f.Day,
		Before:    f.Before,
		After:     f.After,
		Country:   f.Country,
		State:     f.State,
		City:      f.City,
		Near:      f.Near,
		S2:        f.S2,
		Olc:       f.Olc,
		Lat:       f.Lat,
		Lng:       f.Lng,
		Dist:      f.Dist,
		Latlng:    f.Latlng,
		Camera:    f.Camera,
		Lens:      f.Lens,
		Iso:       f.Iso,
		Mm:        f.Mm,
		F:         f.F,
		Faces:     allowedFaces(f.Faces),
		Quality:   f.Quality,
		Public:    f.Public,
		Label:     f.Label,
		Keywords:  f.Keywords,
	}
}

// allowedGeoFilters returns a geo search form with the plain words, scope and paging of a request, and
// the filters listed below. Other filters are dropped.
func allowedGeoFilters(f form.SearchPhotosGeo) form.SearchPhotosGeo {
	return form.SearchPhotosGeo{
		Query:     f.Query,
		Scope:     f.Scope,
		UID:       f.UID,
		Count:     f.Count,
		Offset:    f.Offset,
		Type:      f.Type,
		Photo:     f.Photo,
		Image:     f.Image,
		Raw:       f.Raw,
		Live:      f.Live,
		Video:     f.Video,
		Animated:  f.Animated,
		Audio:     f.Audio,
		Vector:    f.Vector,
		Document:  f.Document,
		Media:     f.Media,
		Panorama:  f.Panorama,
		Portrait:  f.Portrait,
		Landscape: f.Landscape,
		Square:    f.Square,
		Fisheye:   f.Fisheye,
		Scan:      f.Scan,
		Mp:        f.Mp,
		Color:     f.Color,
		Mono:      f.Mono,
		Chroma:    f.Chroma,
		Favorite:  f.Favorite,
		Taken:     f.Taken,
		Year:      f.Year,
		Month:     f.Month,
		Day:       f.Day,
		Before:    f.Before,
		After:     f.After,
		Country:   f.Country,
		State:     f.State,
		City:      f.City,
		Near:      f.Near,
		S2:        f.S2,
		Olc:       f.Olc,
		Lat:       f.Lat,
		Lng:       f.Lng,
		Dist:      f.Dist,
		Latlng:    f.Latlng,
		Camera:    f.Camera,
		Lens:      f.Lens,
		Iso:       f.Iso,
		Mm:        f.Mm,
		F:         f.F,
		Faces:     allowedFaces(f.Faces),
		Quality:   f.Quality,
		Public:    f.Public,
		Label:     f.Label,
		Keywords:  f.Keywords,
	}
}

// storedTypeTerms lists the shortcut terms that set a media type filter.
var storedTypeTerms = []string{"videos", "video", "audio", "sounds", "documents", "document", "vectors", "vector", "animated", "gifs", "gif", "live", "raws", "raw"}

// storedTerm reports whether the stored filter's loose words contain one of the given shortcut terms.
func storedTerm(query string, terms ...string) bool {
	found := txt.SearchTerms(query)

	for _, t := range terms {
		if found[t] {
			return true
		}
	}

	return false
}

// storedGroups reports which groups of related filters an album's stored filter sets.
type storedGroups struct {
	types, orientation, location, chroma, private bool
}

// storedPhotoGroups parses the album's stored filter and reports which filter groups it sets, including
// through shortcut terms among its loose words.
func storedPhotoGroups(filter string) (stored form.SearchPhotos, g storedGroups, err error) {
	if _, err = form.UnserializeFilter(&stored, filter); err != nil {
		return stored, g, err
	}

	g.types = stored.Type != "" || stored.Photo || stored.Image || stored.Raw || stored.Live || stored.Video || stored.Animated ||
		stored.Audio || stored.Vector || stored.Document || stored.Media || storedTerm(stored.Query, storedTypeTerms...)
	g.orientation = stored.Portrait || stored.Landscape || stored.Square
	g.location = stored.S2 != "" || stored.Olc != "" || stored.Lat != 0 || stored.Lng != 0 || stored.Near != "" || stored.Latlng != "" || stored.Dist != 0
	g.chroma = stored.Mono || stored.Chroma != 0 || storedTerm(stored.Query, "monochrome", "mono")
	g.private = stored.Private

	return stored, g, nil
}

// storedGeoGroups parses the album's stored filter for a geo search and reports which filter groups it
// sets, including through shortcut terms among its loose words.
func storedGeoGroups(filter string) (stored form.SearchPhotosGeo, g storedGroups, err error) {
	if _, err = form.UnserializeFilter(&stored, filter); err != nil {
		return stored, g, err
	}

	g.types = stored.Type != "" || stored.Photo || stored.Image || stored.Raw || stored.Live || stored.Video || stored.Animated ||
		stored.Audio || stored.Vector || stored.Document || stored.Media || storedTerm(stored.Query, storedTypeTerms...)
	g.orientation = stored.Portrait || stored.Landscape || stored.Square
	g.location = stored.S2 != "" || stored.Olc != "" || stored.Lat != 0 || stored.Lng != 0 || stored.Near != "" || stored.Latlng != "" || stored.Dist != 0
	g.chroma = stored.Mono || stored.Chroma != 0 || storedTerm(stored.Query, "monochrome", "mono")
	g.private = stored.Private

	return stored, g, nil
}

// clearStoredPhotoGroups clears the request filters of each group that the album's stored filter sets,
// including through its shortcut terms: media types, orientation, location, chroma, and visibility.
// A request filter then cannot take precedence over a related one.
func clearStoredPhotoGroups(frm *form.SearchPhotos, filter string) {
	_, g, err := storedPhotoGroups(filter)

	if err != nil {
		return
	}

	if g.types {
		frm.Type, frm.Photo, frm.Image, frm.Raw, frm.Live, frm.Video = "", false, false, false, false, false
		frm.Animated, frm.Audio, frm.Vector, frm.Document, frm.Media = false, false, false, false, false
	}

	if g.orientation {
		frm.Portrait, frm.Landscape, frm.Square = false, false, false
	}

	if g.location {
		frm.S2, frm.Olc, frm.Lat, frm.Lng, frm.Near, frm.Latlng, frm.Dist = "", "", 0, 0, "", "", 0
	}

	if g.chroma {
		frm.Mono, frm.Chroma = false, 0
	}

	if g.private {
		frm.Public = false
	}
}

// clearStoredGeoGroups clears the geo request filters of each group that the album's stored filter sets,
// including through its shortcut terms: media types, orientation, location, chroma, and visibility.
// A request filter then cannot take precedence over a related one.
func clearStoredGeoGroups(frm *form.SearchPhotosGeo, filter string) {
	_, g, err := storedGeoGroups(filter)

	if err != nil {
		return
	}

	if g.types {
		frm.Type, frm.Photo, frm.Image, frm.Raw, frm.Live, frm.Video = "", false, false, false, false, false
		frm.Animated, frm.Audio, frm.Vector, frm.Document, frm.Media = false, false, false, false, false
	}

	if g.orientation {
		frm.Portrait, frm.Landscape, frm.Square = false, false, false
	}

	if g.location {
		frm.S2, frm.Olc, frm.Lat, frm.Lng, frm.Near, frm.Latlng, frm.Dist = "", "", 0, 0, "", "", 0
	}

	if g.chroma {
		frm.Mono, frm.Chroma = false, 0
	}

	if g.private {
		frm.Public = false
	}
}

// applyUserPhotoTerms copies the filters that shortcut terms among the user's words set on u to frm,
// except where the album's stored filter sets the same filter or its group. u must be a copy of frm
// taken after the album's words were matched, since its fields are copied as they are.
func applyUserPhotoTerms(frm *form.SearchPhotos, u form.SearchPhotos, filter string) {
	stored, g, err := storedPhotoGroups(filter)

	if err != nil {
		return
	}

	if !g.types {
		frm.Video, frm.Audio, frm.Document, frm.Vector = u.Video, u.Audio, u.Document, u.Vector
		frm.Animated, frm.Live, frm.Raw = u.Animated, u.Live, u.Raw
	}

	if !g.chroma {
		frm.Mono = u.Mono
	}

	if stored.Faces == "" {
		frm.Faces = u.Faces
	}

	if stored.Favorite == "" {
		frm.Favorite = u.Favorite
	}

	if stored.Scan == "" {
		frm.Scan = u.Scan
	}

	if stored.Title == "" && stored.Caption == "" && stored.Description == "" {
		frm.Description = u.Description
	}

	frm.Stack, frm.Panorama, frm.Fisheye = u.Stack, u.Panorama, u.Fisheye
}

// applyUserGeoTerms copies the filters that shortcut terms among the user's words set on u to frm,
// except where the album's stored filter sets the same filter or its group. u must be a copy of frm
// taken after the album's words were matched, since its fields are copied as they are.
func applyUserGeoTerms(frm *form.SearchPhotosGeo, u form.SearchPhotosGeo, filter string) {
	stored, g, err := storedGeoGroups(filter)

	if err != nil {
		return
	}

	if !g.types {
		frm.Video, frm.Audio, frm.Document, frm.Vector = u.Video, u.Audio, u.Document, u.Vector
		frm.Animated, frm.Live, frm.Raw = u.Animated, u.Live, u.Raw
	}

	if !g.chroma {
		frm.Mono = u.Mono
	}

	if stored.Faces == "" {
		frm.Faces = u.Faces
	}

	if stored.Favorite == "" {
		frm.Favorite = u.Favorite
	}

	if stored.Scan == "" {
		frm.Scan = u.Scan
	}

	if stored.Title == "" && stored.Caption == "" && stored.Description == "" {
		frm.Description = u.Description
	}

	frm.Panorama, frm.Fisheye = u.Panorama, u.Fisheye
}
