package workers

import (
	"errors"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/clean"
)

// visionPageSize is the number of search results the vision workers read per query.
var visionPageSize = 10000

// visionPicture holds the search result fields the vision workers need to process a picture.
type visionPicture struct {
	ID       uint
	UID      string
	FileRoot string
	FileName string
}

// visionSearchPageSize returns the number of search results to read per query, at most search.MaxResults.
func visionSearchPageSize() int {
	if visionPageSize < 1 || visionPageSize > search.MaxResults {
		return search.MaxResults
	}

	return visionPageSize
}

// findVisionPictures returns up to count pictures matching frm, or all of them if count is less than 1, with the
// first matching file of each, which is the primary file unless the filter includes "primary:false". It reads all
// pages before a picture is changed, so pictures that stop matching the filter cannot shift a later page.
func findVisionPictures(frm form.SearchPhotos, count int) (pictures []visionPicture, err error) {
	pageSize := visionSearchPageSize()

	// Sort by the unique media ID, which the vision workers do not change.
	frm.Primary = true
	frm.Merged = false
	frm.Order = sortby.Added
	frm.Reverse = false

	seen := make(map[string]bool)
	firstFile := ""

	for offset := 0; ; {
		if mutex.VisionWorker.Canceled() {
			return nil, errors.New("vision: worker canceled")
		}

		frm.Offset = offset
		frm.Count = pageSize

		if count > 0 && count-len(pictures) < pageSize {
			frm.Count = count - len(pictures)
		}

		results, _, searchErr := search.Photos(frm)

		if searchErr != nil {
			return nil, searchErr
		}

		// A search by UID alone ignores the limit and offset, so its next page starts with the same file.
		if len(results) == 0 || results[0].FileUID == firstFile {
			return pictures, nil
		}

		firstFile = results[0].FileUID

		for i := range results {
			// Pictures with several matching files, or indexed during the search, repeat a result.
			if seen[results[i].PhotoUID] {
				continue
			}

			seen[results[i].PhotoUID] = true

			pictures = append(pictures, visionPicture{
				ID:       results[i].ID,
				UID:      results[i].PhotoUID,
				FileRoot: results[i].FileRoot,
				FileName: results[i].FileName,
			})

			if count > 0 && len(pictures) >= count {
				return pictures, nil
			}
		}

		// A page with fewer results than requested is the last, and one with more was not limited.
		if len(results) != frm.Count {
			return pictures, nil
		}

		offset += len(results)
	}
}

// visionStatesPageSize is the number of pictures whose vision state the worker reads per query.
var visionStatesPageSize = 1000

// loadVisionPhoto loads a picture with the labels and details the vision worker needs.
var loadVisionPhoto = query.PhotoByUID

// findVisionStates reads the vision state of photos by ID.
var findVisionStates = query.PhotoVisionStates

// visionWork describes which models a vision run applies without force, and the source of its captions.
type visionWork struct {
	labels, captions, nsfw bool
	captionSrc             entity.Src
}

// needed reports whether a picture may have work to do, so that it must be loaded. It mirrors the checks
// that run after loading and returns true for a picture whose state is unknown.
func (w visionWork) needed(state query.PhotoVisionState, found bool) bool {
	if !found {
		return true
	}

	return w.labels && !state.GeneratedLabels ||
		w.captions && state.ShouldGenerateCaption(w.captionSrc) ||
		w.nsfw && !state.PhotoPrivate
}

// visionPictureStates returns the vision state of the pictures, or nil if it cannot be read, in which case
// every picture is loaded.
func visionPictureStates(pictures []visionPicture) map[uint]query.PhotoVisionState {
	ids := make([]uint, 0, len(pictures))

	for _, picture := range pictures {
		ids = append(ids, picture.ID)
	}

	states, err := findVisionStates(ids)

	if err != nil {
		log.Warnf("vision: %s (find pictures with nothing to do)", clean.Error(err))
		return nil
	}

	return states
}
