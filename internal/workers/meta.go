package workers

import (
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/pkg/clean"
)

// metaPageSize is the number of photos the metadata worker loads at once.
var metaPageSize = 1000

// Meta represents a background index and metadata optimization worker.
type Meta struct {
	conf  *config.Config
	actor activity.Actor
}

// NewMeta returns a new Meta worker.
func NewMeta(conf *config.Config) *Meta {
	return &Meta{conf: conf, actor: activity.Actor{Source: activity.SourceWorker}}
}

// SetActor sets who has started the worker, to record merged pictures.
func (w *Meta) SetActor(actor activity.Actor) *Meta {
	w.actor = actor
	return w
}

// originalsPath returns the original media files path as string.
func (w *Meta) originalsPath() string {
	return w.conf.OriginalsPath()
}

// saveSidecarYaml backs up the photo metadata to its YAML sidecar file, if enabled.
func (w *Meta) saveSidecarYaml(photo *entity.Photo, logName string) {
	if photo == nil || !w.conf.SidecarYaml() {
		return
	}

	if err := photo.SaveSidecarYaml(w.conf.OriginalsPath(), w.conf.SidecarPath()); err != nil {
		log.Errorf("index: %s in %s (save yaml sidecar)", clean.Error(err), logName)
	}
}

// Start metadata optimization routine.
func (w *Meta) Start(delay, interval time.Duration, force bool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("index: %s (worker panic)\nstack: %s", r, debug.Stack())
			log.Error(err)
		}
	}()

	// A face migration runs from another process and rewrites every marker vector, so the markers
	// this worker adds would be written in the model it is migrating away from and then blanked.
	if held := w.conf.FacesLocked(); held != "" {
		log.Infof("metadata: waiting for the %s to complete", held)
		return nil
	}

	// Its target is recorded in "options.yml" once it completes, so a marker this worker adds
	// afterwards waits for a restart rather than receiving a vector no cluster can read.
	w.conf.CheckFaceModelSuperseded()

	if err = mutex.MetaWorker.Start(); err != nil {
		return err
	}

	defer mutex.MetaWorker.Stop()

	// Notify clients about saved and merged photos, including when the run is canceled.
	events := event.NewEntityBatch("photos", event.EntityUpdated)
	defer events.Flush()
	deleted := event.NewEntityBatch("photos", event.EntityDeleted)
	defer deleted.Flush()

	// Check time when worker was last executed.
	updateIndex := force || mutex.MetaWorker.LastRun().Before(time.Now().Add(-1*entity.IndexUpdateInterval))

	// Refresh index metadata.
	log.Debugf("index: updating metadata")

	start := time.Now()
	recordMerge := photoprism.RecordPhotoMerge(w.actor, time.Time{})
	settings := w.conf.Settings()
	done := make(map[string]bool)
	lastID := uint(0)
	optimized := 0
	updateFaces := updateIndex || entity.UpdateFaces.Load()

	labelsModelShouldRun := w.conf.VisionModelShouldRun(vision.ModelTypeLabels, vision.RunNewlyIndexed)
	captionModelShouldRun := w.conf.VisionModelShouldRun(vision.ModelTypeCaption, vision.RunNewlyIndexed)
	nsfwModelShouldRun := w.conf.VisionModelShouldRun(vision.ModelTypeNsfw, vision.RunNewlyIndexed)
	detectFaces := w.conf.VisionModelShouldRun(vision.ModelTypeFace, vision.RunNewlyIndexed)

	if nsfwModelShouldRun {
		log.Debugf("index: cannot run %s model on %s", vision.ModelTypeNsfw, vision.RunNewlyIndexed)
	}

	for {
		photos, queryErr := query.PhotosMetadataUpdate(metaPageSize, lastID, delay, interval)

		if queryErr != nil {
			return queryErr
		}

		if len(photos) == 0 {
			break
		}

		for _, photo := range photos {
			if mutex.MetaWorker.Canceled() {
				return errors.New("index: metadata worker canceled")
			}

			events.FlushDue()
			deleted.FlushDue()

			if done[photo.PhotoUID] {
				continue
			}

			done[photo.PhotoUID] = true

			logName := photo.String()

			// Loading a page may be long ago, so a photo that was edited since then is left to the next run.
			if force || photo.NeedsRefresh() {
				if outdated, findErr := photo.Outdated(); findErr != nil {
					log.Errorf("index: %s in %s (check for changes)", clean.Error(findErr), logName)
					continue
				} else if outdated {
					log.Debugf("index: %s has been changed and will be checked later", logName)
					continue
				}
			}

			// Track whether any persistence happened for the current photo.
			updated := false

			generateLabels := labelsModelShouldRun && photo.ShouldGenerateLabels(false)
			generateCaption := captionModelShouldRun && photo.ShouldGenerateCaption(entity.SrcAuto, false)

			// If configured, generate metadata for newly indexed photos using external vision services.
			if photo.IsNewlyIndexed() && (detectFaces || generateLabels || generateCaption) {
				primaryFile, fileErr := photo.PrimaryFile()

				if fileErr != nil {
					log.Debugf("index: photo %s has invalid primary file (%s)", logName, clean.Error(fileErr))
				} else {
					fileName := photoprism.FileName(primaryFile.FileRoot, primaryFile.FileName)

					// Load original media file.
					mediaFile, mediaErr := photoprism.NewMediaFile(fileName)

					if mediaErr != nil || mediaFile == nil || !mediaFile.Ok() {
						if mediaErr != nil {
							log.Debugf("index: could not open primary file %s (generate metadata)", clean.Error(mediaErr))
						}
					} else {
						// Record whether any in-memory metadata changed before saving.
						changed := false

						// Detect faces.
						if detectFaces {
							if markers := primaryFile.Markers(); markers == nil {
								log.Errorf("index: failed loading markers for %s", logName)
							} else {
								expected := markers.DetectedFaceCount()
								faces, detectErr := photoprism.DetectFaces(mediaFile, expected)

								if detectErr != nil {
									log.Debugf("vision: %s in %s (detect faces)", detectErr, clean.Log(mediaFile.BaseName()))
								} else if saved, count, applyErr := photoprism.ApplyDetectedFaces(mediaFile, primaryFile, faces); applyErr != nil {
									log.Warnf("index: %s in %s (save faces)", clean.Error(applyErr), logName)
								} else if saved {
									photo.PhotoFaces = count
									updateFaces = true
									changed = true
								}
							}
						}

						// Generate photo labels if needed.
						if generateLabels {
							if labels := mediaFile.GenerateLabels(entity.SrcAuto); len(labels) > 0 {
								if flag, write := labelsPrivateFlag(w.conf, photo.PhotoPrivate, labels); write {
									photo.PhotoPrivate = flag
									log.Infof("vision: changed private flag of %s to %t (labels)", logName, photo.PhotoPrivate)
								}
								photo.AddLabels(labels)
								changed = true
							}
						}

						// Generate photo caption if needed.
						if generateCaption {
							if caption, captionErr := mediaFile.GenerateCaption(entity.SrcAuto); captionErr != nil {
								log.Debugf("index: failed to generate caption for %s (%s)", logName, clean.Error(captionErr))
							} else if text := strings.TrimSpace(caption.Text); text != "" {
								photo.SetCaption(text, caption.Source)
								if updateErr := photo.UpdateCaptionLabels(); updateErr != nil {
									log.Warnf("index: failed to update caption labels for %s (%s)", logName, clean.Error(updateErr))
								}
								changed = true
							}
						}

						// Persist the derived metadata updates (title, label counts) once per photo.
						if changed {
							if saveErr := photo.SaveVision(); saveErr == nil {
								updated = true

								// Back up the vision metadata as well, so deferred labels, captions,
								// and faces do not stay missing from the sidecar until a full rescan.
								w.saveSidecarYaml(photo, logName)
							}
						}
					}
				}

			}

			saved, merged, optimizeErr := photo.Optimize(settings.StackMeta(), settings.StackUUID(), settings.Features.Estimates, force, recordMerge)

			if optimizeErr != nil {
				log.Errorf("index: %s in optimization worker", optimizeErr)
			} else if saved {
				updated = true
				log.Debugf("index: updated photo %s", logName)
			}

			if updated {
				optimized++
			}

			// A stack merge moves files to the photo that remains, even if its own row did not change.
			if (updated || len(merged) > 0) && !photo.DeletedAt.Valid {
				events.Add(photo.PhotoUID)
			}

			for _, p := range merged {
				if p != nil {
					done[p.PhotoUID] = true
					deleted.Add(p.PhotoUID)
				}
			}
		}

		if mutex.MetaWorker.Canceled() {
			return errors.New("index: metadata worker canceled")
		}

		// Pages follow the photo IDs, so that a run visits each photo only once, even if it could not be checked.
		if len(photos) < metaPageSize {
			break
		}

		lastID = photos[len(photos)-1].ID
	}

	// Publish the last batches before face recognition and the index updates, which can take minutes.
	events.Flush()
	deleted.Flush()

	if optimized > 0 {
		log.Infof("index: updated %s [%s]", english.Plural(optimized, "photo", "photos"), time.Since(start))
		updateIndex = true
	}

	// Perform face recognition.
	if updateFaces {
		log.Debugf("index: running face recognition")
		if faces := photoprism.NewFaces(w.conf); faces.Disabled() {
			log.Debugf("index: skipping face recognition")
		} else if facesErr := faces.Start(photoprism.FacesOptions{}); facesErr != nil {
			log.Warn(facesErr)
		}
	}

	// Only update index if necessary.
	if updateIndex {
		// Set photo quality scores to -1 if files are missing.
		if err = query.FlagHiddenPhotos(); err != nil {
			log.Warnf("index: %s in optimization worker", err)
		}

		// Run moments worker.
		if moments := photoprism.NewMoments(w.conf); moments == nil {
			log.Errorf("index: failed to update moments")
		} else if err = moments.Start(); err != nil {
			log.Warnf("moments: %s in optimization worker", err)
		}

		// Update precalculated photo and file counts.
		if err = entity.UpdateCounts(); err != nil {
			log.Warnf("index: %s in optimization worker", err)
		}

		// Update album, subject, and label cover thumbs.
		if err = query.UpdateCovers(); err != nil {
			log.Warnf("index: %s in optimization worker", err)
		}
	}

	return nil
}
