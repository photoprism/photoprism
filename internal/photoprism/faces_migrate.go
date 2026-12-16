package photoprism

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/dustin/go-humanize/english"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/txt"
)

const facesMigrateBatchSize = 100

// facesMigrateThumbSample is how many of the library's files the plan stats renditions for when it
// measures what the thumbnail cache holds. Large enough that one unrendered file cannot decide it,
// small enough to stay a rounding error beside the counting queries beside it.
const facesMigrateThumbSample = 50

// facesMigrateThumbLimit bounds the rendition a migration renders for a crop.
//
// Measured on the reference library: 83 % of the displacement between Fit1920 and the original is
// recovered by 2560 and under 0.02 remains beyond 4096, so a wider rendition buys a face nothing.
// It would also outlive the run: indexing skips a size above the configured limit, "photoprism
// thumbs" never refreshes one, and nothing purges it by size.
const facesMigrateThumbLimit = thumb.Fit4096

// facesMigrateMaxFailureRatio bounds the share of attempted markers that may lose a vector the
// library could have used, before the destructive finalize is refused. Only markers clearing both
// clustering bars count: counting the rest made a detector that re-finds fewer weak faces look
// like a storage outage, which refused two of three real libraries.
const facesMigrateMaxFailureRatio = 0.1

// FacesMigrateOptions controls a face embedding migration.
type FacesMigrateOptions struct {
	Target    string
	DryRun    bool
	Force     bool
	BatchSize int

	// Plan carries a summary the caller already computed, so a command that reports the
	// scope before prompting does not run the counting queries a second time. It is
	// revalidated rather than trusted.
	Plan *FacesMigratePlan
}

// FacesMigratePlan summarizes the work required for a target embedding model.
type FacesMigratePlan struct {
	Target          string
	Markers         query.FaceMigrationMarkerCounts
	MarkerModels    []query.MarkerEmbeddingModelCount
	FaceModels      []query.EmbeddingModelCount
	Subjects        int
	AssignedMarkers int

	// LowQualitySamples counts assignments too small or too poorly scored to seed a
	// replacement centroid. They keep their person; they just cannot define one.
	LowQualitySamples int

	// RecropMarkers counts markers already on the target model whose crop another detector placed,
	// that record none, or whose sample extent was never measured. Reported apart from stale
	// markers because they lose nothing if the re-embedding fails.
	RecropMarkers int

	// OriginalsUnavailable reports that the originals root cannot be read, which is what an
	// unmounted volume looks like. The counting queries cannot see it, so a plan would otherwise
	// be reported as clean, while only files with a cached rendition can be re-embedded.
	OriginalsUnavailable bool

	// CropCoverage reports how many markers the pre-generated thumbnails can supply a full-detail
	// crop for. A crop is taken from a cached rendition, never from the original, so a library can
	// be embedded from upscaled pixels while the detail sits on the same disk.
	CropCoverage query.FaceMigrationCropCounts

	// ThumbSize is the widest rendition the library already holds, measured rather than derived
	// from the configured limit, which writes no rendition for a file that is already indexed.
	ThumbSize thumb.Size
}

// FacesMigrateResult summarizes a completed face embedding migration.
type FacesMigrateResult struct {
	Target   string
	Migrated int
	Skipped  int
	Retained int
	Failed   int

	// Unreadable counts the failed markers whose file could not be read, as distinct from the
	// ones the detector simply did not find again. The two need different responses, and a
	// message that names neither sends a diagnosis toward the filesystem.
	Unreadable int

	// AttemptedClusterable and FailedClusterable count the markers that cleared both clustering
	// bars, which is the population the finalize guard measures. Both sides have to come from it,
	// or the ratio compares a subset against a total and a library where little is clusterable
	// can never reach the bound however completely the run failed.
	AttemptedClusterable int
	FailedClusterable    int

	// SkippedClusterable counts the skipped markers that clear both bars, which the guard counts as
	// successes, and FoundClusterable the attempts that cleared them before any was saved. ReadErrors
	// and EmbedErrors count the failed markers whose source could not be read or whose detected face
	// or read crop could not be embedded, and FaultsClusterable those of both that clear the bars.
	SkippedClusterable int
	FoundClusterable   int
	ReadErrors         int
	EmbedErrors        int
	FaultsClusterable  int

	// SkippedUnmatched counts the skipped markers no cluster holds when the target cannot share the
	// configured model's clusters, which makes them regenerated by an earlier run of this migration.
	SkippedUnmatched int

	// FailedNamed and FailedManual count the lost markers that carried a person assignment, and
	// those with a manual source. They overlap rather than nest: ClearSubject blanks subj_uid and
	// sets subj_src to the source of the clearing, so a marker somebody named and later un-named
	// is manual with no subject. Attrition among markers nobody touched is a cleanup on a library
	// an unreliable detector indexed; both of these are human effort, and only they judge a floor.
	FailedNamed  int
	FailedManual int

	// LiftedRejections counts the markers whose name a person had removed under the previous model,
	// which the new one may recognize again.
	LiftedRejections int

	// RenderedThumbs counts the renditions the run had to render because the cache held none wide
	// enough for a file's crops, which is what it does instead of embedding from upscaled pixels.
	// FailedThumbs counts the files it could not write one for, whose crops were upscaled after
	// all - a storage fault rather than a property of the library, and the one part of this that
	// nothing in the resulting vectors records.
	RenderedThumbs int
	FailedThumbs   int

	// ModelRecorded reports whether this run finalized and saved the target as the configured model,
	// which is what a running instance has to be restarted to load.
	ModelRecorded bool

	// UnalignedCrops counts the markers an aligned model embedded from a plain box crop, whether
	// the landmarks did not fit its template or the source could not be decoded. Only failures
	// log, and at debug level, so without this the rate is unobservable on an ordinary run.
	UnalignedCrops int

	Unlinked          int
	Invalid           int
	DetectedFiles     int
	PreservedSubjects int
	PreservedMarkers  int
	HiddenClusters    int
	RebuiltSubjects   int
	ExcludedMarkers   int
	LowQualityMarkers int
	AttentionSubjects int
}

// FacesMigrateIncompleteError reports a migration that completed but lost something the library
// could have used, which is what makes the exit status non-zero.
type FacesMigrateIncompleteError struct {
	Failed      int
	Clusterable int
	Unreadable  int
	EmbedErrors int
}

// Error returns the incomplete migration error message.
//
// It names what was actually lost rather than the total. A marker the detector no longer finds is
// the ordinary outcome for a library indexed by an earlier one, and reporting that as a fault
// tells an operator to fix something that is not broken.
func (e *FacesMigrateIncompleteError) Error() string {
	// A face that was found and could not be embedded is a fault of the run, not a face that is
	// gone, and running the migration again regenerates its vector.
	verb, faults := "re-detected", ""

	if e.EmbedErrors > 0 {
		verb = "regenerated"
		faults = fmt.Sprintf("; %d lost marker(s) were found but could not be embedded, which running the migration again can regenerate", e.EmbedErrors)
	}

	switch {
	case e.Unreadable > 0 && e.Clusterable > 0:
		return fmt.Sprintf("faces: migration applied; %d marker(s) that clear the clustering "+
			"thresholds lost their vector, and %d marker(s) could not be re-embedded because their file "+
			"is missing or unreadable%s", e.Clusterable, e.Unreadable, faults)
	case e.Unreadable > 0:
		return fmt.Sprintf("faces: migration applied; %d marker(s) could not be re-embedded "+
			"because their file is missing or unreadable%s", e.Unreadable, faults)
	case e.Clusterable > 0:
		return fmt.Sprintf("faces: migration applied; %d marker(s) that clear the clustering "+
			"thresholds could not be %s and lost their vector%s", e.Clusterable, verb, faults)
	default:
		// Below the clustering bars, so the ratio guard never saw them - but a third of a library
		// can sit here, and an exit status of zero would report that as a clean run.
		return fmt.Sprintf("faces: migration applied; %d marker(s) could not be %s "+
			"and lost their vector, none of which clears the clustering thresholds%s", e.Failed, verb, faults)
	}
}

// FacesMigrateAbortedError reports a migration that was refused before clusters were replaced.
// Unmatched counts the regenerated markers no cluster holds, including those of earlier runs.
type FacesMigrateAbortedError struct {
	Unmatched   int
	Failed      int
	Unreadable  int
	ReadErrors  int
	EmbedErrors int
	Reason      string
}

// Error returns the aborted migration error message.
//
// It names what the runs already committed, since embeddings are checkpointed per file, and what a
// re-run can change for each kind of failure, without claiming the decision itself stays the same.
func (e *FacesMigrateAbortedError) Error() string {
	deleted := max(e.Unreadable-e.ReadErrors, 0)
	recurring := max(e.Failed-e.Unreadable-e.EmbedErrors, 0)

	var next []string

	if faults := e.ReadErrors + e.EmbedErrors; faults > 0 {
		next = append(next, fmt.Sprintf("%d marker(s) that could not be read or embedded may succeed once the cause is fixed", faults))
	}

	if deleted > 0 {
		next = append(next, fmt.Sprintf("%d marker(s) of files the index no longer lists may succeed once those files are restored and indexed", deleted))
	}

	if recurring > 0 {
		next = append(next, fmt.Sprintf("%d marker(s) whose face was not found again fail again with the same configuration", recurring))
	}

	if len(next) > 0 {
		next = []string{" " + txt.UpperFirst(strings.Join(next, "; ")) + "."}
	}

	return fmt.Sprintf("faces: refused to finalize the migration because %s; clusters were not replaced, "+
		"but %d regenerated marker(s) stay unmatched until the migration completes.%s Use --force to finalize "+
		"anyway, which keeps every person and assignment and removes only the vectors that could not be "+
		"regenerated", e.Reason, e.Unmatched, strings.Join(next, ""))
}

// FacesMigrateSettingError reports a completed migration whose model could not be recorded.
type FacesMigrateSettingError struct {
	Target string
	Cause  error
}

// Error returns the unrecorded migration error message.
//
// The vectors are the target's from here on, so an instance that starts again with the previous
// model hides the whole library from matching. Naming the file is what makes that recoverable
// without running the migration a second time.
func (e *FacesMigrateSettingError) Error() string {
	return fmt.Sprintf("faces: migrated to %s, but %s; set FaceModel: %s in options.yml before "+
		"starting again, or the library stays hidden from matching", e.Target, e.Cause, e.Target)
}

// Unwrap returns the error that prevented the setting from being saved.
func (e *FacesMigrateSettingError) Unwrap() error {
	return e.Cause
}

// FacesMigrateRerunError reports a migration whose finalize was rolled back after markers
// had already been regenerated, which leaves the library between two models. Unmatched counts
// the regenerated markers no cluster holds, including those of earlier runs.
type FacesMigrateRerunError struct {
	Unmatched int
	Cause     error
}

// Error returns the rolled-back migration error message.
//
// The rollback itself is the safe outcome, so the message is about the state it leaves:
// the clusters are the old model's and some markers are the new one's, and only another
// run reconciles them.
func (e *FacesMigrateRerunError) Error() string {
	return fmt.Sprintf("faces: %s, so replacing the clusters was rolled back and nothing was lost; "+
		"%d regenerated marker(s) stay unmatched until the migration is run again",
		e.Cause, e.Unmatched)
}

// Unwrap returns the error that caused the rollback.
func (e *FacesMigrateRerunError) Unwrap() error {
	return e.Cause
}

// finalizeRefused reports why a migration must not be finalized, or "" when it may proceed.
// Attempting nothing is not a failure, or an already migrated library could never finish. Markers
// already on the target count as successes, so a resumed run is judged like one uninterrupted run;
// markers this run could not read or embed are judged by this run alone.
func finalizeRefused(result FacesMigrateResult) string {
	attempted := result.Migrated + result.Failed

	if attempted == 0 {
		return ""
	} else if reason := faultsRefused(result); reason != "" {
		return reason
	} else if result.Migrated == 0 && result.Skipped == 0 {
		return fmt.Sprintf("none of %d marker(s) could be re-embedded%s", attempted, migrationFailureCause(result))
	}

	// A library with no clusterable markers has no such population to measure, so the bound
	// falls back to every marker rather than passing by default - which is also what stops
	// FACE_CLUSTER_SIZE or FACE_CLUSTER_SCORE from switching the guard off.
	if of := result.AttemptedClusterable + result.SkippedClusterable; of > 0 {
		return failureRatioRefused(result.FailedClusterable, of, " that clear the clustering thresholds", migrationFailureCause(result))
	}

	return failureRatioRefused(result.Failed, attempted+result.Skipped, "", migrationFailureCause(result))
}

// faultsRefused reports why the markers this run could not read or embed refuse the finalize, or ""
// when they do not. Earlier successes say nothing about a fault of this run, and the attempts are
// counted as found, so a vector the save lifts over the bars cannot hide an outage.
func faultsRefused(result FacesMigrateResult) string {
	attempted := result.Migrated + result.Failed
	faults := result.ReadErrors + result.EmbedErrors

	switch {
	case faults == 0 || attempted == 0:
		return ""
	case result.Migrated == 0:
		return fmt.Sprintf("none of %d marker(s) could be re-embedded%s", attempted, migrationFailureCause(result))
	case result.FoundClusterable > 0:
		return failureRatioRefused(result.FaultsClusterable, result.FoundClusterable,
			" that clear the clustering thresholds", faultCause(result))
	default:
		return failureRatioRefused(faults, attempted, "", faultCause(result))
	}
}

// faultCause names what the faults of a run have in common, as the end of a refusal.
func faultCause(result FacesMigrateResult) string {
	switch {
	case result.EmbedErrors == 0:
		return ", because their file is missing or unreadable"
	case result.ReadErrors == 0:
		return ", because their face could not be embedded"
	default:
		return ", because their file is missing or unreadable or their face could not be embedded"
	}
}

// failureRatioRefused returns the refusal for failed of the population that clears the bars named
// by which, ending in cause, or "" when that share is within facesMigrateMaxFailureRatio.
func failureRatioRefused(failed, of int, which, cause string) string {
	if of < 1 || float64(failed)/float64(of) <= facesMigrateMaxFailureRatio {
		return ""
	}

	return fmt.Sprintf("%d of %d marker(s)%s could not be re-embedded%s", failed, of, which, cause)
}

// migrationFailureCause names what the failures have in common, or "" when there were none.
//
// A file that cannot be read is a storage problem, a face that could not be embedded a fault of the
// run, and a face the detector declines to find again fails identically on every re-run. They ask
// for different responses, so the cause names each of them that occurred.
func migrationFailureCause(result FacesMigrateResult) string {
	if result.Failed == 0 {
		return ""
	}

	undetected := max(result.Failed-result.Unreadable-result.EmbedErrors, 0)

	var causes []string

	if undetected > 0 {
		causes = append(causes, fmt.Sprintf("%d because the detector did not find their face again", undetected))
	}

	if result.EmbedErrors > 0 {
		causes = append(causes, fmt.Sprintf("%d because their face could not be embedded", result.EmbedErrors))
	}

	if result.Unreadable > 0 {
		causes = append(causes, fmt.Sprintf("%d because their file is missing or unreadable", result.Unreadable))
	}

	// A single cause needs no count, since it covers every failure.
	if len(causes) == 1 {
		_, cause, _ := strings.Cut(causes[0], " ")
		return ", " + cause
	}

	return ", " + txt.JoinAnd(causes)
}

// migrationTarget resolves the target model and reports why it cannot be migrated to.
// Every check reads configuration rather than the index, so it is cheap enough to repeat.
func (w *Faces) migrationTarget(target string) (string, error) {
	if w == nil || w.conf == nil {
		return "", fmt.Errorf("faces: configuration not available")
	} else if w.Disabled() {
		return "", fmt.Errorf("face recognition is disabled")
	}

	target = face.NormalizeModelName(target)

	// Exactly one embedding model is officially supported, so the ordinary migration needs no
	// target and defaults to it. Any other model has to be named. An instance where embeddings
	// were switched off keeps that decision: defaulting there would turn "off" into a data
	// migration nobody asked for.
	if target == "" || target == face.ModelAuto {
		if w.conf.FaceModelSetting() == face.ModelNone {
			target = face.ModelNone
		} else {
			target = face.DefaultModelName()
		}
	}

	switch {
	case !face.KnownModelName(target) || target == face.ModelAuto:
		return "", fmt.Errorf("faces: unsupported migration model %q", target)
	case target == face.ModelNone:
		return "", fmt.Errorf("faces: cannot migrate to disabled embeddings")
	}

	// A migration is how the model is changed, so the target is not required to match what
	// is configured: it regenerates every vector in the target's space and then records it.
	if err := face.LicenseRefused(target, w.conf.Edition()); err != nil {
		return "", fmt.Errorf("faces: %s", err)
	}

	model := face.FindEmbeddingModel(target)
	if model.RequiresTensorFlow() && w.conf.DisableTensorFlow() {
		return "", fmt.Errorf("faces: embedding model %s requires TensorFlow, which is disabled", clean.Log(target))
	} else if model == nil || !model.Installed(w.conf.ModelsPath()) {
		return "", fmt.Errorf("faces: embedding model %s is not installed", clean.Log(target))
	}

	if model.Aligned() && face.ActiveEngineName() != face.EngineONNX {
		return "", fmt.Errorf("faces: migration to %s requires the ONNX face detector", clean.Log(target))
	}

	return target, nil
}

// deprecatedMigrationTarget returns the warning for a migration to a model that needs TensorFlow, or ""
// for any other target. Such a migration stays possible, since it is useful for testing.
func deprecatedMigrationTarget(target face.ModelName) string {
	if m := face.FindEmbeddingModel(target); m == nil || !m.RequiresTensorFlow() {
		return ""
	}

	return fmt.Sprintf("faces: %s is deprecated and intended for testing only, and will be removed together with TensorFlow",
		clean.Log(target))
}

// PlanMigration validates the target and returns a read-only migration summary.
func (w *Faces) PlanMigration(target string) (result FacesMigratePlan, err error) {
	target, err = w.migrationTarget(target)

	if err != nil {
		return result, err
	}

	// Planned once per command, before the prompt, so the warning is seen before anything changes.
	if warning := deprecatedMigrationTarget(target); warning != "" {
		log.Warn(warning)
	}

	result.Target = target

	if result.Markers, err = query.FaceMigrationCounts(target); err != nil {
		return result, err
	} else if result.MarkerModels, err = query.MarkerEmbeddingModels(); err != nil {
		return result, err
	} else if result.FaceModels, err = query.FaceEmbeddingModels(); err != nil {
		return result, err
	}

	identities, err := query.FaceMigrationIdentities()
	if err != nil {
		return result, err
	}

	result.Subjects, result.AssignedMarkers = faceMigrationSubjectCounts(identities)

	if result.LowQualitySamples, err = query.FaceMigrationLowQualityMarkers(target); err != nil {
		return result, err
	}

	// Only an aligned model consumes landmarks, so only there does the detector that placed them
	// decide the crop and with it the vector. A crop-based model reads stored geometry instead,
	// and is counted here only for the markers whose sample extent was never recorded.
	detectModel := ""

	if model := face.FindEmbeddingModel(target); model != nil && model.Aligned() {
		detectModel = face.ActiveDetector()
	}

	if result.RecropMarkers, err = query.FaceMigrationRecropMarkers(target, detectModel); err != nil {
		return result, err
	}

	result.OriginalsUnavailable = originalsUnavailable(w.conf.OriginalsPath())

	// Reported rather than returned: this is the only count in the plan that gates nothing, so a
	// failure to measure it must not refuse the command an operator reaches for.
	if size, coverage, coverageErr := w.migrationCropCoverage(target); coverageErr != nil {
		log.Warnf("faces: %s (check thumbnail coverage)", coverageErr)
	} else {
		result.ThumbSize, result.CropCoverage = size, coverage
	}

	return result, nil
}

// migrationThumbSize returns the widest rendition the sampled files actually hold, and the one the
// configured limit would pre-generate when there is nothing to sample.
//
// Measured rather than derived, because the crop path reads the files on disk while the limit only
// says what indexing writes: raising it without running "photoprism thumbs" would otherwise report
// coverage the crops do not have. A run renders as it goes, so a second one samples a cache the
// first partly wrote and forecasts less work - which is true rather than misleading, since that
// work is done.
func (w *Faces) migrationThumbSize(files []query.FaceMigrationSampleFile) thumb.Size {
	if w == nil || w.conf == nil || len(files) == 0 {
		return crop.WidestCachedSize()
	}

	thumbPath := w.conf.ThumbCachePath()
	widest := thumb.Size{}

	// Ascending, stopping at the first the library does not hold: the ladder is generated as a
	// whole, so a gap in it is where the cache was last written rather than one absent file.
	for _, size := range crop.UsableSizes() {
		if !thumbSizeGenerated(size, files, thumbPath) {
			break
		}

		widest = size
	}

	return widest
}

// thumbSizeGenerated reports whether the sampled files hold this rendition.
//
// Files that would not be given one anyway are left out, and that question is asked of thumb.Skip
// rather than answered here: a size the generator skips is absent from a complete cache too. A
// size no sampled file could have ends the ladder rather than extending it, since the one below it
// already holds those pictures at their own resolution. A tenth may be missing, because one file
// that failed to render must not decide this for the library.
func thumbSizeGenerated(size thumb.Size, files []query.FaceMigrationSampleFile, thumbPath string) bool {
	var checked, missing int

	for _, f := range files {
		if thumb.Skip(size, image.Rect(0, 0, f.FileWidth, f.FileHeight)) {
			continue
		}

		checked++

		if !crop.CachedSizeExists(size, f.FileHash, thumbPath) {
			missing++
		}
	}

	return checked > 0 && missing*10 <= checked
}

// migrationCropThumbSize returns the smallest rendition a migration may take a crop of the
// specified source width from, bounded by the rung it renders up to.
func migrationCropThumbSize(file *entity.File, width int) thumb.Name {
	return cropThumbSize(file.FileWidth, file.FileHeight, width, thumb.Sizes[facesMigrateThumbLimit])
}

// cacheMigrationCropThumb renders the rendition this file's markers need when the cache holds none
// wide enough, and reports whether it asked for one.
//
// A crop is taken from a cached rendition, so without this a library indexed at a smaller
// thumbnail limit is embedded from upscaled pixels while the detail sits in the original on the
// same disk - and nothing downstream can tell such a vector apart, so the remedy is to run the
// whole migration again. Rendering one file at a time here costs a decode; pre-generating the
// whole ladder to avoid it costs the storage and the hours that made operators skip it.
func (w *Faces) cacheMigrationCropThumb(file *entity.File, markers entity.Markers, cropWidth int) (rendered bool, err error) {
	// A file whose dimensions were never recorded is left as it is: which rendition would help
	// cannot be worked out from it, and the coverage report does not count it either.
	if w == nil || w.conf == nil || file == nil || file.FileHash == "" || file.FileWidth < 1 || file.FileHeight < 1 {
		return false, nil
	}

	required := markersCropSourceWidth(markers, cropWidth)
	thumbPath := w.conf.ThumbCachePath()

	if required < 1 {
		return false, nil
	}

	size := thumb.Sizes[migrationCropThumbSize(file, required)]
	want, _ := size.Fitted(file.FileWidth, file.FileHeight)

	// Against what that rendition delivers rather than against what the markers asked for: a face
	// whose original holds too little detail is at its best there, and comparing with the request
	// would re-render for it on every run.
	if want < 1 || cachedCropWidth(file.FileHash, file.FileWidth, file.FileHeight, thumbPath) >= want {
		return false, nil
	}

	fileName := ConfigFileName(w.conf, file.FileRoot, file.FileName)

	// The bytes have to be the ones the hash names, because this is the only writer that renders
	// under a hash it did not compute: a file replaced in place since indexing would be written
	// beside the detection thumbnail of the picture it replaced, and the crop taken across the two
	// describes neither. One stat, against the second full read that hashing again would cost.
	if info, statErr := os.Stat(fileName); statErr != nil {
		return false, statErr
	} else if file.FileSize > 0 && file.Changed(info.Size(), info.ModTime()) {
		log.Debugf("faces: %s was modified after indexing, so no thumbnail is rendered for it",
			clean.Log(filepath.Base(fileName)))

		return false, nil
	}

	// Under the hash the index recorded, which is where the crop path looks: rendering through a
	// media file would hash the bytes again, at the cost of a second full read per file.
	if _, err = size.FromFile(fileName, file.FileHash, thumbPath, file.FileOrientation); err != nil {
		return false, disk.AsInsufficientStorage(err, thumbPath)
	}

	return true, nil
}

// insufficientStorage reports whether the run must stop because the files quota is reached or the
// storage path is critically low on free disk space, which the thumbnail worker also refuses on.
func (w *Faces) insufficientStorage() bool {
	if w == nil || w.conf == nil || !w.conf.InsufficientStorage() {
		return false
	}

	// Do not leak server internals like the size of the storage volume.
	log.Errorf("faces: aborting the migration due to insufficient storage")
	event.ErrorMsg(i18n.ErrInsufficientStorage)

	return true
}

// useMigrationThumbSizes lifts the thumbnail size limits for the duration of a migration and
// returns the function that restores them.
//
// The on-demand limit exists because a search results page renders hundreds of thumbnails at once,
// which saturates a small server. This run has the opposite shape: at most one rendition per file,
// in a terminal, with indexing held off. Leaving the limit in force would refuse the rendition a
// crop needs and leave the operator to repeat an hour-long run instead.
func useMigrationThumbSizes() (restore func()) {
	cached, onDemand := thumb.SizeCached, thumb.SizeOnDemand

	if sizes := crop.UsableSizes(); len(sizes) > 0 {
		widest := sizes[len(sizes)-1]
		thumb.SizeOnDemand = max(thumb.SizeOnDemand, max(widest.Width, widest.Height))
	}

	return func() {
		thumb.SizeCached, thumb.SizeOnDemand = cached, onDemand
	}
}

// migrationCropCoverage reports the widest rendition the library already holds and how many of the
// crops it can supply at full detail.
//
// A forecast rather than a verdict: the run renders what the cache is missing as it reaches each
// file, so this states how much of that work is coming, and how much of the shortfall is in the
// originals instead, where no rendition helps.
func (w *Faces) migrationCropCoverage(target string) (widest thumb.Size, counts query.FaceMigrationCropCounts, err error) {
	cropWidth := embedCropWidth(target)

	sample, err := query.FaceMigrationSampleFiles(facesMigrateThumbSample)

	if err != nil {
		return widest, counts, err
	}

	widest = w.migrationThumbSize(sample)

	if cropWidth < 1 || widest.Width < 1 {
		return widest, counts, nil
	}

	counts, err = query.FaceMigrationCropCoverage(cropWidth, widest.Width, widest.Height)

	return widest, counts, err
}

// originalsUnavailable reports whether the originals root is missing or holds nothing, at the cost of
// a stat and one directory entry. It answers the case a per-file check cannot improve on: when the
// volume is not mounted only cached renditions can be cropped, and the plan is the last point at
// which that is cheap to say.
func originalsUnavailable(originalsPath string) bool {
	return !fs.PathExists(originalsPath) || fs.DirIsEmpty(originalsPath)
}

// faceMigrationSubjectCounts returns how many subjects the identities name and how many markers
// are assigned to one.
//
// Keyed by subject alone: a named marker with no subject row yet is not a person a cluster can be
// rebuilt for, and counting it would report it as needing attention moments before it exists.
func faceMigrationSubjectCounts(identities []query.FaceMigrationIdentity) (subjects, assigned int) {
	seen := make(map[string]struct{}, len(identities))

	for _, identity := range identities {
		if identity.SubjUID == "" {
			continue
		}

		seen[identity.SubjUID] = struct{}{}
		assigned++
	}

	return len(seen), assigned
}

// migratePlan reuses the caller's summary when it has one, and computes it otherwise.
//
// Only the counting queries are skipped: the target is validated either way, so a plan
// handed in from elsewhere cannot decide what gets migrated.
func (w *Faces) migratePlan(opt FacesMigrateOptions) (FacesMigratePlan, error) {
	if opt.Plan == nil {
		return w.PlanMigration(opt.Target)
	}

	target, err := w.migrationTarget(opt.Target)

	if err != nil {
		return FacesMigratePlan{}, err
	}

	if opt.Plan.Target != target {
		return FacesMigratePlan{}, fmt.Errorf("faces: migration plan targets %s, expected %s",
			clean.Log(opt.Plan.Target), clean.Log(target))
	}

	return *opt.Plan, nil
}

// Migrate regenerates face marker embeddings and rebuilds all clusters for the target model.
func (w *Faces) Migrate(ctx context.Context, opt FacesMigrateOptions) (result FacesMigrateResult, err error) {
	plan, err := w.migratePlan(opt)
	if err != nil {
		return result, err
	}

	result.Target = plan.Target
	result.Invalid = plan.Markers.Invalid
	result.PreservedSubjects = plan.Subjects
	result.PreservedMarkers = plan.AssignedMarkers
	result.LowQualityMarkers = plan.LowQualitySamples

	if opt.DryRun {
		return result, nil
	}

	// These guards are process-local, so they only catch a worker started in this same
	// process. The CLI runs in its own and cannot see a running server's workers.
	if mutex.IndexWorker.Running() || mutex.MetaWorker.Running() || mutex.VisionWorker.Running() {
		return result, fmt.Errorf("faces: indexing or vision worker is already running")
	} else if err = mutex.FacesWorker.Start(); err != nil {
		return result, err
	}
	defer mutex.FacesWorker.Stop()

	// The lock file is what a server in another process can see. It carries its own expiry, so
	// a run that is killed releases it rather than leaving the instance unable to index faces.
	lock, err := mutex.AcquireFileLock(w.conf.FacesLockFile(), "faces migration")
	if err != nil {
		return result, fmt.Errorf("faces: %s", err)
	}
	defer lock.Release()

	embedder, err := w.migrationEmbedder(plan.Target)
	if err != nil {
		return result, err
	}

	// A run that does not reach the point where the setting follows the data has to leave the
	// previous model loaded. After one that committed this is a no-op, since the setting
	// names the target by then.
	defer w.restoreEmbedder()

	restoreDetector, err := w.useMigrationDetector()
	if err != nil {
		return result, err
	}
	defer restoreDetector()

	return w.migrate(ctx, plan, embedder, opt, result)
}

// migrate performs the migration itself, once the plan and the embedder are resolved.
func (w *Faces) migrate(ctx context.Context, plan FacesMigratePlan, embedder face.Embedder, opt FacesMigrateOptions, result FacesMigrateResult) (FacesMigrateResult, error) {
	// Here rather than around the lock, so the lift covers exactly the pass that renders crops.
	defer useMigrationThumbSizes()()

	// A run that cannot write renders its crops from whatever the cache holds, which is the
	// outcome this pass exists to prevent and which nothing in the vectors records afterwards.
	// Read fresh, so a volume that was freed since is not held against it.
	disk.FlushFree()

	if w.insufficientStorage() {
		return result, status.ErrInsufficientStorage
	}

	identities, err := query.FaceMigrationIdentities()
	if err != nil {
		return result, err
	}

	result.PreservedSubjects, result.PreservedMarkers = faceMigrationSubjectCounts(identities)

	// Captured before any marker is re-embedded, which detaches it from its cluster, and recorded
	// together with what an earlier run recorded and could not apply, so the decisions outlive a run
	// that stops or is refused before it hides the replacement clusters.
	hiddenClusters, err := hiddenFaceClusters()
	if err != nil {
		return result, err
	}

	hiddenFile := w.conf.FacesHiddenFile()

	carried, err := carriedHiddenClusters(hiddenFile)
	if err != nil {
		return result, fmt.Errorf("faces: %s (hidden clusters of an earlier migration)", err)
	}

	hidden := hiddenFacesRecord{Clusters: mergeHiddenClusters(hiddenClusters, carried)}
	hiddenMarkers := hidden.markers()

	if err = recordHiddenFaces(hiddenFile, plan.Target, hidden.Clusters); err != nil {
		return result, err
	}

	// Markers without a file cannot be re-embedded by any run, so they are reported apart
	// from failures: counting them would make every retry look partially failed.
	result.Unlinked = plan.Markers.Unlinked

	var failedMarkerUIDs, rejectedMarkerUIDs []string
	configured := w.conf.FaceModel()
	batchSize := opt.BatchSize
	if batchSize < 1 {
		batchSize = facesMigrateBatchSize
	}

	after := ""
	for {
		if err = migrationCanceled(ctx, w); err != nil {
			return result, err
		}

		fileUIDs, queryErr := query.FaceMigrationFileUIDs(after, batchSize)
		if queryErr != nil {
			return result, queryErr
		} else if len(fileUIDs) == 0 {
			break
		}

		for _, fileUID := range fileUIDs {
			if err = migrationCanceled(ctx, w); err != nil {
				return result, err
			}

			fileResult, migrateErr := w.migrateFaceFile(embedder, plan.Target, fileUID)
			result.Migrated += fileResult.Migrated
			result.Skipped += fileResult.Skipped
			result.Retained += fileResult.Retained
			result.Failed += len(fileResult.Failed)
			result.Unreadable += fileResult.Unreadable
			result.RenderedThumbs += fileResult.Rendered
			result.FailedThumbs += fileResult.RenderFailed
			result.UnalignedCrops += fileResult.Unaligned
			result.AttemptedClusterable += fileResult.Attempted
			result.FailedClusterable += fileResult.Clusterable
			result.SkippedClusterable += fileResult.SkippedClusterable
			result.FoundClusterable += fileResult.Found
			result.ReadErrors += fileResult.ReadErrors
			result.EmbedErrors += fileResult.EmbedErrors
			result.SkippedUnmatched += unmatchedFromEarlierRuns(configured, plan.Target, fileResult.SkippedUnmatched)
			result.FaultsClusterable += fileResult.FaultsClusterable
			result.FailedNamed += fileResult.Named
			result.FailedManual += fileResult.Manual
			failedMarkerUIDs = append(failedMarkerUIDs, fileResult.Failed...)
			rejectedMarkerUIDs = append(rejectedMarkerUIDs, fileResult.Rejected...)
			if fileResult.Detected {
				result.DetectedFiles++
			}
			if migrateErr != nil {
				if len(fileResult.Failed) == 0 && fileResult.Retained == 0 {
					return result, migrateErr
				}

				// Not a reason to stop: the run continues, the guard judges these markers, and the
				// exit status carries them. Through the system log, since the ordinary one persists a
				// warning per missing file.
				event.SystemWarn([]string{"faces", "migrate", "%s, so %s could not be re-embedded"},
					migrateErr, english.Plural(len(fileResult.Failed)+fileResult.Retained, "marker", "markers"))
			}
		}

		after = fileUIDs[len(fileUIDs)-1]

		// Checked per batch rather than per file: the pass renders as it goes, so a volume that
		// fills up halfway would otherwise embed the rest of the library from upscaled crops. The
		// vectors written so far are checkpointed, so a re-run resumes rather than repeating them.
		if w.insufficientStorage() {
			return result, status.ErrInsufficientStorage
		}

		// A batch boundary is the natural cadence: the loop is cursor-paged, so it needs no timer,
		// and a run over a large library is otherwise silent for the best part of an hour.
		logMigrationProgress(plan, result)
	}

	// The finalize below is destructive and irreversible, so a run that regenerated nothing
	// must not reach it: the old vectors are the only copy that exists.
	if reason := finalizeRefused(result); reason != "" {
		if !opt.Force {
			return result, &FacesMigrateAbortedError{Unmatched: result.Migrated + result.SkippedUnmatched, Failed: result.Failed,
				Unreadable: result.Unreadable, ReadErrors: result.ReadErrors, EmbedErrors: result.EmbedErrors, Reason: reason}
		}

		event.SystemWarn([]string{"faces", "migrate", "finalizing the migration anyway because %s"}, reason)
	}

	// No checkpoint follows, so an operator who interrupts from here on waits for the rest.
	log.Infof("faces: replacing the face clusters, which completes before the migration exits")

	clusters, rebuilt, excluded, clusterErr := buildFaceMigrationClusters(plan.Target)
	if clusterErr != nil {
		return result, clusterErr
	}
	result.RebuiltSubjects = rebuilt
	result.ExcludedMarkers = excluded
	result.AttentionSubjects = max(result.PreservedSubjects-result.RebuiltSubjects, 0)

	// Any failure here rolls the whole finalize back, so the clusters are still the old
	// model's while the markers this run regenerated are the target's. That is recoverable
	// only by running again, which the operator has to be told rather than left to infer.
	if result.LiftedRejections, err = query.FinalizeFaceMigration(plan.Target, identities, clusters, failedMarkerUIDs, rejectedMarkerUIDs); err != nil {
		return result, &FacesMigrateRerunError{Unmatched: result.Migrated + result.SkippedUnmatched, Cause: err}
	}

	// From here on a faces pass with the target loaded may hide the replacements if this run stops.
	if commitErr := commitHiddenFacesRecord(hiddenFile); commitErr != nil {
		log.Warnf("faces: %s (record hidden clusters)", commitErr)
	}

	// The vectors are in the target's space from here on, so the setting follows the data even
	// when markers failed: a start that read the previous model would hide the whole library
	// from matching. Both have to happen before the clustering below, which is gated on them,
	// and a write that failed is reported once the run has finished rather than losing it. The
	// setter also re-propagates the target's calibrated distances, which the clustering reads
	// from the face package rather than from the configuration.
	settingErr := w.conf.SetFaceModel(plan.Target)
	result.ModelRecorded = settingErr == nil
	face.UnblockEmbeddings()

	entity.UpdateFaces.Store(true)
	if err = w.settleFaceClusters(); err != nil {
		return result, unrecordedFaceModel(settingErr, plan.Target, err)
	} else if err = w.Audit(false, ""); err != nil {
		return result, unrecordedFaceModel(settingErr, plan.Target, err)
	}

	// Re-clustering has run by now, so the replacement clusters exist to be hidden again.
	if result.HiddenClusters, err = migrationRestoreHiddenFaces(hiddenMarkers); err != nil {
		return result, unrecordedFaceModel(settingErr, plan.Target, err)
	} else if err = removeHiddenFacesRecord(hiddenFile); err != nil {
		log.Warnf("faces: %s (remove hidden cluster record)", err)
	}

	// Subject covers and counts are denormalized, so without this the People view keeps
	// advertising the totals the library had before the clusters were replaced.
	if updateErr := query.UpdateSubjectCovers(true); updateErr != nil {
		event.SystemError([]string{"faces", "migrate", "%s (update covers)"}, updateErr)
	}

	if updateErr := entity.UpdateSubjectCounts(true); updateErr != nil {
		event.SystemError([]string{"faces", "migrate", "%s (update counts)"}, updateErr)
	}

	if err = unrecordedFaceModel(settingErr, plan.Target, nil); err != nil {
		return result, err
	}

	// A marker the detector cannot find again is expected for a library an earlier, less reliable
	// one indexed: some of those regions were never faces, and below the clustering bars no cluster
	// could have used the vector either. What still fails is loss the library would have felt, and
	// a file that could not be read, because that is a storage fault an operator can act on.
	if result.FailedNamed > 0 || result.FailedManual > 0 {
		log.Warnf("faces: of the %d marker(s) that lost a vector, %d carried a person assignment and %d a manual source; "+
			"the two overlap rather than nest, because un-naming a marker leaves its source manual",
			result.Failed, result.FailedNamed, result.FailedManual)
	}

	if obsolete := result.Failed - result.FailedClusterable - result.Unreadable - result.EmbedErrors; obsolete > 0 {
		log.Infof("faces: %d marker(s) were not found again at the %g migration score and are no longer used "+
			"for recognition, which is expected where an earlier or lower-scoring pass placed them",
			obsolete, w.conf.FaceMigrateScore())
	}

	// Every marker that lost a vector counts, not just the clusterable ones. The ratio guard is
	// deliberately blind to the rest - they seed no cluster, so refusing over them refused real
	// libraries - but a run that discarded a third of the library must not also exit zero.
	if result.Failed > 0 || result.Unreadable > 0 {
		return result, &FacesMigrateIncompleteError{
			Failed:      result.Failed,
			Clusterable: result.FailedClusterable,
			Unreadable:  result.Unreadable,
			EmbedErrors: result.EmbedErrors,
		}
	}

	return result, nil
}

// facesMigrateSettleRounds bounds the clustering passes a migration runs after replacing the
// clusters. A pass evaluates collisions and merges before it clusters, so the clusters it adds
// defer their own to the next one, and a single pass is never a fixed point. Measured on a
// 49,056-marker library: 12,395 markers moved, then 5,195, then 139, then none. A pass is
// scan-dominated and costs about the same whether or not it moves anything.
const facesMigrateSettleRounds = 4

// settleFaceClusters runs clustering and matching until a pass moves nothing, or the rounds are
// spent. Reported per round, because the operator is watching a run that is already hours old.
func (w *Faces) settleFaceClusters() error {
	return settleFaceClusters(facesMigrateSettleRounds, func(round int) (facesRunResult, error) {
		result, err := w.start(FacesOptions{Force: true})

		if err == nil && result.Moved() {
			// Assigned is named beside Updated because a pass whose only work was propagating
			// subjects from named clusters would otherwise report nothing it did.
			log.Infof("faces: clustering pass %d updated %s, assigned %s, named %s and recognized %s",
				round, english.Plural(result.Updated, "marker", "markers"),
				english.Plural(result.Assigned, "marker", "markers"),
				english.Plural(result.Named, "cluster", "clusters"),
				english.Plural(result.Recognized, "face", "faces"))
		}

		return result, err
	})
}

// settleFaceClusters repeats a pass until it reports no work or the rounds are spent, and returns
// the first error. The cap is what keeps a run terminating: a pass that keeps finding work would
// otherwise hold the lock indefinitely, and the remainder is what the worker converges anyway.
func settleFaceClusters(rounds int, run func(round int) (facesRunResult, error)) error {
	for round := 1; round <= rounds; round++ {
		result, err := run(round)

		if err != nil {
			return err
		} else if !result.Moved() {
			return nil
		}
	}

	log.Debugf("faces: clustering did not settle within %d passes, which the worker continues", rounds)

	return nil
}

// migrationEmbedder loads the embedder that writes the target's vectors and validates its
// contract. It configures the target itself rather than taking the active model, which is what
// lets a migration run on an instance still configured for the model it replaces.
func (w *Faces) migrationEmbedder(target string) (embedder face.Embedder, err error) {
	if vision.Config == nil {
		return nil, fmt.Errorf("faces: vision configuration not available")
	}

	// A target that cannot be loaded, or that turns out not to honor its contract, must not
	// leave the instance without the model it was running on.
	defer func() {
		if err != nil {
			w.restoreEmbedder()
		}
	}()

	if err = w.conf.ConfigureFaceEmbedder(target); err != nil {
		return nil, fmt.Errorf("faces: embedding model %s could not be loaded (%s)", clean.Log(target), err)
	}

	model := vision.Config.Model(vision.ModelTypeFace)
	if model == nil {
		return nil, fmt.Errorf("faces: face vision model not configured")
	}

	embedder = model.MigrationFaceModel()
	if embedder == nil {
		return nil, fmt.Errorf("faces: embedding model %s could not be loaded", clean.Log(target))
	} else if embedder.ModelName() != target {
		return nil, fmt.Errorf("faces: loaded embedding model %s, expected %s", clean.Log(embedder.ModelName()), clean.Log(target))
	}

	registered := face.FindEmbeddingModel(target)
	if registered == nil || embedder.Dims() != registered.Dims {
		return nil, fmt.Errorf("faces: embedding model %s has unexpected dimensions", clean.Log(target))
	}

	return embedder, nil
}

// unrecordedFaceModel keeps a setting that could not be saved attached to whatever failed after
// it, or returns that error unchanged when the setting was saved.
//
// It outranks what follows, because the setting decides whether the library is matched at all and
// the two failures are correlated: a full disk or a read-only volume causes both.
func unrecordedFaceModel(settingErr error, target string, err error) error {
	if settingErr == nil {
		return err
	}

	return errors.Join(&FacesMigrateSettingError{Target: target, Cause: settingErr}, err)
}

// restoreEmbedder loads the embedding model the configuration names, which is the target after
// a migration committed and the previous model otherwise.
func (w *Faces) restoreEmbedder() {
	if err := w.conf.ConfigureFaceEmbedder(w.conf.FaceModel()); err != nil {
		event.SystemWarn([]string{"faces", "migrate", "%s (restore embedding model)"}, err)
	}
}

// useMigrationDetector lowers the detection floor for the duration of a migration and returns the
// function that restores the configured one.
//
// A false positive costs an index a thumbnail to reject; a miss costs a migration a curated
// marker's vector, so the run detects at the detector's own migration floor. A configured
// FACE_SCORE stands: that is a decision rather than a calibration.
func (w *Faces) useMigrationDetector() (restore func(), err error) {
	restore = func() {}

	if w == nil || w.conf == nil {
		return restore, nil
	}

	score := w.conf.FaceMigrateScore()

	// The cutoff lives in the inference session and in the filter Detect applies afterwards, so
	// both have to move or the second undoes the first.
	previous := face.ScoreThreshold()

	if err = w.conf.ConfigureFaceDetector(score); err != nil {
		return restore, fmt.Errorf("faces: %s (configure detector)", err)
	}

	face.SetScoreThreshold(score)

	return func() {
		face.SetScoreThreshold(previous)

		if restoreErr := w.conf.ConfigureFaceDetector(0); restoreErr != nil {
			event.SystemWarn([]string{"faces", "migrate", "%s (restore detector)"}, restoreErr)
		}
	}, nil
}

// faceMigrationFile reports what one file's markers contributed to a migration.
//
// Retained markers keep the vector they already hold, so they are neither migrated nor failed:
// counting them as either would make a detector change look like data loss or like work done.
type faceMigrationFile struct {
	Migrated int
	Skipped  int
	Retained int
	Failed   []string
	// Rejected lists the rejected matches this file re-embedded from a model the target cannot
	// compare with, whose rejection the finalize lifts.
	Rejected []string
	// Unreadable counts the failed markers this file lost because it, or their crop source, could not
	// be read, as distinct from the ones a successful detection did not find again.
	Unreadable int
	// Rendered counts the thumbnail this file needed and did not have, which is one at most, and
	// RenderFailed the one it needed and could not be given.
	Rendered     int
	RenderFailed int
	// Unaligned counts the markers an aligned model had to embed from a plain box crop.
	Unaligned int
	// Attempted and Clusterable count the markers that cleared both clustering bars: those this
	// file put at risk, judged by their saved values where they succeeded, and those it lost.
	Attempted   int
	Clusterable int
	// SkippedClusterable counts the skipped markers that clear both bars, Found the attempted ones
	// as found before the save, and ReadErrors and EmbedErrors the failed ones that could not be read
	// or embedded, of which FaultsClusterable clear the bars.
	SkippedClusterable int
	Found              int
	ReadErrors         int
	EmbedErrors        int
	FaultsClusterable  int
	// SkippedUnmatched counts the skipped markers no cluster holds.
	SkippedUnmatched int
	// Named and Manual count the lost markers that carried a person assignment, and those with a
	// manual source. They overlap rather than nest - see FacesMigrateResult. A bare failure count
	// cannot say whether a floor was worth its cost.
	Named    int
	Manual   int
	Detected bool
}

// clusterableMarkers counts the markers that clear both bars a face has to clear to seed or join
// an automatic cluster.
func clusterableMarkers(markers entity.Markers) (n int) {
	for i := range markers {
		if markers[i].Clusterable() {
			n++
		}
	}

	return n
}

// unmatchedFromEarlierRuns returns the skipped markers no cluster holds that earlier runs regenerated,
// which is all of them when the target cannot share the configured model's clusters and none when it can.
func unmatchedFromEarlierRuns(configured, target face.ModelName, unmatched int) int {
	if face.SameEmbeddingSpace(configured, target) {
		return 0
	}

	return unmatched
}

// unmatchedMarkers counts the markers no cluster holds.
func unmatchedMarkers(markers entity.Markers) (n int) {
	for i := range markers {
		if markers[i].FaceID == "" {
			n++
		}
	}

	return n
}

// retainedMigrationMarkers returns the markers that keep the vector they already hold, which is
// what tells a marker that was never at risk apart from one whose vector the run would discard.
func retainedMigrationMarkers(markers entity.Markers, recrop map[string]bool) (retained entity.Markers) {
	for i := range markers {
		if recrop[markers[i].MarkerUID] {
			retained = append(retained, markers[i])
		}
	}

	return retained
}

// migrateFaceFile checkpoints all stale marker embeddings associated with a file.
func (w *Faces) migrateFaceFile(embedder face.Embedder, target, fileUID string) (result faceMigrationFile, err error) {
	markers, err := query.FaceMigrationMarkers(fileUID)
	if err != nil {
		return result, err
	}

	stale, recrop := staleMigrationMarkers(markers, embedder, target)
	result.Skipped = len(markers) - len(stale)
	result.SkippedClusterable = clusterableMarkers(markers) - clusterableMarkers(stale)
	result.SkippedUnmatched = unmatchedMarkers(markers) - unmatchedMarkers(stale)

	if len(stale) == 0 {
		return result, nil
	}

	file, err := query.FileByUID(fileUID)
	if err != nil {
		// The lookup is scoped, so a file the library removed is simply absent, and "record
		// not found" would read as a database fault rather than the state the plan counted.
		deleted := errors.Is(err, gorm.ErrRecordNotFound)

		if deleted {
			err = fmt.Errorf("file was deleted")
		}

		var counts faceMigrationLoss
		result.Failed, counts = unresolvedMigrationMarkers(stale, recrop)
		result.Retained, result.Clusterable, result.Named, result.Manual = counts.Retained, counts.Clusterable, counts.Named, counts.Manual
		result.Unreadable = len(result.Failed)
		result.Attempted, result.Found = result.Clusterable, result.Clusterable

		// A file the index no longer lists fails on every run, so only a failed lookup is a read error.
		if !deleted {
			result.ReadErrors, result.FaultsClusterable = len(result.Failed), result.Clusterable
		}

		return result, err
	}

	// Before either path below, because both select the rendition they crop from by statting the
	// cache: one that is rendered afterwards is one the run did not use.
	if rendered, renderErr := w.cacheMigrationCropThumb(file, stale, embedCropWidth(target)); renderErr != nil {
		// Not fatal - the crops are taken from what the cache does hold - but it is the outcome
		// this pass exists to prevent, and it is invisible in the vectors afterwards, so it is
		// counted and reported once rather than left to a debug line nobody has enabled.
		result.RenderFailed = 1

		if w.reportOnce("migrate-render-failed", 1) {
			event.SystemWarn([]string{"faces", "migrate", "%s could not be given the wider thumbnail its face crops need (%s), " +
				"so they are taken from what the cache holds"}, clean.Log(filepath.Base(file.FileName)), renderErr)
		}
	} else if rendered {
		result.Rendered = 1
	}

	var generated map[string]face.Embeddings
	var details map[string]query.MigrationDetection
	var unreadable, unembedded map[string]bool

	// A blank detector means no detection ran, so the one already recorded still describes
	// the crop. It is taken from the detection rather than from the active engine, which by
	// the time this returns may name whatever a concurrent reconfiguration left loaded.
	detectModel := ""

	if embedder.Aligned() {
		result.Detected = true
		generated, details, unembedded, detectModel, result.Unaligned, err = w.detectMigrationEmbeddings(embedder, file, markers, stale)
	} else {
		generated, details, unreadable, unembedded, err = w.cropMigrationEmbeddings(embedder, file, stale)
	}
	if err != nil {
		// Detection reads the file, so a failure here is the file rather than the detector
		// declining to find a face in it.
		var counts faceMigrationLoss
		result.Failed, counts = unresolvedMigrationMarkers(stale, recrop)
		result.Retained, result.Clusterable, result.Named, result.Manual = counts.Retained, counts.Clusterable, counts.Named, counts.Manual
		result.Unreadable, result.ReadErrors, result.FaultsClusterable = len(result.Failed), len(result.Failed), result.Clusterable
		result.Attempted, result.Found = result.Clusterable, result.Clusterable

		return result, err
	}

	unresolved := make(entity.Markers, 0, len(stale))
	migratedClusterable := 0

	for _, marker := range stale {
		if values, ok := generated[marker.MarkerUID]; ok && face.ValidEmbeddings(values, embedder.Dims()) {
			result.Migrated++

			// Judged by the values it is saved with, as a later run judges the markers it skips.
			if saved := savedMigrationMarker(marker, detectModel, details[marker.MarkerUID]); saved.Clusterable() {
				migratedClusterable++
			}

			if liftsRejection(marker, target) {
				result.Rejected = append(result.Rejected, marker.MarkerUID)
			}

			continue
		}

		unresolved = append(unresolved, marker)
		delete(generated, marker.MarkerUID)
		delete(details, marker.MarkerUID)
	}

	unresolvedCounts := faceMigrationLoss{}
	result.Failed, unresolvedCounts = unresolvedMigrationMarkers(unresolved, recrop)
	result.Retained, result.Clusterable = unresolvedCounts.Retained, unresolvedCounts.Clusterable
	result.Named, result.Manual = unresolvedCounts.Named, unresolvedCounts.Manual

	// A source that could not be read, or a face that was found and could not be embedded, is a
	// fault of this run rather than a face not found again.
	for i := range unresolved {
		uid := unresolved[i].MarkerUID

		switch {
		case recrop[uid]:
			continue
		case unreadable[uid]:
			result.Unreadable++
			result.ReadErrors++
		case unembedded[uid]:
			result.EmbedErrors++
		default:
			continue
		}

		if unresolved[i].Clusterable() {
			result.FaultsClusterable++
		}
	}

	// A retained marker keeps the vector it holds, so it was never at risk and belongs on
	// neither side of the guard's ratio.
	result.Attempted = result.Clusterable + migratedClusterable
	result.Found = clusterableMarkers(stale) - clusterableMarkers(retainedMigrationMarkers(unresolved, recrop))

	if len(generated) > 0 {
		if err = query.SaveFaceMigrationEmbeddings(target, detectModel, generated, details); err != nil {
			return faceMigrationFile{Skipped: result.Skipped, SkippedClusterable: result.SkippedClusterable,
				SkippedUnmatched: result.SkippedUnmatched, Detected: result.Detected}, err
		}
	}

	// A marker the sampling reached and could not re-embed keeps its vector and would otherwise be
	// stale again on every future run, since only a regenerated one records an extent. Settled
	// whatever the cause, or a file that stays unreadable would keep it stale indefinitely.
	if retained := retainedMigrationMarkers(unresolved, recrop); len(retained) > 0 {
		if err = query.SettleMigrationThumbSize(markerUIDsOf(retained)); err != nil {
			log.Warnf("faces: %s (settle sample extent)", err)
		}
	}

	return result, nil
}

// markerUIDsOf returns the uids of the passed markers, in their current order, so a caller can name
// a selection rather than carry the rows it was made from.
func markerUIDsOf(markers entity.Markers) []string {
	uids := make([]string, 0, len(markers))

	for i := range markers {
		uids = append(uids, markers[i].MarkerUID)
	}

	return uids
}

// savedMigrationMarker returns a copy of the marker with the columns a migration saves that decide
// whether it clears the clustering bars, so a success is judged by the values it is stored with.
func savedMigrationMarker(m entity.Marker, detectModel string, detail query.MigrationDetection) entity.Marker {
	if detail.ThumbSize > 0 {
		m.ThumbSize = detail.ThumbSize
	} else {
		m.ThumbSize = entity.ThumbSizeUnmeasured
	}

	if detectModel != "" {
		m.DetectModel = detectModel
		m.Score = detail.Score

		if detail.Size > 0 {
			m.Size = detail.Size
		}
	}

	return m
}

// liftsRejection reports whether re-embedding a marker for the target lifts its rejection, which is
// when it is a rejected match holding a vector from a model the target cannot compare with.
func liftsRejection(m entity.Marker, target string) bool {
	return m.RejectedMatch() && len(m.EmbeddingsJSON) > 0 && !face.ModelsComparable(m.EmbedModel, target)
}

// staleMigrationMarkers returns the markers a migration to target has to re-embed, and the subset of
// them that only needs a new crop.
//
// The crop is an axis of the embedding space, so an unrecorded or foreign detector makes a marker
// stale even when its vector is the target's, and a first run re-crops everything.
func staleMigrationMarkers(markers entity.Markers, embedder face.Embedder, target string) (stale entity.Markers, recrop map[string]bool) {
	stale = make(entity.Markers, 0, len(markers))
	recrop = make(map[string]bool)
	detector := face.ActiveDetector()

	for i := range markers {
		if !face.ValidEmbeddings(markers[i].Embeddings(), embedder.Dims()) || !face.ModelsComparable(markers[i].EmbedModel, target) {
			stale = append(stale, markers[i])
			continue
		}

		// Only an aligned embedder consumes landmarks, so only there does the detector decide
		// the crop. A crop-based one reads the stored geometry whichever detector wrote it.
		foreignCrop := embedder.Aligned() && !face.DetectorsComparable(markers[i].DetectModel, detector)

		// An unrecorded sample extent is stale for the same reason a foreign model is: nothing can
		// judge the detail the vector rests on until a crop is sampled again. Without it a library
		// already on the target model is skipped whole, which is where an earlier build leaves it.
		if !foreignCrop && markers[i].ThumbSizeSettled() {
			continue
		}

		recrop[markers[i].MarkerUID] = true
		stale = append(stale, markers[i])
	}

	return stale, recrop
}

// unresolvedMigrationMarkers splits the markers whose embeddings could not be regenerated into
// those that must be discarded, the number that keep a usable vector, and how many of the
// discarded ones the library could have clustered.
//
// Detection finds no marker a person drew by hand, so re-cropping one is expected to fail. Its
// vector is still in the target's space, and discarding it would cost exactly the assignments the
// migration exists to preserve.
func unresolvedMigrationMarkers(markers entity.Markers, recrop map[string]bool) (failed []string, counts faceMigrationLoss) {
	for i := range markers {
		if recrop[markers[i].MarkerUID] {
			counts.Retained++
			continue
		}

		failed = append(failed, markers[i].MarkerUID)

		if markers[i].Clusterable() {
			counts.Clusterable++
		}

		// Counted independently, not as a subset: ClearSubject blanks subj_uid and records the
		// source of the clearing, so a marker a person named and later un-named is manual with no
		// subject. Both are effort somebody spent, and a bare failure count hides either.
		if markers[i].SubjUID != "" {
			counts.Named++
		}

		if markers[i].SubjSrc == entity.SrcManual {
			counts.Manual++
		}
	}

	return failed, counts
}

// faceMigrationLoss counts what a file's unresolved markers cost, split by what makes them worth
// keeping. Retained markers kept their vector and were never at risk.
type faceMigrationLoss struct {
	Retained    int
	Clusterable int
	Named       int
	Manual      int
}

// cropMigrationEmbeddings generates embeddings directly from stored marker geometry, and reports
// the markers whose crop source could not be read and those whose crop could not be embedded.
func (w *Faces) cropMigrationEmbeddings(embedder face.Embedder, file *entity.File, markers entity.Markers) (result map[string]face.Embeddings, details map[string]query.MigrationDetection, unreadable, unembedded map[string]bool, err error) {
	result = make(map[string]face.Embeddings, len(markers))
	details = make(map[string]query.MigrationDetection, len(markers))
	unreadable, unembedded = make(map[string]bool), make(map[string]bool)

	if w == nil || w.conf == nil || embedder == nil || file == nil {
		return result, details, unreadable, unembedded, fmt.Errorf("faces: migration crop input is invalid")
	}

	width, height := embedder.CropSize()
	size := crop.Size{Width: width, Height: height, Options: crop.DefaultOptions}
	source := ConfigFileName(w.conf, file.FileRoot, file.FileName)

	for _, marker := range markers {
		area := marker.CropArea()
		thumbName, thumbErr := crop.ThumbFileName(file.FileHash, area, size, w.conf.ThumbCachePath())
		if thumbErr != nil {
			thumbName = source
		}

		// ImageFromSource, not ImageFromThumb: a reused crop reports no source width, and the
		// recorded extent is the point of this pass.
		img, _, srcWidth, cropErr := crop.ImageFromSource(thumbName, area, size, false)
		if cropErr != nil {
			event.SystemWarn([]string{"faces", "migrate", "failed cropping marker %s (%s)"}, clean.Log(marker.MarkerUID), cropErr)
			unreadable[marker.MarkerUID] = true
			continue
		}

		embeddings := embedder.Run(img)

		if !face.ValidEmbeddings(embeddings, embedder.Dims()) {
			unembedded[marker.MarkerUID] = true
		} else {
			result[marker.MarkerUID] = embeddings

			if thumbSize := entity.MarkerThumbSize(area, *file, srcWidth); thumbSize > 0 {
				details[marker.MarkerUID] = query.MigrationDetection{
					ThumbSize: thumbSize,
					// Against the box this crop asked for, which is the one the embedder was
					// handed: a box-crop model resamples it onto its own input afterwards.
					EmbedDetail: face.EmbedDetail(thumbSize, size.Width),
				}
			}
		}
	}

	return result, details, unreadable, unembedded, nil
}

// detectMigrationEmbeddings redetects a file and maps aligned embeddings to stored markers, also
// reporting what each detection recorded, the detector that placed it, and the matched markers
// that got no vector. Size and score travel with the provenance, since the clustering bars are
// looked up by detect_model and a score is only meaningful against its own detector's calibration.
func (w *Faces) detectMigrationEmbeddings(embedder face.Embedder, file *entity.File, markers, stale entity.Markers) (result map[string]face.Embeddings, details map[string]query.MigrationDetection, unembedded map[string]bool, detectModel string, unaligned int, err error) {
	result = make(map[string]face.Embeddings, len(stale))
	details = make(map[string]query.MigrationDetection, len(stale))
	unembedded = make(map[string]bool)

	thumbName, err := migrationDetectionThumb(w.conf, w.conf.ThumbCachePath(), file)
	if err != nil {
		return result, details, unembedded, "", 0, err
	}

	// FACE_MIGRATE_SIZE rather than FACE_SIZE: a marker's size is in pixels of the thumbnail it was
	// detected in, and the detector before this one fell back to a larger one, so a legacy marker
	// can sit well under the ordinary floor - which no score recovers. The retry pass only fires
	// when a picture yields nothing, which is not this case.
	detected, err := face.Detect(thumbName, w.conf.FaceMigrateSize())
	if err != nil {
		return result, details, unembedded, "", 0, err
	}

	// Only the detections a stored marker claims are embedded. Everything else this floor admits
	// would be inferred and thrown away, and the smallest face decides the crop rendition for the
	// whole file, so embedding them all would make the real crops worse as well as slower.
	assigned, order := assignedMigrationDetections(markers, stale, detected)
	unaligned = vision.GenerateEmbeddings(embedder, thumbName, assigned, true)

	for markerUID, i := range order {
		// A face the detection matched and the embedder returned nothing for is a fault, not a miss.
		if detectedFace := assigned[i]; !face.ValidEmbeddings(detectedFace.Embeddings, embedder.Dims()) {
			unembedded[markerUID] = true
		} else {
			result[markerUID] = detectedFace.Embeddings
			detectModel = detectedFace.DetectModel

			details[markerUID] = query.MigrationDetection{
				Landmarks:   detectedFace.RelativeLandmarksJSON(),
				Size:        detectedFace.Size(),
				Score:       detectedFace.Score,
				ThumbSize:   detectedFace.ThumbSize,
				EmbedDetail: detectedFace.EmbedDetail,
			}
		}
	}

	return result, details, unembedded, detectModel, unaligned, nil
}

// assignedMigrationDetections returns the detections the stale markers claim, and where each
// marker's own detection sits in that slice. Matching considers every marker the file holds, so
// a detection a marker needing no work accounts for is not handed to a second marker as well.
func assignedMigrationDetections(markers, stale entity.Markers, detected face.Faces) (assigned face.Faces, order map[string]int) {
	assignments := markers.MatchFaces(detected)
	assigned = make(face.Faces, 0, len(stale))
	order = make(map[string]int, len(stale))

	for _, marker := range stale {
		if i, ok := assignments[marker.MarkerUID]; ok {
			order[marker.MarkerUID] = len(assigned)
			assigned = append(assigned, detected[i])
		}
	}

	return assigned, order
}

// migrationDetectionThumb returns a cached or newly generated detection thumbnail.
func migrationDetectionThumb(conf *config.Config, thumbPath string, file *entity.File) (string, error) {
	if file == nil || file.FileHash == "" {
		return "", fmt.Errorf("faces: migration file is invalid")
	}

	size := thumb.Sizes[thumb.Fit720]
	if cached, err := size.FileName(file.FileHash, thumbPath); err == nil && fs.FileExists(cached) {
		return cached, nil
	}

	mediaFile, err := NewMediaFile(ConfigFileName(conf, file.FileRoot, file.FileName))
	if err != nil {
		return "", err
	}

	return mediaFile.Thumbnail(thumbPath, thumb.Fit720)
}

// buildFaceMigrationClusters creates one replacement cluster per identified subject, seeded from
// the assignments that agree with their own midpoint, and reports how many were left out.
//
// One subject at a time, so that a whole library's embedding blobs never have to be resident.
func buildFaceMigrationClusters(model string) (result []query.FaceMigrationCluster, rebuilt, excluded int, err error) {
	registered := face.FindEmbeddingModel(model)
	if registered == nil {
		return result, 0, 0, fmt.Errorf("faces: unsupported migration model %s", clean.Log(model))
	}

	subjectUIDs, err := query.FaceMigrationSubjectUIDs(model)
	if err != nil {
		return result, 0, 0, err
	}

	var belowCore []string

	for _, subjectUID := range subjectUIDs {
		markers, markerErr := query.FaceMigrationSubjectMarkers(model, subjectUID)
		if markerErr != nil {
			return result, rebuilt, excluded, markerErr
		}

		group := make(entity.Markers, 0, len(markers))
		for _, marker := range markers {
			if face.ValidEmbeddings(marker.Embeddings(), registered.Dims) {
				group = append(group, marker)
			}
		}

		if len(group) == 0 {
			continue
		}

		samples, dropped := centroidSamples(group, registered, subjectUID)
		excluded += dropped

		embeddings := make(face.Embeddings, 0, len(samples))
		for _, marker := range samples {
			if values := marker.Embeddings(); values.One() {
				embeddings = append(embeddings, values[0])
			}
		}

		// A one-embedding replacement is a cluster nothing can use: matching will not offer it, and
		// it is the subject's only one, so merging never sees a group either. The markers keep their
		// names and stay available to clustering, which is the state they were in before.
		if len(embeddings) < 2 {
			if len(embeddings) > 0 {
				belowCore = append(belowCore, subjectUID)
			}

			continue
		}

		cluster := entity.NewFace(subjectUID, entity.SrcManual, embeddings, model)
		if cluster == nil || cluster.ID == "" || cluster.EmbedModel != model || len(cluster.Embedding()) == 0 {
			event.SystemWarn([]string{"faces", "migrate", "failed rebuilding cluster for subject %s"}, clean.Log(subjectUID))
			continue
		}

		distances := make(map[string]float64, len(samples))
		for _, marker := range samples {
			distances[marker.MarkerUID] = marker.Embeddings().Dist(cluster.Embedding())
		}

		result = append(result, query.FaceMigrationCluster{Face: *cluster, MarkerDistances: distances})
		rebuilt++
	}

	// Named, not just counted: "this person stopped being recognized after I switched models" is
	// otherwise undiagnosable, and the operator's remedy is to label more of their faces.
	if len(belowCore) > 0 {
		names := make([]string, 0, len(belowCore))
		for _, subjUID := range belowCore {
			names = append(names, entity.SubjNames.Log(subjUID))
		}

		event.SystemWarn([]string{
			"faces", "migrate", "rebuilt no cluster for %s with fewer than %d usable faces", "%s",
		}, english.Plural(len(belowCore), "subject", "subjects"), face.ManualClusterCore,
			strings.Join(names, ", "))
	}

	return result, rebuilt, excluded, nil
}

// manualSubjectAssignment reports whether a person set this marker's subject rather than
// the matcher. Auto- and XMP-sourced assignments are the ones a previous model may have got
// wrong, which is what the outlier rule is looking for.
func manualSubjectAssignment(subjSrc string) bool {
	return subjSrc != "" && subjSrc != entity.SrcAuto && subjSrc != entity.SrcXmp
}

// centroidSamples returns the markers that may define a subject's replacement cluster, and how
// many assignments were left out. An outlier keeps its assignment and loses only its vote.
//
// A hand-set assignment is exempt from the ordinary outlier distance, which there measures the
// model rather than the assignment, but not from the widest distance the cluster can accept.
func centroidSamples(group entity.Markers, registered *face.EmbeddingModel, subjectUID string) (kept entity.Markers, excluded int) {
	if len(group) < 3 {
		return group, 0
	}

	embeddings := make(face.Embeddings, 0, len(group))
	for _, marker := range group {
		if values := marker.Embeddings(); values.One() {
			embeddings = append(embeddings, values[0])
		}
	}

	midpoint, _, _ := face.EmbeddingsMidpoint(embeddings)
	if len(midpoint) == 0 {
		return group, 0
	}

	// The widest distance a cluster of this model can ever accept. SampleRadius is clamped
	// to ClusterRadius where it is written and again where it is read, so no cluster reaches
	// further than this whatever its samples. Seeding beyond it would relink a marker to a
	// cluster that then refuses it, leaving an assignment matching would never have made.
	maxAccept := min(registered.ClusterRadius+registered.MatchDist, face.AcceptDistMax)

	kept = make(entity.Markers, 0, len(group))

	for _, marker := range group {
		// Embeddings.Dist reports -1 when nothing is comparable, which would otherwise read
		// as the closest possible sample.
		switch d := marker.Embeddings().Dist(midpoint); {
		case d < 0 || d > maxAccept:
			continue
		case d > registered.ClusterDist && !manualSubjectAssignment(marker.SubjSrc):
			continue
		}

		kept = append(kept, marker)
	}

	// Every sample disagreeing with their own midpoint means the assignments are too
	// scattered to tell signal from outlier, so none of them is dropped.
	if len(kept) < 2 {
		return group, 0
	}

	if excluded = len(group) - len(kept); excluded > 0 {
		log.Infof("faces: excluded %d outlier(s) from the cluster of subject %s", excluded, clean.Log(subjectUID))
	}

	return kept, excluded
}

// logMigrationProgress reports how far a run has got, against the total the plan named.
//
// Every processed state is counted rather than the migrated ones alone, so a re-run that skips
// most of the library still reports honestly instead of appearing to stall.
func logMigrationProgress(plan FacesMigratePlan, result FacesMigrateResult) {
	done, total := migrationProgress(plan, result)

	if total < 1 {
		return
	}

	log.Infof("faces: processed %d of %d markers (%d%%)", done, total, done*100/total)
}

// migrationProgress returns how many of the planned markers have been processed. The plan is
// counted before the run, so a marker added meanwhile must not report more than the total.
func migrationProgress(plan FacesMigratePlan, result FacesMigrateResult) (done, total int) {
	total = plan.Markers.Valid

	if total < 1 {
		return 0, 0
	}

	return min(result.Migrated+result.Skipped+result.Failed+result.Retained, total), total
}

// migrationCanceled reports context and worker cancellation consistently between batches.
func migrationCanceled(ctx context.Context, w *Faces) error {
	if ctx != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
	if w != nil && w.Canceled() {
		return fmt.Errorf("faces: migration canceled")
	}

	return nil
}
