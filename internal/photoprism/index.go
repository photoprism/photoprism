package photoprism

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"github.com/karrick/godirwalk"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/media"
)

// Index coordinates filesystem scans, metadata extraction, and database updates for originals.
type Index struct {
	conf      *config.Config
	convert   *Convert
	files     *Files
	photos    *Photos
	lastRun   time.Time
	lastFound int
}

// NewIndex returns a new indexer and expects its dependencies as arguments.
func NewIndex(conf *config.Config, convert *Convert, files *Files, photos *Photos) *Index {
	if conf == nil {
		log.Errorf("index: config is not set")
		return nil
	}

	// Create new indexer instance.
	i := &Index{
		conf:    conf,
		convert: convert,
		files:   files,
		photos:  photos,
	}

	return i
}

func (ind *Index) originalsPath() string {
	return ind.conf.OriginalsPath()
}

func (ind *Index) thumbPath() string {
	return ind.conf.ThumbCachePath()
}

// forgetReplacedPreview evicts a sidecar preview rewritten by a forced conversion from the file cache,
// so the same run indexes it even if its whole-second time is unchanged.
func (ind *Index) forgetReplacedPreview(img *MediaFile) {
	if img != nil && img.InSidecar() {
		ind.files.Remove(img.RootRelName(), img.Root())
	}
}

// Cancel stops the current indexing operation.
func (ind *Index) Cancel() {
	mutex.IndexWorker.Cancel()
}

// storageLow reports whether the storage path is too full to start or continue an index run.
func (ind *Index) storageLow() bool {
	_, low, err := ind.conf.StorageLow()

	if err != nil || !low {
		return false
	}

	// Do not leak server internals like the size of the storage volume.
	log.Errorf("index: available storage is below the minimum threshold")
	event.ErrorMsg(i18n.ErrInsufficientStorage)
	return true
}

// abortInsufficientStorage logs the insufficient-storage cause once and cancels the run so the
// directory walk stops, instead of failing every remaining file with a generic preview error.
// It is called from worker goroutines when a write leaf reports status.ErrInsufficientStorage.
func (ind *Index) abortInsufficientStorage() {
	if mutex.IndexWorker.Canceled() {
		return
	}

	log.Errorf("index: available storage is below the minimum threshold")
	event.ErrorMsg(i18n.ErrInsufficientStorage)
	ind.Cancel()
}

// ErrFaceMigration is matched by the errors Index.Run and Import.Run return when they hold off for
// a face migration, so a caller can tell that wait apart from any other reason a run did not start.
var ErrFaceMigration = errors.New("waiting for the face migration to complete")

// ErrIndexBusy is returned by Index.Run when indexing has to wait for a face migration to complete.
var ErrIndexBusy = fmt.Errorf("index %w", ErrFaceMigration)

// Start indexes media files in the originals folder according to the provided options.
// It streams work to worker goroutines, updates duplicate caches, and returns both
// the set of processed paths and the number of files that were changed.
func (ind *Index) Start(o IndexOptions) (found fs.Done, updated int) {
	found, updated, _ = ind.Run(o)
	return found, updated
}

// Run indexes like Start and returns ErrIndexBusy if it did not run because a face migration
// holds the lock, which a caller that has to answer for the result can report.
func (ind *Index) Run(o IndexOptions) (found fs.Done, updated int, runErr error) {
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("index: %s (panic)\nstack: %s", r, debug.Stack())
		}
	}()

	found = make(fs.Done)

	if ind.conf == nil {
		log.Errorf("index: config is not set")
		return found, updated, nil
	}

	// Checked here rather than per caller, so the API, the CLI and the workers all inherit it.
	// A marker this run adds is written in the model the migration is moving away from, and the
	// finalize compares the identity set against a snapshot - a new named marker rolls it back.
	if held := ind.conf.FacesLocked(); held != "" {
		log.Infof("index: waiting for the %s to complete", held)
		return found, updated, ErrIndexBusy
	}

	// Indexing continues after it completed, but its target is recorded in "options.yml" and not
	// loaded here, so the markers this run adds wait for a restart to receive their vectors.
	ind.conf.CheckFaceModelSuperseded()

	originalsPath := ind.originalsPath()
	optionsPath, resolveErr := ResolveIndexPath(originalsPath, o.Path)

	if resolveErr != nil {
		event.Error(fmt.Sprintf("index: %s", clean.Error(resolveErr)))
		return found, updated, nil
	}

	if !fs.PathExists(optionsPath) {
		event.Error(fmt.Sprintf("index: directory %s not found", clean.Log(displayFolder(optionsPath, originalsPath))))
		return found, updated, nil
	} else if fs.DirIsEmpty(originalsPath) {
		event.InfoMsg(i18n.ErrOriginalsEmpty)
		return found, updated, nil
	}

	// Reset the cached disk usage so a freshly freed disk is detected immediately.
	disk.FlushFree()

	if ind.storageLow() {
		return found, updated, nil
	}

	if err := mutex.IndexWorker.Start(); err != nil {
		event.Warn(fmt.Sprintf("index: %s", err.Error()))
		return found, updated, nil
	}

	defer mutex.IndexWorker.Stop()
	defer flushUnportable("index")
	defer flushSkipped()

	jobs := make(chan IndexJob)

	// Start a fixed number of goroutines to index files.
	var wg sync.WaitGroup
	var numWorkers = ind.conf.IndexWorkers()
	wg.Add(numWorkers)
	for range numWorkers {
		go func() {
			IndexWorker(jobs) // HLc
			wg.Done()
		}()
	}

	if err := ind.files.Init(); err != nil {
		log.Errorf("index: %s", clean.Error(err))
	}

	defer ind.files.Done()

	// Cache photo labels to reduce number of database queries.
	if o.FacesOnly {
		// Skip labels cache warmup if only faces are indexed.
	} else if err := entity.CachePhotoLabels(); err != nil {
		log.Warnf("index: %s (cache photo labels)", err)
	}

	skipRaw := ind.conf.DisableRaw()
	ignore := fs.NewIgnoreList(fs.PPIgnoreFilename, true, false)

	if err := ignore.Path(originalsPath); err != nil {
		log.Infof("index: %s", err)
	}

	ignore.Log = func(fileName string) {
		log.Infof(`index: ignored "%s"`, clean.Log(fs.RelName(fileName, originalsPath)))
	}

	// enqueueRelated queues unprocessed related files as one indexing job.
	enqueueRelated := func(mf *MediaFile) {
		related, relErr := mf.RelatedFiles(ind.conf.Settings().StackSequences())

		if relErr != nil {
			log.Warnf("index: %s", relErr)
			return
		}

		// Related files whose names are not portable are not indexed.
		related = PortableRelated(related, mf, func(f *MediaFile) {
			o.FaceRegeneration.addSkipped(f.FileName())
			warnUnportable("index", entity.RootOriginals, f.RootRelName(), "index it")
		})

		// Main media file is required to proceed.
		if related.Main == nil {
			return
		}

		var files MediaFiles
		skip := false

		// Check related files.
		for _, f := range related.Files {
			if found[f.FileName()].Processed() {
				// Ignore already processed files.
				continue
			} else {
				fileSize, limitErr := f.ExceedsBytes(o.ByteLimit)

				switch {
				case fileSize == 0 || ind.files.Indexed(f.RootRelName(), f.Root(), f.ModTime(), o.Rescan):
					// Flag file as found but not processed.
					found[f.FileName()] = fs.Found
					continue
				case limitErr == nil:
					// Add to file list.
					files = append(files, f)
				case related.Main.FileName() != f.FileName():
					// Sidecar file is too large, ignore.
					log.Infof("index: %s", limitErr)
				default:
					// Main file is too large, skip all.
					warnSkipped(f.FileName(), fmt.Errorf("index: %w", limitErr))
					skip = true
				}
			}

			found[f.FileName()] = fs.Processed
		}

		found[mf.FileName()] = fs.Processed

		// Skip if main file is too large or there are no files left to index.
		if skip || len(files) == 0 {
			return
		}

		updated += len(files)
		related.Files = files

		jobs <- IndexJob{
			FileName: mf.FileName(),
			Related:  related,
			IndexOpt: o,
			Ind:      ind,
		}
	}

	changedXmpMainFiles := make(map[string]struct{})

	err := godirwalk.Walk(optionsPath, &godirwalk.Options{
		ErrorCallback: func(fileName string, err error) godirwalk.ErrorAction {
			if errors.Is(err, status.ErrCanceled) || errors.Is(err, status.ErrInsufficientStorage) {
				return godirwalk.Halt
			}

			return godirwalk.SkipNode
		},
		Callback: func(fileName string, info *godirwalk.Dirent) error {
			defer func() {
				if r := recover(); r != nil {
					log.Errorf("index: %s (panic)\nstack: %s", r, debug.Stack())
				}
			}()

			if mutex.IndexWorker.Canceled() {
				return status.ErrCanceled
			}

			// Stop the walk if storage drops below the threshold mid-scan.
			if ind.storageLow() {
				ind.Cancel()
				return status.ErrInsufficientStorage
			}

			isDir, _ := info.IsDirOrSymlinkToDir()
			isSymlink := info.IsSymlink()
			relName := fs.RelName(fileName, originalsPath)

			wasFound := found[fileName].Exists()

			// Skip directories and known files.
			if skip, result := fs.SkipWalk(fileName, isDir, isSymlink, found, ignore); skip {
				// A regeneration reports what the index was set to skip rather than failing on it.
				if !wasFound && !isDir && media.MainFile(fileName) {
					o.FaceRegeneration.addSkipped(fileName)
				} else if !wasFound && errors.Is(result, filepath.SkipDir) {
					o.FaceRegeneration.addSkippedDir(fileName)
				}

				if !isDir {
					return result
				}

				if !errors.Is(result, filepath.SkipDir) {
					// A folder whose name is not portable is skipped with its contents, and not recorded as walked,
					// so a folder reached under another name is still indexed under that name.
					if p := skipUnportableDir(found, fileName, relName, isSymlink); p != "" {
						if !wasFound {
							o.FaceRegeneration.addSkippedDir(fileName)
						}

						warnUnportable("index", entity.RootOriginals, p, "index it")
						return filepath.SkipDir
					}

					folder := entity.NewFolder(entity.RootOriginals, relName, fs.ModTime(fileName))

					if _, created, err := entity.FirstOrCreateFolder(&folder); err == nil && created && folder.Path != "" {
						log.Infof("index: added folder /%s", clean.Log(folder.Path))
					}
				}

				event.Publish("index.folder", event.Data{
					"uid":      o.UID,
					"filePath": relName,
				})

				return result
			}

			// A file whose name is not portable is skipped.
			if !clean.PortableName(filepath.Base(fileName)) {
				if !wasFound {
					o.FaceRegeneration.addSkipped(fileName)
				}

				warnUnportable("index", entity.RootOriginals, relName, "index it")
				return nil
			}

			found[fileName] = fs.Found

			// Defer changed XMP sidecars until all main files have been visited. On a forced
			// rescan every main file is reindexed and re-reads its sidecar, so the per-sidecar
			// stat and main-file lookup are skipped here to avoid redundant work at scale.
			if fs.FileType(fileName) == fs.SidecarXMP {
				if !o.Rescan && !ind.files.Indexed(relName, entity.RootOriginals, fs.ModTime(fileName), o.Rescan) {
					if mainRel := ind.mainForSidecar(relName); mainRel != "" {
						changedXmpMainFiles[mainRel] = struct{}{}
					}
				}

				return nil
			}

			// A new LRV proxy queues the video it belongs to, since it is only indexed with that video.
			if fs.FileType(fileName) == fs.VideoLrv {
				if !ind.files.Indexed(relName, entity.RootOriginals, fs.ModTime(fileName), o.Rescan) {
					if proxy, proxyErr := NewMediaFile(fileName); proxyErr == nil {
						if partnerName := insta360ProxyPartner(proxy); partnerName != "" && !ignore.Ignore(partnerName) {
							if partner, partnerErr := NewMediaFile(partnerName); partnerErr == nil {
								enqueueRelated(partner)
							}
						}
					}
				}

				return nil
			}

			if !media.MainFile(fileName) {
				return nil
			}

			var mf *MediaFile
			var err error
			if isSymlink {
				mf, err = NewMediaFile(fileName)
			} else {
				// If the file found while scanning is not a symlink we can
				// skip resolving the fileName, which is resource intensive.
				mf, err = NewMediaFileSkipResolve(fileName, fileName)
			}

			// Check if file exists and is not empty.
			if err != nil {
				log.Warnf("index: %s", clean.Error(err))
				return nil
			} else if mf.Empty() {
				return nil
			}

			// Skip already indexed?
			if ind.files.Indexed(relName, entity.RootOriginals, mf.modTime, o.Rescan) {
				return nil
			}

			// Skip RAW image?
			if mf.IsRaw() && skipRaw {
				log.Infof("index: skipped raw %s", clean.Log(mf.RootRelName()))
				o.FaceRegeneration.addSkipped(fileName)
				return nil
			}

			// Skip files if the filename extension does not match their mime type,
			// see https://github.com/photoprism/photoprism/issues/3518 for details.
			if typeErr := mf.CheckType(); typeErr != nil {
				warnSkipped(fileName, fmt.Errorf("index: skipped %s because it %w", clean.Log(mf.RootRelName()), typeErr))
				return nil
			}

			// Create JSON sidecar file, if needed.
			if err = mf.CreateExifToolJson(ind.convert); err != nil {
				log.Warnf("index: %s", err)
			}

			enqueueRelated(mf)

			return nil
		},
		Unsorted:            false,
		FollowSymbolicLinks: true,
	})

	// Queue sidecar-triggered jobs only after a complete, successful walk.
	if err == nil && !mutex.IndexWorker.Canceled() {
		mainFiles := make([]string, 0, len(changedXmpMainFiles))

		for mainRel := range changedXmpMainFiles {
			mainFiles = append(mainFiles, mainRel)
		}

		sort.Strings(mainFiles)

		for _, mainRel := range mainFiles {
			if mutex.IndexWorker.Canceled() {
				break
			}

			mainAbs := filepath.Join(originalsPath, mainRel)

			if found[mainAbs].Processed() {
				continue
			}

			if mf, mediaErr := NewMediaFile(mainAbs); mediaErr == nil {
				enqueueRelated(mf)
			}
		}
	}

	close(jobs)
	wg.Wait()

	logWalkResult("index", err)

	if o.Rescan && !o.FacesOnly {
		if reconciled, reconcileErr := entity.ReconcileOriginalsFolderAlbums(o.Path); reconcileErr != nil {
			log.Warnf("index: %s (reconcile folder albums)", reconcileErr)
		} else if reconciled > 0 {
			log.Debugf("index: reconciled %d folder albums", reconciled)
		}
	}

	if updated > 0 {
		event.Publish("index.updating", event.Data{
			"uid":  o.UID,
			"step": "faces",
		})

		// Run face recognition if enabled.
		if w := NewFaces(ind.conf); w.Disabled() {
			log.Debugf("index: skipping face recognition")
		} else if err := w.Start(FacesOptionsDefault()); err != nil {
			log.Errorf("index: %s", err)
		}

		event.Publish("index.updating", event.Data{
			"uid":  o.UID,
			"step": "counts",
		})

		// Update precalculated photo and file counts.
		if err = entity.UpdateCounts(); err != nil {
			log.Warnf("index: %s (update counts)", err)
		}
	} else {
		log.Infof("index: found no new or modified files")
	}

	config.FlushUsageCache()
	entity.FlushPhotoLabelCache()
	runtime.GC()

	ind.lastRun = entity.Now()
	ind.lastFound = len(found)

	return found, updated, nil
}

// LastRun returns the time when the index was last updated and how many files were found.
func (ind *Index) LastRun() (lastRun time.Time, lastFound int) {
	return ind.lastRun, ind.lastFound
}

// FileName indexes a single file and returns the result.
func (ind *Index) FileName(fileName string, o IndexOptions) (result IndexResult) {
	file, err := NewMediaFile(fileName)

	if err != nil {
		result.Err = err
		result.Status = IndexFailed

		return result
	} else if file.Empty() {
		result.Status = IndexSkipped

		return result
	}

	related, err := file.RelatedFiles(false)

	if err != nil {
		result.Err = err
		result.Status = IndexFailed

		return result
	}

	// Related files whose names are not portable are not indexed with the file.
	if related = PortableSiblings(related, file, func(f *MediaFile) {
		if p := clean.UnportablePath(filepath.ToSlash(f.RootRelName())); p != "" {
			warnUnportable("index", entity.RootOriginals, p, "index it")
		}
	}); related.Main == nil {
		result.Err = fmt.Errorf("index: found no supported main file for %s", clean.Log(file.RootRelName()))
		result.Status = IndexFailed

		return result
	}

	return IndexRelated(related, ind, o)
}
