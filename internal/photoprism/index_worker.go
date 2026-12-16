package photoprism

import (
	"errors"

	"github.com/dustin/go-humanize/english"
)

// IndexJob bundles the indexing context for a single media file and its related companions.
type IndexJob struct {
	FileName string
	Related  RelatedFiles
	IndexOpt IndexOptions
	Ind      *Index
}

// indexSkipped marks the error of a file that indexing refuses before it gets a row, which IndexWorker logs.
type indexSkipped struct {
	error
	fileName string
}

// Unwrap returns the wrapped error.
func (e indexSkipped) Unwrap() error { return e.error }

// IndexWorker consumes IndexJob messages and indexes the related files serially, and logs the files it skips.
// It is intentionally lightweight so the caller can fan out multiple goroutines.
func IndexWorker(jobs <-chan IndexJob) {
	for job := range jobs {
		logSkipped(IndexRelated(job.Related, job.Ind, job.IndexOpt))
	}
}

// logSkipped logs the error of a result for a file that indexing refused before processing it.
func logSkipped(result IndexResult) {
	var skipped indexSkipped

	if errors.As(result.Err, &skipped) {
		warnSkipped(skipped.fileName, result.Err)
	}
}

// warnSkipped logs once per process that indexing refused a file, as for unportable names.
func warnSkipped(fileName string, err error) {
	if unsupportedPaths.First("index skipped", fileName) {
		log.Warn(err)
	}
}

// flushSkipped logs one warning with the number of refused files a run did not report because the remembered
// paths reached their limit.
func flushSkipped() {
	if n := unsupportedPaths.Flush("index skipped"); n > 0 {
		log.Warnf("index: skipped %s", english.Plural(n, "more file", "more files"))
	}
}
