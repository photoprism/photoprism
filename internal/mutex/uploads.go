package mutex

import (
	"hash/maphash"
	"strings"
	"sync"
	"sync/atomic"
)

// UploadBatches coordinates active upload requests with batch expiry.
var UploadBatches sync.RWMutex

// UploadRecordSlots is the fixed number of request records that upload batch names are hashed to.
const UploadRecordSlots = 1024

// UploadRecords is a snapshot of the request records, taken before batch expiry scans for candidates.
type UploadRecords [UploadRecordSlots]uint64

// uploadRecords change whenever an upload or processing request begins or ends its work on a batch
// hashed to them, so batch expiry can tell whether a batch may have changed since its scan.
var uploadRecords [UploadRecordSlots]atomic.Uint64

// uploadBatchLock lets processing wait for the upload requests of one batch; refs counts the requests
// holding or waiting for it.
type uploadBatchLock struct {
	sync.RWMutex
	refs int
}

// uploadBatchLocks holds the lock of each batch with active requests, keyed by its name ignoring case.
var uploadBatchLocks = struct {
	sync.Mutex
	locks map[string]*uploadBatchLock
}{locks: make(map[string]*uploadBatchLock)}

// uploadRecordSeed is the process-local seed for hashing batch names to records.
var uploadRecordSeed = maphash.MakeSeed()

// unlockUploadBatches releases a request's shared lifecycle lock; tests replace it to observe the order.
var unlockUploadBatches = UploadBatches.RUnlock

// uploadRecordSlot returns the index of the record for the batch name, ignoring case so that names a
// case-insensitive file system resolves to the same folder share a record.
func uploadRecordSlot(batch string) uint64 {
	return maphash.String(uploadRecordSeed, strings.ToLower(batch)) % UploadRecordSlots
}

// UploadRecord returns the current request record of the batch name.
func UploadRecord(batch string) uint64 {
	return uploadRecords[uploadRecordSlot(batch)].Load()
}

// LoadUploadRecords returns a snapshot of all request records.
func LoadUploadRecords() (records UploadRecords) {
	for i := range uploadRecords {
		records[i] = uploadRecords[i].Load()
	}
	return records
}

// Get returns the record of the batch name at the time of the snapshot.
func (records *UploadRecords) Get(batch string) uint64 {
	return records[uploadRecordSlot(batch)]
}

// acquireUploadBatchLock returns the lock of the batch name, creating it on first use, and counts the request.
func acquireUploadBatchLock(batch string) *uploadBatchLock {
	key := strings.ToLower(batch)

	uploadBatchLocks.Lock()
	defer uploadBatchLocks.Unlock()

	lock := uploadBatchLocks.locks[key]

	if lock == nil {
		lock = &uploadBatchLock{}
		uploadBatchLocks.locks[key] = lock
	}

	lock.refs++

	return lock
}

// releaseUploadBatchLock uncounts a request of the batch name and removes the lock after the last one.
func releaseUploadBatchLock(batch string) *uploadBatchLock {
	key := strings.ToLower(batch)

	uploadBatchLocks.Lock()
	defer uploadBatchLocks.Unlock()

	lock := uploadBatchLocks.locks[key]

	if lock.refs--; lock.refs <= 0 {
		delete(uploadBatchLocks.locks, key)
	}

	return lock
}

// BeginUploadRequest holds the batch lifecycle lock and the lock of the batch name shared, and records the
// request for the batch name.
func BeginUploadRequest(batch string) {
	UploadBatches.RLock()
	uploadRecords[uploadRecordSlot(batch)].Add(1)
	acquireUploadBatchLock(batch).RLock()
}

// EndUploadRequest releases the lock of the batch name, records the end of a request for it, and releases
// the shared lifecycle lock. The record comes first, so expiry that acquires the lock afterwards sees that
// the request ran after its scan.
func EndUploadRequest(batch string) {
	releaseUploadBatchLock(batch).RUnlock()
	uploadRecords[uploadRecordSlot(batch)].Add(1)
	unlockUploadBatches()
}

// BeginUploadProcessing holds the batch lifecycle lock shared and the lock of the batch name exclusively,
// so processing waits for running upload requests of the batch, and records the request for the batch name.
func BeginUploadProcessing(batch string) {
	UploadBatches.RLock()
	uploadRecords[uploadRecordSlot(batch)].Add(1)
	acquireUploadBatchLock(batch).Lock()
}

// EndUploadProcessing releases the lock of the batch name, records the end of a request for it, and
// releases the shared lifecycle lock, see EndUploadRequest.
func EndUploadProcessing(batch string) {
	releaseUploadBatchLock(batch).Unlock()
	uploadRecords[uploadRecordSlot(batch)].Add(1)
	unlockUploadBatches()
}

// uploadBatchLockCount returns the number of batch locks in use.
func uploadBatchLockCount() int {
	uploadBatchLocks.Lock()
	defer uploadBatchLocks.Unlock()

	return len(uploadBatchLocks.locks)
}
