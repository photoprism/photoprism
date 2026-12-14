package photoprism

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
)

// xmpPairs returns the XMP sidecar each other file of a group is paired with: the one named after its full
// name, e.g. IMG_1.cr2.xmp, or else the first one named after its base name, e.g. IMG_1.xmp. Files are keys rather
// than names, since moving a file changes its name.
func xmpPairs(files MediaFiles) map[*MediaFile]*MediaFile {
	sidecars := make(map[string]*MediaFile)

	for _, f := range files {
		if f == nil || !f.IsXMP() {
			continue
		}

		if name := fs.StripExt(f.FileName()); sidecars[name] == nil {
			sidecars[name] = f
		}
	}

	pairs := make(map[*MediaFile]*MediaFile)

	if len(sidecars) == 0 {
		return pairs
	}

	for _, f := range files {
		if f == nil || f.IsSidecar() {
			continue
		}

		if s := sidecars[f.FileName()]; s != nil {
			pairs[f] = s
		} else if s = sidecars[fs.StripExt(f.FileName())]; s != nil {
			pairs[f] = s
		}
	}

	return pairs
}

// namedXmps returns the XMP sidecars that are named after a file of a group, by its full or its base name, but are
// not part of the group, e.g. IMG_E1234.xmp of IMG_E1234.dng, which joins the group of IMG_1234.dng, unless a file
// outside the group has that name as well. Names are compared exactly, also in folders that ignore case.
func namedXmps(related RelatedFiles, skip func(fileName string) bool) (result MediaFiles) {
	have := fileNameSet(related.Files)

	type listing struct{ names, others map[string]bool }
	listings := make(map[string]listing)

	// list returns the names in a folder, and the names and base names of the files in it that are not part of the
	// group and not sidecars.
	list := func(dir string) listing {
		l, ok := listings[dir]

		if !ok {
			l = listing{names: make(map[string]bool), others: make(map[string]bool)}
			entries, _ := os.ReadDir(dir)

			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}

				l.names[entry.Name()] = true

				if fileName := filepath.Join(dir, entry.Name()); !have[fileName] && media.FromName(fileName) != media.Sidecar {
					l.others[entry.Name()] = true
					l.others[fs.StripExt(entry.Name())] = true
				}
			}

			listings[dir] = l
		}

		return l
	}

	for _, f := range related.Files {
		if f == nil || f.IsSidecar() {
			continue
		}

		for _, base := range []string{fs.StripExt(f.FileName()), f.FileName()} {
			dir, baseName := filepath.Split(base)

			for _, ext := range []string{fs.ExtXMP, strings.ToUpper(fs.ExtXMP)} {
				name := base + ext

				// The folder is listed only for a name that exists, to compare it exactly.
				if have[name] || skip != nil && skip(name) || !fs.FileExists(name) {
					continue
				} else if l := list(dir); !l.names[baseName+ext] || l.others[baseName] {
					continue
				} else if sidecar, err := NewMediaFile(name); err == nil {
					have[name] = true
					result = append(result, sidecar)
				}
			}
		}
	}

	return result
}

// xmpTargets returns the destinations of the files that are paired with an XMP sidecar, the main file first.
func xmpTargets(sidecar *MediaFile, related RelatedFiles, pairs map[*MediaFile]*MediaFile, dests map[*MediaFile]string) []string {
	var targets []string

	for _, f := range append(MediaFiles{related.Main}, related.Files...) {
		if f == nil || pairs[f] != sidecar {
			continue
		}

		if dest := dests[f]; dest != "" && !slices.Contains(targets, dest) {
			targets = append(targets, dest)
		}
	}

	return targets
}

// rawFiles lists the RAW files in folders, reading each folder once.
type rawFiles map[string][]string

// withBase returns the RAW files whose base name is base in any case, a superset of the variants that
// fs.SidecarXMP.Find tries for an XMP sidecar named base plus an extension.
func (l rawFiles) withBase(base string) (result []string) {
	dir, prefix := filepath.Split(base)
	names, ok := l[dir]

	if !ok {
		entries, _ := os.ReadDir(dir)

		for _, entry := range entries {
			if name := filepath.Join(dir, entry.Name()); media.FromName(name) == media.Raw && fs.FileExists(name) {
				names = append(names, name)
			}
		}

		l[dir] = names
	}

	for _, name := range names {
		if strings.EqualFold(fs.BasePrefix(name, false), prefix) {
			result = append(result, name)
		}
	}

	return result
}

// pairsWith reports whether a RAW file would be developed with an XMP sidecar of this name.
func (l rawFiles) pairsWith(name string) bool {
	base := fs.StripExt(name)

	return len(l.withBase(base)) > 0 || media.FromName(base) == media.Raw && fs.FileExists(base)
}

// xmpFor returns the XMP sidecar a RAW file with this name would be developed with: the one fs.SidecarXMP.Find
// returns, as for Convert.ToImage, or else the one Darktable loads by itself.
func xmpFor(rawName string) string {
	if xmpName := fs.SidecarXMP.Find(rawName, false); xmpName != "" {
		return xmpName
	} else if fs.FileExists(rawName + fs.ExtXMP) {
		return rawName + fs.ExtXMP
	}

	return ""
}

// xmpDestination returns the destination of an XMP sidecar: next to the file it is paired with, under the base
// name of that file if no other RAW file has it, or else its full name, and otherwise a name no RAW file pairs
// with. A name that holds the same content, also next to a stored paired file, is returned with errDestinationExists.
func (imp *Import) xmpDestination(main, sidecar *MediaFile, folder string, targets, stored []string) (string, error) {
	ext := sidecar.Extension()
	raws := make(rawFiles)

	for _, dest := range targets {
		base := fs.StripExt(dest)

		shared := slices.ContainsFunc(raws.withBase(base), func(raw string) bool {
			return !slices.Contains(targets, raw)
		})

		for _, name := range []string{base + ext, dest + ext} {
			if taken, err := imp.destinationTaken(name, sidecar); err != nil || !taken && (!shared || name != base+ext) {
				return name, err
			}
		}
	}

	for _, dest := range stored {
		for _, name := range []string{fs.StripExt(dest) + ext, dest + ext} {
			if _, err := imp.destinationTaken(name, sidecar); err != nil {
				return name, err
			}
		}
	}

	pathPattern, namePattern := imp.conf.Settings().Import.GetDestName()
	pathName := filepath.Join(imp.originalsPath(), folder, main.DateCreated().Format(pathPattern))
	fileName := main.CanonicalName(namePattern)

	for i := 0; ; i++ {
		name := numberedName(pathName, fileName, i, ext)

		if taken, err := imp.destinationTaken(name, sidecar); err != nil || !taken && !raws.pairsWith(name) {
			return name, err
		}
	}
}
