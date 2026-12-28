package form

import "github.com/photoprism/photoprism/internal/form/changes"

// LinkFields tells how the fields of Link are compared to record changes to share links.
var LinkFields = changes.FieldMap{
	"Slug":       {},
	"Token":      {Secret: true},
	"Expires":    {},
	"MaxViews":   {},
	"CanComment": {Ignore: "not applied"},
	"CanEdit":    {Ignore: "not applied"},
}
