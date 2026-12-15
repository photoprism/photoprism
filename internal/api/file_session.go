package api

import (
	"errors"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/pkg/clean"
)

// findSessionFile returns the file with the UID if the session may see its picture, and otherwise answers 404, so a
// malformed UID, a missing file and a file outside the session's scope get the same answer and are logged at debug.
func findSessionFile(c *gin.Context, s *entity.Session, fileUid, prefix, action string) (*entity.File, bool) {
	if fileUid == "" {
		log.Debugf("%s: invalid file uid (%s)", prefix, action)
		AbortEntityNotFound(c)
		return nil, false
	}

	file, err := query.FileByUID(fileUid)

	if errors.Is(err, gorm.ErrRecordNotFound) {
		log.Debugf("%s: %s (%s)", prefix, clean.Error(err), action)
		AbortEntityNotFound(c)
		return nil, false
	} else if err != nil {
		log.Errorf("%s: %s (%s)", prefix, clean.Error(err), action)
		AbortEntityNotFound(c)
		return nil, false
	}

	// Full-access sessions see every picture and skip the check.
	if search.PhotoSessionSeesEverything(s) {
		return file, true
	}

	if visible, vErr := search.PhotoVisibleToSession(file.PhotoUID, s); vErr != nil {
		log.Errorf("%s: %s (%s)", prefix, clean.Error(vErr), action)
		AbortEntityNotFound(c)
		return nil, false
	} else if !visible {
		log.Debugf("%s: file %s not visible (%s)", prefix, clean.Log(fileUid), action)
		AbortEntityNotFound(c)
		return nil, false
	}

	return file, true
}

// findPhotoFile returns the file with the UID like findSessionFile if it belongs to the photo with the UID, and
// otherwise answers 404 like for a missing file.
func findPhotoFile(c *gin.Context, s *entity.Session, photoUid, fileUid, prefix, action string) (*entity.File, bool) {
	file, ok := findSessionFile(c, s, fileUid, prefix, action)

	if !ok {
		return nil, false
	} else if photoUid == "" || file.PhotoUID != photoUid {
		log.Debugf("%s: file %s does not belong to photo %s (%s)", prefix, clean.Log(fileUid), clean.Log(photoUid), action)
		AbortEntityNotFound(c)
		return nil, false
	}

	return file, true
}
