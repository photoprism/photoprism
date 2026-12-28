package form

import "github.com/photoprism/photoprism/internal/form/changes"

// ServiceFields tells how the fields of Service are compared to record which of them have changed. The values are never
// recorded, since a URL can contain credentials.
var ServiceFields = changes.FieldMap{
	"AccName":       {Secret: true},
	"AccOwner":      {Secret: true},
	"AccURL":        {Secret: true},
	"AccType":       {Secret: true},
	"AccKey":        {Secret: true},
	"AccUser":       {Secret: true},
	"AccPass":       {Secret: true},
	"AccTimeout":    {Secret: true},
	"AccError":      {Ignore: "set by the synchronization"},
	"AccShare":      {Secret: true},
	"AccSync":       {Secret: true},
	"RetryLimit":    {Secret: true},
	"SharePath":     {Secret: true},
	"ShareSize":     {Secret: true},
	"ShareExpires":  {Secret: true},
	"SyncPath":      {Secret: true},
	"SyncInterval":  {Secret: true},
	"SyncUpload":    {Secret: true},
	"SyncDownload":  {Secret: true},
	"SyncFilenames": {Secret: true},
	"SyncRaw":       {Secret: true},
	"SyncYaml":      {Secret: true},
}
