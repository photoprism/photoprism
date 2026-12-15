package photoprism

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// DeletePhoto removes a photo from the index and optionally all related media files. Without originals, it
// removes no file at all while one of the photo's originals still exists.
func DeletePhoto(p *entity.Photo, mediaFiles bool, originals bool) (numFiles int, err error) {
	if p == nil {
		return 0, errors.New("photo is nil")
	} else if p.ID < 1 || p.PhotoUID == "" {
		return 0, fmt.Errorf("invalid photo id %d / uid %s", p.ID, clean.Log(p.PhotoUID))
	}

	// The files of a photo whose original is back, e.g. its YAML backup with metadata edits, are kept.
	if !originals && originalExists(p.AllFiles()) {
		log.Infof("photo: kept the files of %s, as an original exists", clean.Log(p.PhotoUID))
		_, err = p.DeletePermanently()
		return 0, err
	}

	// A photo without a usable name has no sidecar backup.
	yamlFileName, yamlRelName, err := p.YamlFileName(Config().OriginalsPath(), Config().SidecarPath())

	if errors.Is(err, entity.ErrPhotoYamlName) {
		log.Debugf("photo: %s has no sidecar backup (%s)", clean.Log(p.PhotoUID), err)
	} else if err != nil {
		log.Warnf("photo: %s (delete %s)", err, clean.Log(yamlRelName))
	}

	// Permanently remove photo from index.
	files, err := p.DeletePermanently()

	if err != nil {
		return 0, err
	}

	if mediaFiles {
		numFiles = DeleteFiles(files, originals)
	}

	// Remove sidecar backup.
	if yamlFileName == "" || !removableFile(yamlFileName) {
		return numFiles, nil
	} else if err := os.Remove(yamlFileName); err != nil {
		log.Warnf("photo: failed to delete sidecar file %s", clean.Log(yamlRelName))
	} else {
		numFiles++
		log.Infof("photo: deleted sidecar file %s", clean.Log(yamlRelName))
	}

	return numFiles, nil
}

// DeleteFiles permanently deletes media and related sidecar files: regular files and symbolic links, which are
// removed without following them, the files of sidecar rows only inside a sidecar folder that holds no library
// folder, and the ExifTool cache only if no other file row that is not deleted has its hash.
func DeleteFiles(files entity.Files, originals bool) (numFiles int) {
	for _, file := range files {
		// Skip rows without a name, which would otherwise name a library folder.
		if file.FileName == "" {
			continue
		}

		fileName := FileName(file.FileRoot, file.FileName)

		// Open media file.
		f, err := NewMediaFile(fileName)

		// A missing original keeps its indexed name, so that its sidecar files are found.
		if err != nil {
			log.Tracef("files: %s", err)

			if f == nil || f.FileName() == "" {
				f, _ = NewMediaFileSkipResolve(fileName, fileName)
			}
		}

		// Sidecar rows are judged by their own root, as a sidecar folder may lie in a storage folder inside originals.
		sidecarRow := file.FileRoot == entity.RootSidecar
		keepOriginal := !originals && f.Root() == entity.RootOriginals && !sidecarRow

		// Remove original JSON sidecar file, if any.
		if jsonFile := f.FileName() + ".json"; keepOriginal || !removableFile(jsonFile) || sidecarRow && !inSidecarFolder(jsonFile) {
			// Do nothing.
		} else if err = os.Remove(jsonFile); err != nil {
			log.Warnf("files: failed to delete sidecar %s", clean.Log(filepath.Base(jsonFile)))
		} else {
			numFiles++
			log.Infof("files: deleted sidecar %s", clean.Log(filepath.Base(jsonFile)))
		}

		// Remove Exiftool JSON file in cache folder, unless another file has the same hash.
		if exifJson, _ := ExifToolCacheName(file.FileHash); exifJson == "" || !removableFile(exifJson) || query.FileHashInUse(file.FileHash) {
			// Do nothing.
		} else if err = os.Remove(exifJson); err != nil {
			log.Warnf("files: failed to delete cached metadata of %s", clean.Log(file.FileName))
		} else {
			numFiles++
			log.Infof("files: deleted cached metadata of %s", clean.Log(file.FileName))
		}

		// Remove any other files in the sidecar folder.
		if n, _ := f.RemoveSidecarFiles(); n > 0 {
			numFiles += n
		}

		// Continue if the media file does not exist or should be preserved.
		if !removableFile(fileName) || sidecarRow && !inSidecarFolder(fileName) {
			continue
		}

		// Remove the original media file, if it exists and is allowed.
		if relName := f.RootRelName(); relName == "" {
			log.Warnf("files: relative filename of %s must not be empty - bug?", clean.Log(fileName))
			continue
		} else if keepOriginal {
			log.Debugf("files: skipped deleting %s", clean.Log(relName))
			continue
		} else if err = f.Remove(); err != nil {
			log.Errorf("files: failed to delete %s", clean.Log(relName))
		} else {
			numFiles++
			log.Infof("files: deleted %s", clean.Log(relName))
		}
	}

	return numFiles
}

// originalExists reports whether one of the originals of a photo exists on disk, counting a link whose target
// is missing, e.g. on a drive that is not mounted, and rows of the originals without a root.
func originalExists(files entity.Files) bool {
	for _, file := range files {
		if file.FileRoot != entity.RootOriginals && file.FileRoot != "" || file.FileName == "" {
			continue
		} else if _, err := os.Lstat(FileName(entity.RootOriginals, file.FileName)); err == nil {
			return true
		}
	}

	return false
}

// removableFile reports whether a deletion may remove fileName: a regular file or a symbolic link, which is
// removed itself without following it, but never a folder or another kind of file.
func removableFile(fileName string) bool {
	info, err := os.Lstat(fileName)
	return err == nil && (info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0)
}

// inSidecarFolder reports whether fileName is inside a sidecar folder that holds neither the originals nor the
// import folder, where the files of sidecar rows may be removed.
func inSidecarFolder(fileName string) bool {
	sidecarPath := Config().SidecarPath()

	if !sidecarSearchable(sidecarPath, Config().OriginalsPath(), Config().ImportPath()) {
		return false
	}

	_, inside := fs.RelInside(fileName, sidecarPath)

	return inside && fileName != filepath.Clean(sidecarPath)
}
