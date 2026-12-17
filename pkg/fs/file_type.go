package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// FileType returns the type associated with the specified filename,
// and TypeUnknown if it could not be matched.
func FileType(fileName string) Type {
	if t, found := Extensions[LowerExt(fileName)]; found {
		return t
	}

	return TypeUnknown
}

// IsAnimatedImage checks if the type associated with the specified filename may be animated.
func IsAnimatedImage(fileName string) bool {
	if t, found := Extensions[LowerExt(fileName)]; found {
		return TypeAnimated[t] != ""
	}

	return false
}

// PreviewImageTypes are the image formats used to show images, which other formats are converted to.
var PreviewImageTypes = []Type{ImageJpeg, ImagePng}

// IsPreviewImageType checks if the type is one of the PreviewImageTypes.
func IsPreviewImageType(t Type) bool {
	return slices.Contains(PreviewImageTypes, t)
}

// IsPreviewImageExt checks if the filename has the extension of one of the PreviewImageTypes.
func IsPreviewImageExt(fileName string) bool {
	return IsPreviewImageType(FileType(fileName))
}

// NewType creates a new file type from a filename extension.
func NewType(ext string) Type {
	return Type(TrimExt(ext))
}

// Type represents a file format type.
type Type string

// String returns the file format as string.
func (t Type) String() string {
	return string(t)
}

// ToUpper returns the file format as uppercase string.
func (t Type) ToUpper() string {
	return strings.ToUpper(t.String())
}

// Equal checks if the type matches.
func (t Type) Equal(s string) bool {
	return strings.EqualFold(s, t.String())
}

// NotEqual checks if the type is different.
func (t Type) NotEqual(s string) bool {
	return !t.Equal(s)
}

// DefaultExt returns the default file format extension with dot.
func (t Type) DefaultExt() string {
	return fmt.Sprintf(".%s", t)
}

// Find returns the first filename with the same base name and a given type.
func (t Type) Find(fileName string, stripSequence bool) string {
	base := BasePrefix(fileName, stripSequence)
	dir := filepath.Dir(fileName)

	// A name without a base would match files named after the folder.
	if NoBaseName(base) {
		return ""
	}

	prefix := filepath.Join(dir, base)
	prefixLower := filepath.Join(dir, strings.ToLower(base))
	prefixUpper := filepath.Join(dir, strings.ToUpper(base))
	ignore := ignoreCaseIn(dir)

	for _, ext := range typeExts(t, ignore) {
		if info, err := os.Stat(prefix + ext); err == nil && info.Mode().IsRegular() {
			return filepath.Join(dir, info.Name())
		}

		if ignore {
			continue
		}

		if info, err := os.Stat(prefixLower + ext); err == nil && info.Mode().IsRegular() {
			return filepath.Join(dir, info.Name())
		}

		if info, err := os.Stat(prefixUpper + ext); err == nil && info.Mode().IsRegular() {
			return filepath.Join(dir, info.Name())
		}
	}

	return ""
}

// FindFirst searches a list of directories for the first file with the same base name and a given type.
func (t Type) FindFirst(fileName string, dirs []string, baseDir string, stripSequence bool) string {
	return t.FindEach(fileName, dirs, baseDir, stripSequence, nil)
}

// FindAll searches a list of directories for files with the same base name and a given type.
func (t Type) FindAll(fileName string, dirs []string, baseDir string, stripSequence bool) (results []string) {
	t.FindEach(fileName, dirs, baseDir, stripSequence, func(name string) bool {
		results = append(results, name)
		return false
	})

	return results
}

// FindEach searches a list of directories for files with the same base name and a given type, by extension,
// directory and name variant, and returns the first file that accept takes, or the first file found if accept
// is nil. It returns "" if there is none.
func (t Type) FindEach(fileName string, dirs []string, baseDir string, stripSequence bool, accept func(fileName string) bool) string {
	return t.findEach(fileName, dirs, baseDir, stripSequence, false, accept)
}

// FindGenerated searches like FindEach, except that in directories other than the folder of the file it only
// checks the names PhotoPrism generates: the full name and BasePrefix with the default extension of the type.
// In the folder of the file, it also checks the full name in other cases, see fullNameCases.
func (t Type) FindGenerated(fileName string, dirs []string, baseDir string, stripSequence bool, accept func(fileName string) bool) string {
	return t.findEach(fileName, dirs, baseDir, stripSequence, true, accept)
}

// findEach implements FindEach and FindGenerated. Each directory and name variant is checked once.
func (t Type) findEach(fileName string, dirs []string, baseDir string, stripSequence, generated bool, accept func(fileName string) bool) string {
	fileBasePrefix := BasePrefix(fileName, stripSequence)

	// A name without a base would match files named after the folder.
	if NoBaseName(fileBasePrefix) {
		return ""
	}

	// Folders in case-insensitive mode check only the generated names.
	generatedNames := appendUnique(nil, filepath.Base(fileName), fileBasePrefix)
	names := appendUnique(slices.Clone(generatedNames), strings.ToLower(fileBasePrefix), strings.ToUpper(fileBasePrefix))
	ownNames := names

	if generated {
		ownNames = appendUnique(slices.Clone(names), fullNameCases(fileName)...)
	}

	filePath := filepath.Dir(fileName)
	search := []string{filePath}
	lastDir := filePath

	for _, dir := range dirs {
		if dir == "" || dir == lastDir {
			continue
		}

		lastDir = dir

		switch {
		case dir == filePath:
			continue
		case filepath.IsAbs(dir):
			// A file in the folder itself, e.g. a generated sidecar, is not looked up below its absolute path.
			if InDir(filePath, dir) && !InDir(filePath, baseDir) {
				continue
			}

			dir = filepath.Join(dir, RelName(filePath, baseDir))
		default:
			dir = filepath.Join(filePath, dir)
		}

		search = appendUnique(search, dir)
	}

	ignore := make([]bool, len(search))

	for i, dir := range search {
		ignore[i] = ignoreCaseIn(dir)
	}

	defaultExt := t.DefaultExt()
	lowerExts := FileTypesLower[t]

	// Folders in case-insensitive mode skip the uppercase extensions, so each finds the same file first.
	for _, ext := range fileTypesAll[t] {
		upperExt := !slices.Contains(lowerExts, ext)

		for i, dir := range search {
			candidates := names

			switch {
			case ignore[i] && upperExt:
				continue
			case i == 0:
				candidates = ownNames
			case generated && ext != defaultExt:
				continue
			case generated:
				candidates = generatedNames
			}

			if ignore[i] {
				candidates = generatedNames
			}

			for _, name := range candidates {
				if info, err := os.Stat(filepath.Join(dir, name) + ext); err != nil || !info.Mode().IsRegular() {
					continue
				} else if found := filepath.Join(dir, info.Name()); accept == nil || accept(found) {
					return found
				}
			}
		}
	}

	return ""
}

// typeExts returns the extensions of a type, without the uppercase variants if ignore is set.
func typeExts(t Type, ignore bool) []string {
	if ignore {
		return FileTypesLower[t]
	}

	return fileTypesAll[t]
}

// fullNameCases returns the full base name with its name and its extensions each as given, in lower case, or in
// upper case, e.g. "img_1234.RAW" for "IMG_1234.raw".
func fullNameCases(fileName string) (result []string) {
	fullName := filepath.Base(fileName)
	name := BasePrefix(fileName, false)
	exts := strings.TrimPrefix(fullName, name)

	for _, n := range []string{name, strings.ToLower(name), strings.ToUpper(name)} {
		result = appendUnique(result, n+exts, n+strings.ToLower(exts), n+strings.ToUpper(exts))
	}

	return result
}

// appendUnique appends the values that the list does not contain yet.
func appendUnique(list []string, values ...string) []string {
	for _, v := range values {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}

	return list
}
