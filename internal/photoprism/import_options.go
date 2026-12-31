package photoprism

import (
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
)

// ImportOptions represents file import options.
type ImportOptions struct {
	UID                    string
	Action                 string
	Albums                 []string
	Path                   string
	Move                   bool
	NonBlocking            bool
	DestFolder             string
	RemoveHiddenFiles      bool
	RemoveInvalidFiles     bool
	RemoveExistingFiles    bool
	RemoveEmptyDirectories bool
	Imported               *ImportedItems // Set by RunRecorded.
	Actor                  activity.Actor // Set by RunRecorded.
}

// SetUser sets the user who performs the import operation.
func (o *ImportOptions) SetUser(user *entity.User) *ImportOptions {
	if o != nil && user != nil {
		o.UID = user.GetUID()
	}

	return o
}

// ImportOptionsCopy returns import options for copying files to originals (read-only).
func ImportOptionsCopy(importPath, destFolder string) ImportOptions {
	result := ImportOptions{
		UID:                    entity.Admin.GetUID(),
		Action:                 ActionImport,
		Path:                   importPath,
		Move:                   false,
		NonBlocking:            false,
		DestFolder:             destFolder,
		RemoveHiddenFiles:      false,
		RemoveInvalidFiles:     false,
		RemoveExistingFiles:    false,
		RemoveEmptyDirectories: false,
	}

	return result
}

// ImportOptionsMove returns import options for moving files to originals (modifies import directory).
func ImportOptionsMove(importPath, destFolder string) ImportOptions {
	result := ImportOptions{
		UID:                    entity.Admin.GetUID(),
		Action:                 ActionImport,
		Path:                   importPath,
		Move:                   true,
		NonBlocking:            false,
		DestFolder:             destFolder,
		RemoveHiddenFiles:      true,
		RemoveInvalidFiles:     false,
		RemoveExistingFiles:    true,
		RemoveEmptyDirectories: true,
	}

	return result
}

// ImportOptionsUpload returns options for importing user uploads.
func ImportOptionsUpload(uploadPath, destFolder string) ImportOptions {
	result := ImportOptions{
		UID:                    entity.Admin.GetUID(),
		Action:                 ActionUpload,
		Path:                   uploadPath,
		Move:                   true,
		NonBlocking:            true,
		DestFolder:             destFolder,
		RemoveHiddenFiles:      true,
		RemoveInvalidFiles:     true,
		RemoveExistingFiles:    true,
		RemoveEmptyDirectories: true,
	}

	return result
}
