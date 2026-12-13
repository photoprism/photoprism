package photoprism

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/list"
)

// RelatedFiles returns files which are related to this file.
func (m *MediaFile) RelatedFiles(stripSequence bool) (result RelatedFiles, err error) {
	return m.relatedFiles(stripSequence, nil)
}

// relatedFiles works like RelatedFiles, but leaves out the files for which skip returns true if it is not nil.
func (m *MediaFile) relatedFiles(stripSequence bool, skip func(fileName string) bool) (result RelatedFiles, err error) {
	// Related file path prefix without ignored file name extensions and suffixes.
	filePathPrefix := m.AbsPrefix(stripSequence)

	// Storage folder path prefixes.
	sidecarPrefix := Config().SidecarPath() + "/"
	originalsPrefix := Config().OriginalsPath() + "/"

	// Replace sidecar with originals path in search prefix.
	if len(sidecarPrefix) > 1 && sidecarPrefix != originalsPrefix && strings.HasPrefix(filePathPrefix, sidecarPrefix) {
		filePathPrefix = strings.Replace(filePathPrefix, sidecarPrefix, originalsPrefix, 1)
		log.Debugf("media: replaced sidecar with originals path in related file matching pattern")
	}

	// globPattern specifies the escaped naming pattern to find related files.
	var globPattern string

	// Strip common name sequences like "copy 2" or "(3)"?
	if stripSequence {
		globPattern = regexp.QuoteMeta(filePathPrefix) + "*"
	} else {
		globPattern = regexp.QuoteMeta(filePathPrefix+".") + "*"
	}

	// Find files that match the pattern.
	matches, err := filepath.Glob(globPattern)

	if err != nil {
		return result, err
	}

	// Find additional sidecar files with naming schemes not matching the glob pattern,
	// see https://github.com/photoprism/photoprism/issues/2983 for further information.
	if files, _ := m.RelatedSidecarFiles(stripSequence); len(files) > 0 {
		matches = list.Join(matches, files)
	}

	// Insta360 cameras may store one capture as two full-resolution lens videos plus an optional
	// low-resolution proxy whose filename has a different prefix. Include the complete capture and
	// all of its sidecars so the indexer creates one photo instead of three unrelated records.
	var captureMain string
	if capture := FindInsta360Capture(m); capture != nil && capture.ValidPair() {
		captureMain = capture.Left.FileName()

		for _, captureFile := range capture.Files() {
			capturePattern := regexp.QuoteMeta(captureFile.AbsPrefix(false)+".") + "*"
			if captureMatches, captureErr := filepath.Glob(capturePattern); captureErr == nil {
				matches = list.Join(matches, captureMatches)
			}

			// Existing previews of each member are reindexed with the capture, e.g. on a forced rescan.
			if jpegName := fs.ImageJpeg.FindGenerated(captureFile.FileName(), []string{sidecarPathFor(captureFile), fs.PPHiddenPathname}, Config().OriginalsPath(), false, nil); jpegName != "" {
				matches = list.Join(matches, []string{jpegName})
			}
		}
	}

	// Cameras that store both lenses in one file write an LRV proxy with a different name, which is
	// grouped with the left lens in originals, so the left lens is the main file.
	inOriginals := m.Root() == entity.RootOriginals

	if partner := insta360ProxyPartner(m); partner != "" && inOriginals {
		left, proxy := m.FileName(), partner
		if m.HasFileType(fs.VideoLrv) {
			left, proxy = partner, m.FileName()
		}

		for _, fileName := range []string{left, proxy} {
			if partnerMatches, partnerErr := filepath.Glob(regexp.QuoteMeta(strings.TrimSuffix(fileName, filepath.Ext(fileName))+".") + "*"); partnerErr == nil {
				matches = list.Join(matches, partnerMatches)
			}
		}

		if captureMain == "" {
			captureMain = left
		}
	}

	isHeic := false

	processedMatches := make(map[string]bool, len(matches))

	// Process files that matched the pattern.
	for _, fileName := range matches {
		if processedMatches[fileName] {
			continue
		}

		processedMatches[fileName] = true

		if skip != nil && skip(fileName) {
			continue
		}

		// The pattern also matches folders whose names start with the prefix.
		if !fs.FileExists(fileName) {
			continue
		}

		f, fileErr := NewMediaFile(fileName)

		if fileErr != nil || !relatedFileAllowed(f, inOriginals) {
			continue
		}

		// Set main file. A file whose content does not match its extension is replaced as main file
		// by an image that can be shown.
		setMain := func() {
			// A file that fails the type check only becomes the main file if there is no other.
			if result.Main != nil && f.CheckType() != nil {
				return
			}

			result.Main = f
		}

		switch {
		case result.Main == nil && f.IsPreviewImage():
			result.Main = f
		case f.IsPreviewImage() && result.Main.CheckType() != nil:
			result.Main = f
		case f.IsRaw():
			// A secondary RAW accompanies another RAW of the same name and never displaces it:
			// an Olympus High Res Shot writes the composite .orf and one plain frame .ori.
			if result.Main == nil || !result.Main.IsRaw() || !fs.IsSecondaryRaw(f.FileName()) {
				setMain()
			}
		case f.IsVector():
			setMain()
		case f.IsDocument():
			setMain()
		case f.IsHeic():
			isHeic = true
			setMain()
		case f.IsHeif():
			setMain()
		case f.IsImage() && !f.IsPreviewImage() && !f.IsThumb():
			setMain()
		case f.IsVideo() && !isHeic:
			setMain()
		case result.Main != nil && f.IsPreviewImage() && result.Main.IsPreviewImage() && len(result.Main.FileName()) > len(f.FileName()):
			result.Main = f
		}

		result.Files = append(result.Files, f)
	}

	if len(result.Files) == 0 || result.Main == nil {
		mediaType := m.BaseType()

		if mediaType == "" {
			mediaType = "unknown type"
		}

		return result, fmt.Errorf("%s is unsupported (%s)", clean.Log(m.BaseName()), mediaType)
	}

	// The left (_00) lens is the main original of a complete Insta360 capture, so the hidden preview
	// below is looked up for it, and its combined preview becomes the primary file during indexing.
	if captureMain != "" {
		for _, file := range result.Files {
			if file.FileName() == captureMain {
				result.Main = file
				break
			}
		}
	}

	// Add hidden preview image if needed.
	if !result.HasPreview() {
		if preview := findPreviewImage(result.Main.FileName(), sidecarPathFor(result.Main), Config().OriginalsPath(), stripSequence, fs.ImageJpeg, fs.ImagePng); preview != nil {
			result.Files = append(result.Files, preview)
		}
	}

	sort.Sort(result.Files)

	return result, nil
}

// RelatedSidecarFiles finds additional sidecar files with naming schemes not matching the default glob pattern
// for related files. see https://github.com/photoprism/photoprism/issues/2983 for further information.
func (m *MediaFile) RelatedSidecarFiles(stripSequence bool) (files []string, err error) {
	baseName := filepath.Base(m.fileName)
	files = make([]string, 0, 2)

	// Find edited file versions with a naming scheme as used by Apple, for example "IMG_E12345.JPG".
	if strings.ToUpper(baseName[:4]) == "IMG_" && strings.ToUpper(baseName[:5]) != "IMG_E" {
		if fileName := filepath.Join(filepath.Dir(m.fileName), baseName[:4]+"E"+baseName[4:]); fs.FileExists(fileName) {
			files = append(files, fileName)
		}
	}

	// Related file path prefix without ignored file name extensions and suffixes.
	filePathPrefix := m.AbsPrefix(stripSequence)

	// Find additional sidecar files that match the default glob pattern for related files.
	globPattern := regexp.QuoteMeta(filePathPrefix) + "_????\\.*"
	matches, err := filepath.Glob(globPattern)

	if err != nil {
		return files, err
	}

	// Add glob file matches to results.
	files = append(files, matches...)

	return files, nil
}

// sidecarPathFor returns the sidecar folder in which generated files of f are looked up, or an empty string
// if f is not in originals, e.g. in the import folder, so it is only related to files in its own folder and
// its hidden subfolder.
func sidecarPathFor(f *MediaFile) string {
	if f == nil || !f.InOriginals() {
		return ""
	}

	return Config().SidecarPath()
}

// relatedFileAllowed reports whether a file may be part of a group: it is not empty or an archive, its format is
// not ignored by the configuration, and an LRV proxy in originals belongs to the video it was recorded with.
func relatedFileAllowed(f *MediaFile, inOriginals bool) bool {
	switch {
	case f == nil || f.Empty() || f.IsArchive():
		return false
	case inOriginals && f.HasFileType(fs.VideoLrv) && insta360ProxyPartner(f) == "":
		return false
	case f.IsRaw() && Config().DisableRaw():
		log.Debugf("media: skipped related raw image %s", clean.Log(f.RootRelName()))
		return false
	case f.IsJpegXL() && Config().DisableJpegXL():
		log.Debugf("media: skipped related JPEG XL file %s", clean.Log(f.RootRelName()))
		return false
	case f.IsVector() && Config().DisableVectors():
		log.Debugf("media: skipped related vector graphic %s", clean.Log(f.RootRelName()))
		return false
	}

	return true
}
