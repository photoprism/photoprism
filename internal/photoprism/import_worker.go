package photoprism

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync/atomic"
	"syscall"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/media"
)

// ImportJob describes a media import task pulled from the worker queue.
type ImportJob struct {
	FileName  string
	Related   RelatedFiles
	IndexOpt  IndexOptions
	ImportOpt ImportOptions
	Imp       *Import
	Failures  *ImportFailures // Counts files whose content did not reach the originals, if set.
}

// ImportFailures counts the files of an import run whose content could not be moved or copied to
// the originals folder, and whether the storage was full.
type ImportFailures struct {
	files   atomic.Int64
	noSpace atomic.Bool
}

// add counts a file that could not be imported because of err.
func (f *ImportFailures) add(err error) {
	if f == nil {
		return
	}
	f.files.Add(1)
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		f.noSpace.Store(true)
	}
}

// Err returns status.ErrInsufficientStorage if the storage was full, ErrImportIncomplete if other
// files could not be imported, or nil.
func (f *ImportFailures) Err() error {
	if f == nil {
		return nil
	} else if n := f.files.Load(); n == 0 {
		return nil
	} else if f.noSpace.Load() {
		return fmt.Errorf("%w (%d)", status.ErrInsufficientStorage, n)
	} else {
		return fmt.Errorf("%w (%d)", ErrImportIncomplete, n)
	}
}

// importedContent reports whether the file at dest is a regular file with the given hash, so a failed
// move or copy, e.g. of a source that could not be removed afterwards, still placed the content.
func importedContent(dest, hash string) bool {
	return hash != "" && !fs.IsSymlink(dest) && fs.FileExists(dest) && fs.Hash(dest) == hash
}

// storedFilesOf returns how the files of a group relate to the indexed files with the same content, and whether
// all files that are not sidecars, including the main file, are or may be those files themselves. A sidecar,
// which includes files of unknown types, is only compared with the file of the same name next to such a stored
// file, e.g. in a folder linked into originals, since sidecars of different pictures may have the same content.
func storedFilesOf(related RelatedFiles) (results map[string]storedResult, originals bool) {
	files := append(MediaFiles{related.Main}, related.Files...)
	results = make(map[string]storedResult, len(files))
	originals = related.Main != nil

	// stored contains the indexed files that files of the group are or may be.
	var stored []*entity.File

	for _, f := range files {
		if f == nil || f.IsSidecar() {
			continue
		} else if _, done := results[f.FileName()]; done {
			continue
		}

		result := storedFileOf(f)
		results[f.FileName()] = result

		if result.match != storedSame && result.match != storedMaybeSame {
			originals = false
		} else if result.file != nil {
			stored = append(stored, result.file)
		}
	}

	for _, f := range files {
		if f == nil || !f.IsSidecar() {
			continue
		}

		for _, file := range stored {
			name := path.Join(path.Dir(file.FileName), filepath.Base(f.FileName()))

			if result := storedFileAt(f, file.FileRoot, name); result.match == storedSame || result.match == storedMaybeSame {
				results[f.FileName()] = result
				break
			}
		}
	}

	return results, originals
}

// mainTypeRefused returns why the type of a file keeps it from being imported as a main file, or an empty string.
func mainTypeRefused(f *MediaFile, allowExt fs.ExtList) string {
	switch fileType := f.FileType(); {
	case fileType == fs.TypeUnknown:
		return "due to unknown or unsupported extension"
	case allowExt.Excludes(fileType.DefaultExt()):
		return "because the file type is not allowed"
	default:
		return ""
	}
}

// albumStored reports whether the picture of the stored file in r is added to the albums selected for importing f:
// a sidecar that is a copy may belong to another picture, as sidecars with the same content are not deduplicated.
func albumStored(f *MediaFile, r storedResult) bool {
	switch {
	case r.file == nil:
		return false
	case r.match == storedSame || r.match == storedMaybeSame:
		return true
	default:
		return r.match == storedCopy && !f.IsSidecar()
	}
}

// storedPhotoUIDs returns the sorted, unique picture UIDs of the stored files that files in results are or may be.
func storedPhotoUIDs(results map[string]storedResult) []string {
	uids := make([]string, 0, len(results))

	for _, r := range results {
		if r.file == nil || r.file.PhotoUID == "" || slices.Contains(uids, r.file.PhotoUID) {
			continue
		} else if r.match == storedSame || r.match == storedMaybeSame {
			uids = append(uids, r.file.PhotoUID)
		}
	}

	slices.Sort(uids)

	return uids
}

// ImportWorker consumes ImportJob messages and performs the on-disk moves/copies plus indexing.
func ImportWorker(jobs <-chan ImportJob) {
	for job := range jobs {
		var destMainFileName, destOtherFileName string

		o := job.IndexOpt

		imp := job.Imp
		opt := job.ImportOpt
		src := job.ImportOpt.Path
		allowExt := job.Imp.AllowExt

		related := job.Related

		// relatedOriginalNames contains the original filenames of related files.
		relatedOriginalNames := make(map[string]string, len(related.Files))

		if related.Main == nil {
			log.Errorf("import: %s does not belong to a supported media file", clean.Log(fs.RelName(job.FileName, src)))
			continue
		}

		originalName := related.Main.RelName(src)

		if reason := mainTypeRefused(related.Main, allowExt); reason != "" {
			log.Warnf("import: skipped %s %s", clean.Log(originalName), reason)
			continue
		}

		// A group whose files are all originals themselves, e.g. in a folder linked into originals, is not imported,
		// and neither are its sidecars, but its pictures are added to the selected albums.
		results, originals := storedFilesOf(related)

		if originals {
			if results[related.Main.FileName()].match == storedSame {
				log.Infof("import: skipped %s and its related files, as it is the same file as the original", clean.Log(originalName))
			} else {
				log.Infof("import: skipped %s and its related files, as it may be the same file as the original", clean.Log(originalName))
			}

			for _, photoUID := range storedPhotoUIDs(results) {
				opt.Imported.addPhoto(photoUID, opt.Albums, false)

				if albumErr := entity.AddPhotoToUserAlbums(photoUID, opt.Albums, imp.conf.Settings().Albums.Order.Album, opt.UID); albumErr != nil {
					log.Warnf("import: %s (add picture to albums)", clean.Error(albumErr))
				}
			}

			continue
		}

		event.Publish("import.file", event.Data{
			"fileName":  originalName,
			"baseName":  filepath.Base(related.Main.FileName()),
			"subFolder": opt.DestFolder,
		})

		// Files whose content does not match their extension are moved or copied, so that no file of
		// a stack is left behind, but no external tool reads them.
		mainTypeErr := related.Main.CheckType()

		// Create JSON sidecar file, if needed.
		if mainTypeErr == nil {
			if jsonErr := related.Main.CreateExifToolJson(imp.convert); jsonErr != nil {
				log.Warnf("import: %s", clean.Error(jsonErr))
			}
		}

		// newOther reports whether f is a new file other than the main file and its sidecars, which is placed in
		// originals and, if allowed, indexed in place of a main file that is already indexed.
		newOther := func(f *MediaFile, allowed bool) bool {
			return f != nil && !f.IsSidecar() && !related.Main.HasSameName(f) &&
				results[f.FileName()].match == storedNone && (mainTypeRefused(f, allowExt) == "") == allowed
		}
		refusedNew := func(f *MediaFile) bool { return newOther(f, false) }
		allowedNew := slices.ContainsFunc(related.Files, func(f *MediaFile) bool { return newOther(f, true) })

		// movedSidecar reports whether f is a sidecar that would be placed in originals.
		movedSidecar := func(f *MediaFile) bool {
			if f == nil || !f.IsSidecar() {
				return false
			}

			match := results[f.FileName()].match

			return match != storedSame && match != storedMaybeSame
		}

		// If the main file is already indexed, new files of a type it could not have are not placed, and neither are
		// sidecars if no file is indexed in its place, so whether it is held is checked first if that matters. The
		// destination found for the main file is used for it below.
		mainChecked := results[related.Main.FileName()].match
		mainHeld := mainChecked == storedSame || mainChecked == storedMaybeSame
		mainDest, mainDestErr, mainDestKnown := "", error(nil), false

		if !mainHeld && (slices.ContainsFunc(related.Files, refusedNew) || !allowedNew && slices.ContainsFunc(related.Files, movedSidecar)) {
			mainDest, mainDestErr = imp.destinationFilename(related.Main, related.Main, opt.DestFolder, results[related.Main.FileName()])
			mainDestKnown, mainHeld = true, mainDestErr != nil
		}

		keepSidecars := mainHeld && !allowedNew

		// XMP sidecars are placed last, next to the file they are paired with, and compared with the sidecars
		// next to a paired file that is already in originals.
		pairs := xmpPairs(related.Files)
		placed := make(map[*MediaFile]string, len(related.Files))
		var placedNames []string
		allowedMain := make(map[string]bool, len(related.Files))
		stored := make(map[*MediaFile]string, len(related.Files))
		isXmp := func(f *MediaFile) bool { return f != nil && f.IsXMP() }
		order := slices.Clone(insta360ImportOrder(related))
		xmps := slices.DeleteFunc(slices.Clone(order), func(f *MediaFile) bool { return !isXmp(f) })
		order = append(slices.DeleteFunc(order, isXmp), xmps...)

		for _, f := range order {
			relFileName := f.RelName(src)
			checked := results[f.FileName()].match
			destFileName, err := "", error(nil)

			if mainHeld && refusedNew(f) {
				log.Warnf("import: skipped %s %s", clean.Log(relFileName), mainTypeRefused(f, allowExt))
				continue
			}

			// A file that is or may be an original stays where it is, even if the name of another row is free.
			switch {
			case checked == storedSame || checked == storedMaybeSame:
			case mainDestKnown && related.Main.HasSameName(f):
				destFileName, err = mainDest, mainDestErr
			case f.IsXMP():
				destFileName, err = imp.xmpDestination(related.Main, f, opt.DestFolder, xmpTargets(f, related, pairs, placed), xmpTargets(f, related, pairs, stored))
			default:
				destFileName, err = imp.destinationFilename(related.Main, f, opt.DestFolder, results[f.FileName()])
			}

			if err != nil && destFileName != "" && !f.IsSidecar() {
				stored[f] = destFileName
			}

			// A sidecar that would get a free name stays too, while one whose content is there is a duplicate.
			if err == nil && keepSidecars && movedSidecar(f) {
				log.Infof("import: kept %s, as its main file is already indexed", clean.Log(relFileName))
				continue
			}

			if destFileName != "" && err == nil {
				destDir := filepath.Dir(destFileName)

				// Remember the original filenames of related files, so they can later be indexed and searched.
				relatedOriginalNames[destFileName] = relFileName

				if fs.PathExists(destDir) {
					// Do nothing.
				} else if mkdirErr := fs.MkdirAll(destDir); mkdirErr != nil {
					log.Errorf("import: failed to create folder for %s (%s)", clean.Log(f.BaseName()), mkdirErr.Error())
				} else {
					destDirRel := fs.RelName(destDir, imp.originalsPath())

					folder := entity.NewFolder(entity.RootOriginals, destDirRel, fs.ModTime(destDir))

					if _, created, createErr := entity.FirstOrCreateFolder(&folder); createErr == nil && created {
						log.Infof("import: created folder /%s", clean.Log(folder.Path))
					}
				}

				if related.Main.HasSameName(f) {
					destMainFileName = destFileName
					log.Infof("import: moving main %s file %s to %s", f.FileType(), clean.Log(relFileName), clean.Log(fs.RelName(destFileName, imp.originalsPath())))
				} else {
					log.Infof("import: moving related %s file %s to %s", f.FileType(), clean.Log(relFileName), clean.Log(fs.RelName(destFileName, imp.originalsPath())))
				}

				logRelName := clean.Log(fs.RelName(destFileName, imp.originalsPath()))
				srcHash := f.Hash()

				var importErr error

				if opt.Move {
					importErr = f.Move(destFileName, false)
				} else {
					importErr = f.Copy(destFileName, false)
				}

				// A file whose content did not reach the originals is counted and, if it is the main
				// file, not indexed, since whatever the destination holds is not this file.
				switch {
				case importErr == nil:
				case importedContent(destFileName, srcHash) && errors.Is(importErr, os.ErrExist):
					log.Warnf("import: %s already holds the content, the staged file remains", logRelName)
				case importedContent(destFileName, srcHash):
					// The file was placed, but its source could not be removed.
					opt.Imported.addFile(destFileName, fs.RelName(destFileName, imp.originalsPath()), relFileName)
					log.Warnf("import: %s already holds the content, the staged file remains (%s)", logRelName, clean.Error(importErr))
				default:
					log.Error(clean.Error(importErr))

					if opt.Move {
						log.Warnf("import: could not move file to %s", logRelName)
					} else {
						log.Warnf("import: could not copy file to %s", logRelName)
					}

					job.Failures.add(importErr)
					delete(relatedOriginalNames, destFileName)

					if destMainFileName == destFileName {
						destMainFileName = ""
					}

					continue
				}

				if !f.IsSidecar() {
					placed[f] = destFileName
				}

				if importErr == nil {
					placedNames = append(placedNames, destFileName)
					opt.Imported.addFile(destFileName, fs.RelName(destFileName, imp.originalsPath()), relFileName)

					// Files the import may not index as main files, and the other members of an Insta360 capture, are
					// not indexed in place of the main file.
					allowedMain[destFileName] = !f.IsSidecar() && mainTypeRefused(f, allowExt) == "" && !insta360ImportedMember(originalName, relFileName)
				}

				if destOtherFileName == "" && !f.IsSidecar() && !related.Main.HasSameName(f) && mainTypeRefused(f, allowExt) == "" {
					destOtherFileName = destFileName
				}
			} else {
				if err != nil {
					log.Infof("import: %s", err)
				}

				if related.Main.HasSameName(f) {
					mainHeld = true
				}

				// What follows is for a file the library already holds. The destination name is not
				// evidence of that, so it is established once here and every step below reads it.
				result := results[f.FileName()]

				// A file is compared with the file under its destination name in originals if that holds the same
				// content and nothing else matched, as it may have been placed after the group was checked, e.g. by
				// another worker. A symbolic link there is not taken for a copy.
				destRel := fs.RelName(destFileName, imp.originalsPath())

				if result.match == storedNone && errors.Is(err, errDestinationExists) && destRel != destFileName &&
					!fs.IsSymlink(destFileName) {
					result = storedFileAt(f, entity.RootOriginals, destRel)
				}

				stored, match := result.file, result.match

				// Add the picture of a copy or of a kept original to the selected albums.
				if albumStored(f, result) {
					opt.Imported.addPhoto(stored.PhotoUID, opt.Albums, false)

					if albumErr := entity.AddPhotoToUserAlbums(stored.PhotoUID, opt.Albums, imp.conf.Settings().Albums.Order.Album, opt.UID); albumErr != nil {
						log.Warnf("import: %s (add duplicate to albums)", clean.Error(albumErr))
					}
				}

				// Remember the original filename for duplicates so that indexing can still persist
				// OriginalName even when the file was not copied due to an existing identical file.
				if match == storedCopy {
					if storedName := FileName(stored.FileRoot, stored.FileName); storedName != "" {
						relatedOriginalNames[storedName] = relFileName
					}
				}

				// Remove duplicates to save storage, and only where the library demonstrably holds
				// the same content, also after the stored file was compared.
				switch {
				case !opt.RemoveExistingFiles:
				case match == storedCopy && !result.unchanged():
					log.Infof("import: kept %s, as the stored file has changed", clean.Log(relFileName))
				case match == storedCopy && !result.sourceUnchanged(f.FileName()):
					log.Infof("import: kept %s, as it has changed since it was compared", clean.Log(relFileName))
				case match == storedCopy:
					if removeErr := f.Remove(); removeErr != nil {
						log.Errorf("import: failed to delete %s (%s)", clean.Log(f.BaseName()), removeErr.Error())
					} else {
						log.Infof("import: deleted %s (already exists)", clean.Log(relFileName))
					}
				case match == storedSame:
					log.Infof("import: kept %s, as it is the same file as the original", clean.Log(relFileName))
				case match == storedMaybeSame:
					log.Infof("import: kept %s, as it may be the same file as the original", clean.Log(relFileName))
				default:
					// Saying nothing here reads as a failure to clean up, since the line above
					// reports a match. The source is kept because the library does not demonstrably
					// hold the same content, which a stale index is enough to cause.
					log.Infof("import: kept %s, as no stored file holds its contents", clean.Log(relFileName))
				}
			}
		}

		// The first other file placed in originals is indexed with its related files if the main file was not
		// placed because it is already indexed, e.g. a new RAW file next to a hard link to an original.
		if mainHeld && destMainFileName == "" {
			destMainFileName = destOtherFileName
		}

		// If the main file cannot be indexed, e.g. as no preview can be created for it, the next file the import placed
		// is indexed in its place with the files related to it, so that they get rows.
		triedMains, failedPreviews := make(map[string]bool), make(map[string]bool)

		for _, destMainFileName := range mainCandidates(destMainFileName, placedNames, func(name string) bool { return allowedMain[name] }) {
			f, err := NewMediaFile(destMainFileName)

			if err != nil {
				log.Errorf("import: %s in %s", err.Error(), clean.Log(fs.RelName(destMainFileName, imp.originalsPath())))
				continue
			} else if typeErr := f.CheckType(); typeErr != nil {
				log.Warnf("import: %s %s and was not indexed", clean.Log(f.RootRelName()), typeErr)
				continue
			}

			warnInsta360LensNotVideo("import", f)

			// Create JSON sidecar file, if needed.
			if jsonErr := f.CreateExifToolJson(imp.convert); jsonErr != nil {
				log.Warnf("import: %s", clean.Error(jsonErr))
			}

			// Create JPEG sidecar for media files in other formats so that thumbnails can be created,
			// unless the original exceeds the resolution limit.
			if o.Convert && f.IsMedia() && !f.HasPreviewImage() {
				if _, limitErr := f.ExceedsResolution(o.ResolutionLimit); limitErr != nil {
					log.Errorf("import: %s", limitErr)
					triedMains[f.FileName()], failedPreviews[f.FileName()] = true, true
					continue
				} else if img, imgErr := imp.convert.ToImage(f, false); imgErr != nil {
					log.Errorf("import: failed to create preview image for %s (%s)", clean.Log(f.RootRelName()), clean.Error(imgErr))
					failedPreviews[f.FileName()] = true

					if errors.Is(imgErr, status.ErrInsufficientStorage) {
						break
					}

					continue
				} else if img == nil {
					log.Debugf("import: skipped creating preview image for %s", clean.Log(f.RootRelName()))
				} else {
					log.Debugf("import: created %s", clean.Log(img.BaseName()))
				}
			}

			// Ensure that a JPEG and the configured default thumbnail sizes exist.
			if img, imgErr := f.PreviewImage(); imgErr != nil {
				log.Errorf("import: %s for %s (create preview image)", clean.Error(imgErr), clean.Log(f.RootRelName()))
			} else if _, limitErr := img.ExceedsResolution(o.ResolutionLimit); limitErr != nil {
				log.Errorf("import: %s", limitErr)
				continue
			} else if thumbsErr := img.GenerateThumbnails(imp.thumbPath(), false); thumbsErr != nil {
				log.Errorf("import: failed to generate thumbnails for %s (%s)", clean.Log(f.RootRelName()), clean.Error(thumbsErr))

				if errors.Is(thumbsErr, status.ErrInsufficientStorage) {
					break
				}

				continue
			}

			// Find and index related originals.
			related, err := f.RelatedFiles(imp.conf.Settings().StackSequences())

			// Skip import if the finding related files results in an error.
			if err != nil {
				log.Errorf("import: %s in %s (find related files)", err.Error(), clean.Log(fs.RelName(destMainFileName, imp.originalsPath())))
				continue
			}

			// Other files in originals whose names are not portable are not indexed with the imported ones. The
			// imported file keeps the name its destination pattern gave it.
			if clean.PortableName(filepath.Base(f.FileName())) {
				if related = PortableRelated(related, f, func(rf *MediaFile) {
					warnUnportable("index", entity.RootOriginals, rf.RootRelName(), "index it")
				}); related.Main == nil {
					continue
				}
			}

			// A main file that failed for an earlier candidate is not indexed again.
			if triedMains[related.Main.FileName()] {
				continue
			}

			triedMains[related.Main.FileName()] = true

			// Files placed by this import that the group of the main file does not contain by name, e.g. the other
			// RAW file of a numbered or edited pair, are indexed with it as well.
			related.Files = append(related.Files, placedOutside(related, placedNames)...)

			// Ensure every convertible file in the stack has its own preview image, mirroring
			// IndexRelated. Otherwise a stack with more than one such file (e.g. a base .svg plus
			// a .touch.svg variant) gets only a single preview, leaving the file that becomes the
			// indexed primary without a matching sidecar so its photo stays hidden until a rescan.
			if o.Convert {
				for _, rf := range related.Files {
					if rf == nil || !rf.IsMedia() || rf.HasPreviewImage() || failedPreviews[rf.FileName()] || rf.CheckType() != nil {
						continue
					} else if insta360ImportedMember(originalName, relatedOriginalNames[rf.FileName()]) {
						// The combined preview of an imported capture is made from its left lens.
						continue
					}

					// The preview gets the file orientation, which may only be readable with ExifTool.
					if jsonErr := rf.CreateExifToolJson(imp.convert); jsonErr != nil {
						log.Warnf("import: %s", clean.Error(jsonErr))
					}

					if img, imgErr := imp.convert.ToImage(rf, false); imgErr != nil {
						log.Warnf("import: could not create preview image for %s (%s)", clean.Log(rf.RootRelName()), clean.Error(imgErr))
						failedPreviews[rf.FileName()] = true
					} else if img != nil {
						if thumbsErr := img.GenerateThumbnails(imp.thumbPath(), false); thumbsErr != nil {
							log.Warnf("import: failed to generate thumbnails for %s (%s)", clean.Log(img.RootRelName()), thumbsErr.Error())
						}

						img.SetRelatedMain(related.Main)
						related.Files = append(related.Files, img)
					}
				}
			}

			done := make(map[string]bool)
			ind := imp.index
			photoUID := ""
			archived := false

			if related.Main != nil {
				main := related.Main

				// Enforce file size and resolution limits.
				if _, limitErr := main.ExceedsBytes(o.ByteLimit); limitErr != nil {
					log.Warnf("import: %s", limitErr)
					continue
				} else if _, limitErr = main.ExceedsResolution(o.ResolutionLimit); limitErr != nil {
					log.Warnf("import: %s", limitErr)
					continue
				}

				// Index main MediaFile.
				main.SetRelatedMain(main)
				res := ind.UserMediaFile(main, o, relatedOriginalNames[main.FileName()], "", opt.UID)

				// Log result.
				log.Infof("import: %s main %s file %s", res, main.FileType(), clean.Log(main.RootRelName()))
				done[main.FileName()] = true

				// Related files of a new main file are added even if its photo is archived, as it was restored from a backup.
				if res.Status == IndexAdded {
					o.SkipArchived = false
				}

				switch {
				case !res.Success():
					// Skip importing related files if the main file was not indexed successfully.
					continue
				case res.Archived():
					// Related files of an archived photo are found by its UID, and skipped like the main file.
					photoUID = res.PhotoUID
					archived = true
					opt.Imported.addPhoto(photoUID, opt.Albums, true)
				case res.PhotoUID != "":
					photoUID = res.PhotoUID

					// Add photo to album if a list of albums was provided when importing.
					opt.Imported.addPhoto(photoUID, opt.Albums, true)

					if albumErr := entity.AddPhotoToUserAlbums(photoUID, opt.Albums, imp.conf.Settings().Albums.Order.Album, opt.UID); albumErr != nil {
						log.Warnf("import: %s (add picture to albums)", clean.Error(albumErr))
					}
				}
			} else {
				log.Warnf("import: no main media file found for %s, creation of a preview image may have failed", clean.Log(f.RootRelName()))
			}

			for _, file := range related.Files {
				if file == nil {
					continue
				}

				if done[file.FileName()] {
					continue
				}

				done[file.FileName()] = true

				// Skip related files whose content does not match their extension.
				if typeErr := file.CheckType(); typeErr != nil {
					log.Warnf("import: %s %s and was not indexed", clean.Log(file.RootRelName()), typeErr)
					continue
				}

				// Show warning if sidecar file exceeds size or resolution limit.
				if _, limitErr := file.ExceedsBytes(o.ByteLimit); limitErr != nil {
					log.Warnf("import: %s", limitErr)
				} else if _, limitErr = file.ExceedsResolution(o.ResolutionLimit); limitErr != nil {
					log.Warnf("import: %s", limitErr)
				}

				warnInsta360LensNotVideo("import", file)

				// Extract metadata to a JSON file with Exiftool and add it to the cached metadata, which
				// the resolution check above may already have read.
				if jsonErr := file.CreateExifToolJson(imp.convert); jsonErr != nil {
					log.Warnf("import: %s", clean.Error(jsonErr))
				}

				// Index related media file including its original filename.
				file.SetRelatedMain(related.Main)
				res := ind.UserMediaFile(file, o, relatedOriginalNames[file.FileName()], photoUID, opt.UID)

				// Save file error.
				if fileUid, fileErr := res.FileError(); fileErr != nil {
					query.SetFileError(fileUid, clean.Error(fileErr))
				}

				// Log result.
				log.Infof("import: %s related %s file %s", res, file.FileType(), clean.Log(file.RootRelName()))
			}

			// Renamed capture files are only recognized by their original names once they are indexed, so the
			// preview of the left lens is then made again from both lenses.
			if o.Convert && photoUID != "" && !archived && related.Main != nil {
				imp.updateInsta360Preview(related.Main, o, photoUID, opt.UID)
			}

			break
		}
	}
}

// mainCandidates returns the file names to index a group with, the main file first and then the other placed files
// that can be main files and that allowed accepts, each once.
func mainCandidates(main string, placed []string, allowed func(name string) bool) (result []string) {
	if main != "" {
		result = append(result, main)
	}

	for _, name := range placed {
		if name != main && media.MainFile(name) && !slices.Contains(result, name) && (allowed == nil || allowed(name)) {
			result = append(result, name)
		}
	}

	return result
}

// updateInsta360Preview replaces the preview of an imported capture's left lens with one made from both lenses.
func (imp *Import) updateInsta360Preview(main *MediaFile, o IndexOptions, photoUID, userUID string) {
	if capture := FindInsta360Capture(main); !capture.ValidPair() || capture.Left.FileName() != main.FileName() {
		return
	} else if !imp.conf.FFmpegEnabled() || !imp.convert.FFmpegAllowed(main) {
		return
	}

	img, err := imp.convert.ToImage(main, true)

	if err != nil || img == nil {
		log.Warnf("import: could not create equirectangular preview for %s (%s)", clean.Log(main.RootRelName()), clean.Error(err))
		return
	} else if thumbsErr := img.GenerateThumbnails(imp.thumbPath(), false); thumbsErr != nil {
		log.Warnf("import: failed to generate thumbnails for %s (%s)", clean.Log(img.RootRelName()), thumbsErr.Error())
	}

	img.SetRelatedMain(main)
	res := imp.index.UserMediaFile(img, o, "", photoUID, userUID)
	log.Infof("import: %s related %s file %s", res, img.FileType(), clean.Log(img.RootRelName()))
}

// placedOutside returns the files with the given names that are not part of a group but may be, as for
// MediaFile.RelatedFiles in originals.
func placedOutside(related RelatedFiles, names []string) (result MediaFiles) {
	have := fileNameSet(related.Files)

	for _, name := range names {
		if have[name] {
			continue
		}

		have[name] = true

		if f, err := NewMediaFile(name); err == nil && relatedFileAllowed(f, true) {
			result = append(result, f)
		}
	}

	return result
}

// fileNameSet returns the names of the files.
func fileNameSet(files MediaFiles) map[string]bool {
	result := make(map[string]bool, len(files))

	for _, f := range files {
		if f != nil {
			result[f.FileName()] = true
		}
	}

	return result
}
