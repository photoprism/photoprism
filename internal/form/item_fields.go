package form

import "github.com/photoprism/photoprism/internal/form/changes"

// AlbumFields tells how the fields of Album are compared to record changes.
var AlbumFields = changes.FieldMap{
	"Title":       {},
	"Location":    {},
	"Category":    {},
	"Caption":     {},
	"Description": {},
	"Notes":       {},
	"Filter":      {},
	"Order":       {},
	"Template":    {},
	"Country":     {},
	"Favorite":    {},
	"Private":     {},
	"Thumb":       {Src: "ThumbSrc"},
	"ThumbSrc":    {Ignore: "recorded with the value"},
}

// LabelFields tells how the fields of Label are compared to record changes.
var LabelFields = changes.FieldMap{
	"Name":        {},
	"Priority":    {},
	"Favorite":    {},
	"Description": {},
	"Notes":       {},
	"Thumb":       {Src: "ThumbSrc"},
	"ThumbSrc":    {Ignore: "recorded with the value"},
	"Uncertainty": {Ignore: "belongs to a picture"},
}

// SubjectFields tells how the fields of Subject are compared to record changes.
var SubjectFields = changes.FieldMap{
	"Name":     {},
	"Alias":    {},
	"Birthday": {},
	"About":    {},
	"Bio":      {},
	"Notes":    {},
	"Favorite": {},
	"Hidden":   {},
	"Private":  {},
	"Excluded": {},
	"Verified": {},
	"Thumb":    {Src: "ThumbSrc"},
	"ThumbSrc": {Ignore: "recorded with the value"},
}

// FaceFields tells how the fields of Face are compared to record changes.
var FaceFields = changes.FieldMap{"Hidden": {}, "SubjUID": {}}

// CameraFields tells how the fields of Camera are compared to record changes.
var CameraFields = changes.FieldMap{"Make": {}, "Model": {}}

// LensFields tells how the fields of Lens are compared to record changes.
var LensFields = changes.FieldMap{"Make": {}, "Model": {}}
