package api

import (
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
)

// ArchiveSpaceFloor is the free space in bytes that must remain where archives are written once an archive
// and the archives being built have been added; archiveSpaceFloor caps it at a tenth of the filesystem.
const ArchiveSpaceFloor = 512 * fs.MB

// archiveFree returns the free and total bytes of the filesystem that holds dir, measured on every call.
var archiveFree = disk.Space

// archiveSpaceWarning limits the warnings about refused archives to one per minute.
var archiveSpaceWarning = rate.Sometimes{Interval: time.Minute}

// archiveSpaceUnknown warns once that the free space for archives cannot be determined.
var archiveSpaceUnknown sync.Once

// archiveSpace tracks the bytes reserved for archives that are being built.
var archiveSpace = struct {
	sync.Mutex
	reserved uint64
}{}

// archiveSpaceFloor returns the free space that must remain on a filesystem of the given total size.
func archiveSpaceFloor(total uint64) uint64 {
	return min(uint64(ArchiveSpaceFloor), total/10)
}

// reserveArchiveSpace reserves size bytes for an archive written to dir and returns a function that releases
// them. It refuses if less than archiveSpaceFloor would remain free, and reserves without a check if the free
// space cannot be determined or the filesystem reports no size.
func reserveArchiveSpace(dir string, size int64) (release func(), ok bool) {
	need := uint64(max(size, 0))
	free, total, err := archiveFree(dir)

	if err != nil {
		archiveSpaceUnknown.Do(func() {
			log.Warnf("download: free space for archives cannot be determined (%s)", clean.Error(err))
		})
	} else if total == 0 {
		archiveSpaceUnknown.Do(func() {
			log.Warnf("download: free space for archives cannot be determined (no filesystem size)")
		})
	}

	archiveSpace.Lock()
	defer archiveSpace.Unlock()

	if err == nil && total > 0 && free < archiveSpace.reserved+need+archiveSpaceFloor(total) {
		archiveSpaceWarning.Do(func() {
			log.Warnf("download: too little free space for archives in %s", clean.Log(dir))
		})

		return func() {}, false
	}

	archiveSpace.reserved += need

	var once sync.Once

	return func() {
		once.Do(func() {
			archiveSpace.Lock()
			archiveSpace.reserved -= need
			archiveSpace.Unlock()
		})
	}, true
}
