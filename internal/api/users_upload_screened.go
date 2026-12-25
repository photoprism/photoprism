package api

import (
	"fmt"
	iofs "io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"
	gc "github.com/patrickmn/go-cache"

	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// uploadFileState identifies the content of a staged file by its size and modification time.
type uploadFileState struct {
	size    int64
	modTime time.Time
}

// equal reports whether both states belong to the same content. The file itself is not compared, since some network
// file systems do not keep its number.
func (s uploadFileState) equal(other uploadFileState) bool {
	return s.size == other.size && s.modTime.Equal(other.modTime)
}

// screenedFiles maps the names of staged files, relative to the batch folder, to their state when screening began.
type screenedFiles map[string]uploadFileState

// screenedUploads holds the screened files of each batch folder in memory. A file without a record is screened when
// the batch is processed, so a lost or expired record costs time only.
var screenedUploads = struct {
	sync.Mutex
	batches *gc.Cache
}{batches: gc.New(24*time.Hour, time.Hour)}

// stagedFileState returns the current state of a staged file, and false if it is not a regular file.
func stagedFileState(fileName string) (state uploadFileState, ok bool) {
	info, err := os.Lstat(fileName)

	if err != nil || !info.Mode().IsRegular() {
		return state, false
	}

	return uploadFileState{size: info.Size(), modTime: info.ModTime()}, true
}

// recordScreenedUploads adds screened files to the record of the batch folder.
func recordScreenedUploads(dir string, files screenedFiles) {
	if len(files) == 0 {
		return
	}

	screenedUploads.Lock()
	defer screenedUploads.Unlock()

	recorded := screenedFiles{}

	if cached, found := screenedUploads.batches.Get(dir); found {
		recorded = cached.(screenedFiles)
	}

	maps.Copy(recorded, files)
	screenedUploads.batches.SetDefault(dir, recorded)
}

// findScreenedUploads returns a copy of the record of the batch folder.
func findScreenedUploads(dir string) screenedFiles {
	screenedUploads.Lock()
	defer screenedUploads.Unlock()

	if cached, found := screenedUploads.batches.Get(dir); found {
		return maps.Clone(cached.(screenedFiles))
	}

	return screenedFiles{}
}

// forgetScreenedUploads removes the record of the batch folder.
func forgetScreenedUploads(dir string) {
	screenedUploads.Lock()
	defer screenedUploads.Unlock()

	screenedUploads.batches.Delete(dir)
}

// unscreenedUploads returns the staged files in the batch folder that have not been screened in their current state,
// and limits the record to the files that have. No upload request of the batch may run meanwhile.
func unscreenedUploads(dir string) (files []string, err error) {
	recorded, current := findScreenedUploads(dir), screenedFiles{}

	err = filepath.WalkDir(dir, func(fileName string, entry iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		} else if !entry.Type().IsRegular() {
			return nil
		}

		name := fs.RelName(fileName, dir)

		if state, ok := stagedFileState(fileName); ok && recorded[name].equal(state) {
			current[name] = state
		} else {
			files = append(files, fileName)
		}

		return nil
	})

	if err == nil && len(current) < len(recorded) {
		forgetScreenedUploads(dir)
		recordScreenedUploads(dir, current)
	}

	return files, err
}

// screenUpload returns the screening decision for a staged file, and adds a file that is not refused to the screened
// files. Its state is read first, so a file that is replaced meanwhile counts as unscreened.
func screenUpload(dir, fileName string, screened screenedFiles) (decision nsfw.Status) {
	state, ok := stagedFileState(fileName)

	if decision = nsfwUploadStatus(fileName); ok && !rejectNSFWUpload(decision) {
		screened[fs.RelName(fileName, dir)] = state
	}

	return decision
}

// checkStagedUpload applies the checks of an upload request to a staged file, which is deleted if it fails them.
func checkStagedUpload(conf *config.Config, fileName string) error {
	baseName := filepath.Base(fileName)
	fileType := fs.FileType(baseName)

	if fileType == fs.TypeUnknown || fs.ArchiveExt(baseName) != "" || conf.UploadAllow().Excludes(fileType.DefaultExt()) {
		logWarn("upload", os.Remove(fileName))
		return fmt.Errorf("rejected %s because its extension is not allowed", clean.Log(baseName))
	}

	_, err := UploadCheckFile(fileName, conf.DisableRaw(), conf.ResolutionLimit(), -1)

	return err
}

// screenStagedUploads checks and screens the staged files that have no record before they are imported, and reports
// whether the batch must be refused. Unsafe files are deleted; the others are recorded, so that another request
// imports them.
func screenStagedUploads(c *gin.Context, s *entity.Session, conf *config.Config, dir string) (refused bool, err error) {
	files, err := unscreenedUploads(dir)

	if err != nil || len(files) == 0 {
		return false, err
	}

	log.Infof("upload: screening %s of upload %s", english.Plural(len(files), "staged file", "staged files"), clean.Log(filepath.Base(dir)))

	var unsafe []string
	undecided := false

	defer func() {
		removeScreenedUploads(unsafe)

		if undecided {
			auditUndecidedUpload(c, s)
		}
	}()

	// Each file is recorded at once, so that a repeated request does not screen it again.
	for _, fileName := range files {
		if checkErr := checkStagedUpload(conf, fileName); checkErr != nil {
			log.Errorf("upload: %s", clean.Error(checkErr))

			// A file that could not be deleted must not be imported.
			if _, statErr := os.Lstat(fileName); !os.IsNotExist(statErr) {
				return false, fmt.Errorf("could not remove %s", clean.Log(filepath.Base(fileName)))
			}

			continue
		}

		screened := screenedFiles{}

		switch decision := screenUpload(dir, fileName, screened); {
		case rejectNSFWUpload(decision):
			unsafe = append(unsafe, fileName)
		case decision == nsfw.StatusUnavailable:
			undecided = true
		}

		recordScreenedUploads(dir, screened)
	}

	return len(unsafe) > 0, nil
}

// auditUndecidedUpload records that files of an upload were admitted without a screening decision.
func auditUndecidedUpload(c *gin.Context, s *entity.Session) {
	event.AuditWarn([]string{ClientIP(c), "session %s", "upload files", "admitted without a screening decision"}, s.RefID)
}
