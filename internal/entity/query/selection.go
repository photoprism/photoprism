package query

import (
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// ValidateSelection returns search.ErrInvalidId if an entry of the selection is not a UID of its field's kind, or a
// place ID is empty, and form.ErrTooManyItems if it holds more than form.MaxSelectionItems different entries. The
// files field takes file and folder UIDs.
func ValidateSelection(frm form.Selection) error {
	if frm.Items() > form.MaxSelectionItems {
		return form.ErrTooManyItems
	}

	for _, field := range []struct {
		uids     []string
		prefixes []byte
	}{
		{frm.Photos, []byte{entity.PhotoUID}},
		{frm.Files, []byte{entity.FileUID, entity.FolderUID}},
		{frm.Albums, []byte{entity.AlbumUID}},
		{frm.Labels, []byte{entity.LabelUID}},
		{frm.Subjects, []byte{entity.SubjectUID}},
	} {
		for _, uid := range field.uids {
			if !isUID(uid, field.prefixes) {
				return search.ErrInvalidId
			}
		}
	}

	for _, id := range frm.Places {
		if strings.TrimSpace(id) == "" {
			return search.ErrInvalidId
		}
	}

	return nil
}

// isUID reports whether s is a UID with one of the prefixes.
func isUID(s string, prefixes []byte) bool {
	for _, prefix := range prefixes {
		if rnd.IsUID(s, prefix) {
			return true
		}
	}

	return false
}
