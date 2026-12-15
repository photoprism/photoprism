package api

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// PhotoUnstack removes a file from an existing photo stack.
//
//	@Summary	removes a file from an existing photo stack
//	@Id			PhotoUnstack
//	@Tags		Photos, Stacks
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	entity.Photo
//	@Failure	400,401,403,404,409,429,500	{object}	i18n.Response
//	@Param		uid							path		string	true	"photo uid"
//	@Param		fileuid						path		string	true	"file uid"
//	@Router		/api/v1/photos/{uid}/files/{fileuid}/unstack [post]
func PhotoUnstack(router *gin.RouterGroup) {
	router.POST("/photos/:uid/files/:file_uid/unstack", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		conf := get.Config()
		fileUid := clean.UID(c.Param("file_uid"))
		if fileUid == "" {
			log.Debugf("photo: invalid file uid (unstack)")
			AbortEntityNotFound(c)
			return
		}

		file, err := query.FileByUID(fileUid)

		if errors.Is(err, gorm.ErrRecordNotFound) {
			log.Debugf("photo: %s (unstack)", clean.Error(err))
			AbortEntityNotFound(c)
			return
		} else if err != nil {
			log.Errorf("photo: %s (unstack)", clean.Error(err))
			AbortEntityNotFound(c)
			return
		}

		// Limit the edit to the file's own photo within the session scope; a file the session may not see
		// is answered like a missing one.
		if !search.PhotoSessionSeesEverything(s) {
			if visible, vErr := search.PhotoVisibleToSession(file.PhotoUID, s); vErr != nil {
				log.Errorf("photo: %s (unstack)", clean.Error(vErr))
				AbortEntityNotFound(c)
				return
			} else if !visible {
				log.Debugf("photo: file %s not visible (unstack)", clean.Log(fileUid))
				AbortEntityNotFound(c)
				return
			}
		}

		// Originals of a multi-file capture stay with the files stacked under their name.
		keepStacked := file.KeepStacked()

		if !keepStacked && file.StackGroup() != "" {
			photoFiles, filesErr := query.OriginalsByPhotoID(file.PhotoID)

			if filesErr != nil {
				log.Errorf("photo: %s (unstack)", filesErr)
				AbortUnexpectedError(c)
				return
			}

			keepStacked = file.KeepStackedWith(photoFiles)
		}

		switch {
		case file.FilePrimary:
			log.Errorf("photo: cannot unstack primary file")
			AbortBadRequest(c)
			return
		case file.FileSidecar:
			log.Errorf("photo: cannot unstack sidecar files")
			AbortBadRequest(c)
			return
		case file.FileRoot != entity.RootOriginals:
			log.Errorf("photo: only originals can be unstacked")
			AbortBadRequest(c)
			return
		case keepStacked:
			log.Errorf("photo: cannot unstack files of a multi-file capture")
			AbortBadRequest(c)
			return
		}

		fileName := photoprism.FileName(file.FileRoot, file.FileName)
		baseName := filepath.Base(fileName)

		unstackFile, err := photoprism.NewMediaFile(fileName)

		if err != nil {
			log.Errorf("photo: %s (unstack %s)", err, clean.Log(baseName))
			AbortEntityNotFound(c)
			return
		} else if file.Photo == nil {
			log.Errorf("photo: cannot find photo for file uid %s (unstack)", fileUid)
			AbortEntityNotFound(c)
			return
		}

		stackPhoto := *file.Photo
		createdBy := stackPhoto.CreatedBy
		stackPrimary, err := stackPhoto.PrimaryFile()

		if err != nil {
			log.Errorf("photo: cannot find primary file for %s (unstack)", clean.Log(baseName))
			AbortUnexpectedError(c)
			return
		}

		// Indexing must not run during a face migration, so nothing is changed while one holds the lock.
		if faceMigrationRunning(c) {
			return
		}

		// Flag original photo as unstacked / not stackable.
		stackPhoto.SetStack(entity.IsUnstacked)

		related, err := unstackFile.RelatedFiles(false)

		switch {
		case err != nil:
			log.Errorf("photo: %s (unstack %s)", err, clean.Log(baseName))
			AbortEntityNotFound(c)
			return
		case related.Len() == 0:
			log.Errorf("photo: found no files for %s (unstack)", clean.Log(baseName))
			AbortEntityNotFound(c)
			return
		case related.Main == nil:
			log.Errorf("photo: found no main media file for %s (unstack)", clean.Log(baseName))
			AbortEntityNotFound(c)
			return
		}

		var files photoprism.MediaFiles
		unstackSingle := false

		if unstackFile.StackPrefix(false) == stackPhoto.PhotoName {
			if conf.ReadOnly() {
				log.Errorf("photo: cannot rename files in read only mode (unstack %s)", clean.Log(baseName))
				AbortFeatureDisabled(c)
				return
			}

			destName := fmt.Sprintf("%s.%s%s", unstackFile.AbsPrefix(false), unstackFile.Checksum(), unstackFile.Extension())

			// The destination name includes the file checksum, so a file that force replaces has the same checksum.
			if moveErr := unstackFile.Move(destName, true); moveErr != nil {
				log.Error(moveErr)
				log.Errorf("photo: cannot rename %s to %s (unstack)", clean.Log(unstackFile.BaseName()), clean.Log(filepath.Base(destName)))
				AbortUnexpectedError(c)
				return
			}

			files = append(files, unstackFile)
			unstackSingle = true
		} else {
			// Lens and proxy originals, and files stacked under their names, stay with the capture.
			stackName := unstackFile.StackPrefix(false)

			for _, f := range related.Files {
				switch prefix := f.StackPrefix(false); {
				case f.FileName() == unstackFile.FileName():
					files = append(files, f)
				case fs.StackGroup(f.FileName()) != "":
				case prefix == stackName || prefix == f.BasePrefix(false):
					files = append(files, f)
				}
			}
		}

		// Create new photo, also flagged as unstacked / not stackable.
		newPhoto := entity.NewUserPhoto(false, createdBy)
		newPhoto.PhotoPath = unstackFile.RootRelPath()
		newPhoto.PhotoName = unstackFile.BasePrefix(false)

		// The photo row is created even if its details could not be saved; indexing the files saves them again.
		if createErr := newPhoto.Create(); createErr != nil && !errors.Is(createErr, entity.ErrDetailsNotSaved) {
			log.Errorf("photo: %s (unstack %s)", createErr.Error(), clean.Log(baseName))
			AbortSaveFailed(c)
			return
		}

		for _, r := range files {
			relName := r.RootRelName()
			relRoot := r.Root()

			if unstackSingle {
				relName = file.FileName
				relRoot = file.FileRoot
			}

			if updateErr := entity.UnscopedDb().Exec(`UPDATE files 
				SET photo_id = ?, photo_uid = ?, file_name = ?, file_missing = FALSE
				WHERE file_name = ? AND file_root = ?`,
				newPhoto.ID, newPhoto.PhotoUID, r.RootRelName(),
				relName, relRoot).Error; updateErr != nil {
				// Handle error...
				log.Errorf("photo: %s (unstack %s)", updateErr.Error(), clean.Log(r.BaseName()))

				// Remove new photo from index.
				if _, deleteErr := newPhoto.Delete(true); deleteErr != nil {
					log.Errorf("photo: %s (unstack %s)", deleteErr.Error(), clean.Log(r.BaseName()))
				}

				// Revert file rename.
				if unstackSingle {
					// Force restores the original name, which the file held before it was renamed.
					if moveErr := r.Move(photoprism.FileName(relRoot, relName), true); moveErr != nil {
						log.Error(moveErr)
						log.Errorf("photo: file name could not be reverted (unstack %s)", clean.Log(r.BaseName()))
					}
				}

				AbortSaveFailed(c)
				return
			}
		}

		ind := get.Index()

		// Index unstacked files.
		if res := ind.FileName(unstackFile.FileName(), photoprism.IndexOptionsSingle(conf)); res.Failed() {
			log.Errorf("photo: %s (unstack %s)", res.Err, clean.Log(baseName))
			AbortSaveFailed(c)
			return
		}

		// Reset type for existing photo stack to image.
		if updateErr := stackPhoto.Update("PhotoType", entity.MediaImage); updateErr != nil {
			log.Errorf("photo: %s (unstack %s)", updateErr, clean.Log(baseName))
			AbortUnexpectedError(c)
			return
		}

		// Re-index existing photo stack.
		if res := ind.FileName(photoprism.FileName(stackPrimary.FileRoot, stackPrimary.FileName), photoprism.IndexOptionsSingle(conf)); res.Failed() {
			log.Errorf("photo: %s (unstack %s)", res.Err, clean.Log(baseName))
			AbortSaveFailed(c)
			return
		}

		// Notify clients by publishing events.
		PublishPhotoEvent(StatusCreated, newPhoto.PhotoUID)
		PublishPhotoEvent(StatusUpdated, stackPhoto.PhotoUID)

		event.SuccessMsg(i18n.MsgFileUnstacked)

		p, err := query.PhotoPreloadByUID(stackPhoto.PhotoUID)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		p.RedactForSession(s)
		c.JSON(http.StatusOK, p)
	})
}
