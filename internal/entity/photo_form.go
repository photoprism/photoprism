package entity

import (
	"github.com/photoprism/photoprism/internal/form"
)

// Form returns the photo as form values, without the details, which have a form of their own. It copies the fields
// directly, as reflection is too slow for many pictures.
func (m *Photo) Form() form.Photo {
	if m == nil {
		return form.Photo{}
	}

	return form.Photo{
		PhotoType:        m.PhotoType,
		TypeSrc:          m.TypeSrc,
		TakenAt:          m.TakenAt,
		TakenAtLocal:     m.TakenAtLocal,
		TakenSrc:         m.TakenSrc,
		TimeZone:         m.TimeZone,
		PhotoYear:        m.PhotoYear,
		PhotoMonth:       m.PhotoMonth,
		PhotoDay:         m.PhotoDay,
		PhotoTitle:       m.PhotoTitle,
		TitleSrc:         m.TitleSrc,
		PhotoCaption:     m.PhotoCaption,
		CaptionSrc:       m.CaptionSrc,
		PhotoDescription: m.PhotoDescription,
		DescriptionSrc:   m.DescriptionSrc,
		PhotoStack:       m.PhotoStack,
		PhotoFavorite:    m.PhotoFavorite,
		PhotoPrivate:     m.PhotoPrivate,
		PhotoScan:        m.PhotoScan,
		PhotoPanorama:    m.PhotoPanorama,
		PhotoAltitude:    m.PhotoAltitude,
		PhotoLat:         m.PhotoLat,
		PhotoLng:         m.PhotoLng,
		PhotoIso:         m.PhotoIso,
		PhotoFocalLength: m.PhotoFocalLength,
		PhotoFNumber:     m.PhotoFNumber,
		PhotoExposure:    m.PhotoExposure,
		PhotoCountry:     m.PhotoCountry,
		CellID:           m.CellID,
		CellAccuracy:     m.CellAccuracy,
		PlaceID:          m.PlaceID,
		PlaceSrc:         m.PlaceSrc,
		CameraID:         m.CameraID,
		CameraSrc:        m.CameraSrc,
		LensID:           m.LensID,
		OriginalName:     m.OriginalName,
	}
}
