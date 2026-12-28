package form

import "github.com/photoprism/photoprism/internal/form/changes"

// UserFields tells how the fields of User are compared to record account changes.
var UserFields = changes.FieldMap{
	"Name":         {},
	"AuthProvider": {},
	"AuthMethod":   {},
	"AuthIssuer":   {},
	"AuthID":       {},
	"Email":        {},
	"DisplayName":  {},
	"Role":         {},
	"Scope":        {},
	"SuperAdmin":   {},
	"CanLogin":     {},
	"WebDAV":       {},
	"MCP":          {},
	"Attr":         {},
	"BasePath":     {},
	"UploadPath":   {},
	"Password":     {Ignore: "not stored with the account, a change is recorded as password"},
	"DeletedAt":    {Ignore: "recorded as delete or restore"},
	"Details":      {Secret: true}, // Contact details and the date of birth are private.
}
