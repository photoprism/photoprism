package mutex

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// uploadLockState reports whether expiry could take the lifecycle lock and whether a request could share it.
func uploadLockState() (exclusive, shared bool) {
	if exclusive = UploadBatches.TryLock(); exclusive {
		UploadBatches.Unlock()
	}
	if shared = UploadBatches.TryRLock(); shared {
		UploadBatches.RUnlock()
	}
	return exclusive, shared
}

// uploadBatchLockState reports whether processing could take the lock of the batch name and whether a
// request could share it.
func uploadBatchLockState(batch string) (exclusive, shared bool) {
	uploadBatchLocks.Lock()
	lock := uploadBatchLocks.locks[strings.ToLower(batch)]
	uploadBatchLocks.Unlock()
	if lock == nil {
		return true, true
	}
	if exclusive = lock.TryLock(); exclusive {
		lock.Unlock()
	}
	if shared = lock.TryRLock(); shared {
		lock.RUnlock()
	}
	return exclusive, shared
}

// otherUploadBatch returns a batch name whose record differs from the record of the given name.
func otherUploadBatch(t *testing.T, batch string) string {
	t.Helper()
	for i := range 100 {
		if other := fmt.Sprintf("other%d", i); uploadRecordSlot(other) != uploadRecordSlot(batch) {
			return other
		}
	}
	require.FailNow(t, "no batch name with a different record")
	return ""
}

// TestBeginUploadRequest verifies that a request holds the lifecycle lock shared and is recorded.
func TestBeginUploadRequest(t *testing.T) {
	before := UploadRecord("batch")
	BeginUploadRequest("batch")
	t.Cleanup(func() { EndUploadRequest("batch") })
	assert.Equal(t, before+1, UploadRecord("batch"))
	exclusive, shared := uploadLockState()
	assert.False(t, exclusive, "a request must exclude expiry")
	assert.True(t, shared, "requests must admit other requests")
	exclusive, shared = uploadBatchLockState("batch")
	assert.False(t, exclusive, "a request must exclude processing of its batch")
	assert.True(t, shared, "requests must admit other requests of their batch")
}

// TestEndUploadRequest verifies that the end of a request is recorded and releases the lock.
func TestEndUploadRequest(t *testing.T) {
	BeginUploadRequest("batch")
	before := UploadRecord("batch")
	EndUploadRequest("batch")
	assert.Equal(t, before+1, UploadRecord("batch"))
	exclusive, _ := uploadLockState()
	assert.True(t, exclusive, "the lock must be released")
	exclusive, _ = uploadBatchLockState("batch")
	assert.True(t, exclusive, "the lock of the batch must be released")
}

// TestEndUploadRequest_RecordBeforeUnlock verifies that the end of a request is recorded before the lock is released.
func TestEndUploadRequest_RecordBeforeUnlock(t *testing.T) {
	unlock := unlockUploadBatches
	t.Cleanup(func() { unlockUploadBatches = unlock })
	var atUnlock uint64
	var batchFree bool
	unlockUploadBatches = func() {
		atUnlock = UploadRecord("batch")
		batchFree, _ = uploadBatchLockState("batch")
		unlock()
	}
	BeginUploadRequest("batch")
	before := UploadRecord("batch")
	EndUploadRequest("batch")
	assert.Equal(t, before+1, atUnlock, "expiry acquiring the lock must see the recorded end")
	assert.True(t, batchFree, "the lock of the batch must be released first")
	exclusive, _ := uploadLockState()
	assert.True(t, exclusive, "the lock must be released")
}

// TestBeginUploadProcessing verifies that processing holds the lifecycle lock shared, the lock of its batch
// exclusively, and is recorded.
func TestBeginUploadProcessing(t *testing.T) {
	other := otherUploadBatch(t, "batch")
	before := UploadRecord("batch")
	BeginUploadProcessing("batch")
	t.Cleanup(func() { EndUploadProcessing("batch") })
	assert.Equal(t, before+1, UploadRecord("batch"))
	exclusive, shared := uploadLockState()
	assert.False(t, exclusive, "processing must exclude expiry")
	assert.True(t, shared, "processing must admit requests of other batches")
	exclusive, shared = uploadBatchLockState("batch")
	assert.False(t, exclusive, "processing must exclude other processing of its batch")
	assert.False(t, shared, "processing must exclude requests of its batch")
	exclusive, shared = uploadBatchLockState(other)
	assert.True(t, exclusive, "processing must not lock other batches")
	assert.True(t, shared, "processing must not lock other batches")
}

// TestEndUploadProcessing verifies that the end of processing is recorded and releases both locks.
func TestEndUploadProcessing(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		BeginUploadProcessing("batch")
		before := UploadRecord("batch")
		EndUploadProcessing("batch")
		assert.Equal(t, before+1, UploadRecord("batch"))
		exclusive, _ := uploadLockState()
		assert.True(t, exclusive, "the lock must be released")
		exclusive, _ = uploadBatchLockState("batch")
		assert.True(t, exclusive, "the lock of the batch must be released")
	})
	t.Run("RecordBeforeUnlock", func(t *testing.T) {
		unlock := unlockUploadBatches
		t.Cleanup(func() { unlockUploadBatches = unlock })
		var atUnlock uint64
		var batchLocked bool
		unlockUploadBatches = func() {
			atUnlock = UploadRecord("batch")
			batchLocked, _ = uploadBatchLockState("batch")
			batchLocked = !batchLocked
			unlock()
		}
		BeginUploadProcessing("batch")
		before := UploadRecord("batch")
		EndUploadProcessing("batch")
		assert.Equal(t, before+1, atUnlock, "expiry acquiring the lock must see the recorded end")
		assert.False(t, batchLocked, "the lock of the batch must be released first")
	})
}

// TestUploadProcessingWaits verifies that processing waits for the requests of its batch, while requests
// share their batch and batches with different records do not wait for each other.
func TestUploadProcessingWaits(t *testing.T) {
	t.Run("RequestsOverlap", func(t *testing.T) {
		BeginUploadRequest("batch")
		done := make(chan struct{})
		go func() {
			BeginUploadRequest("batch")
			EndUploadRequest("batch")
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("a second request of the batch must not wait")
		}
		EndUploadRequest("batch")
	})
	t.Run("ProcessingWaitsForRequest", func(t *testing.T) {
		BeginUploadRequest("batch")
		started := make(chan struct{})
		done := make(chan struct{})
		go func() {
			close(started)
			BeginUploadProcessing("batch")
			close(done)
		}()
		<-started
		select {
		case <-done:
			t.Fatal("processing must wait for the running request of its batch")
		case <-time.After(50 * time.Millisecond):
		}
		EndUploadRequest("batch")
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("processing must start once the request ended")
		}
		EndUploadProcessing("batch")
		exclusive, _ := uploadLockState()
		assert.True(t, exclusive, "both locks must be released")
	})
	t.Run("LockOrder", func(t *testing.T) {
		// Only the batch lock is held, so processing holds the lifecycle lock while it waits for it.
		lock := acquireUploadBatchLock("batch")
		lock.RLock()
		var released bool
		release := func() {
			if !released {
				released = true
				releaseUploadBatchLock("batch").RUnlock()
			}
		}
		done := make(chan struct{})
		go func() {
			BeginUploadProcessing("batch")
			close(done)
		}()
		// Lets the waiting goroutine finish if an assertion below fails.
		t.Cleanup(func() {
			release()
			<-done
			EndUploadProcessing("batch")
		})
		require.Eventually(t, func() bool {
			exclusive, _ := uploadLockState()
			return !exclusive
		}, 10*time.Second, time.Millisecond, "processing must take the lifecycle lock before the batch lock")
		select {
		case <-done:
			t.Fatal("processing must wait for the batch lock")
		default:
		}
		release()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("processing must start once the batch lock is free")
		}
	})
	t.Run("OtherBatch", func(t *testing.T) {
		other := otherUploadBatch(t, "batch")
		BeginUploadRequest("batch")
		done := make(chan struct{})
		go func() {
			BeginUploadProcessing(other)
			EndUploadProcessing(other)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("processing must not wait for requests of other batches")
		}
		EndUploadRequest("batch")
	})
	t.Run("CaseVariant", func(t *testing.T) {
		BeginUploadRequest("Batch")
		exclusive, _ := uploadBatchLockState("BATCH")
		assert.False(t, exclusive, "names of the same folder must share a lock")
		EndUploadRequest("Batch")
	})
}

// sameRecordBatch returns a batch name other than the given one whose record is the same.
func sameRecordBatch(t *testing.T, batch string) string {
	t.Helper()
	for i := range 100000 {
		if other := fmt.Sprintf("same%d", i); uploadRecordSlot(other) == uploadRecordSlot(batch) && !strings.EqualFold(other, batch) {
			return other
		}
	}
	require.FailNow(t, "no batch name with the same record")
	return ""
}

// TestUploadBatchLocks verifies that each batch name has a lock of its own that is removed after its last
// request, so queued processing of one batch never blocks requests of another.
func TestUploadBatchLocks(t *testing.T) {
	t.Run("SameRecord", func(t *testing.T) {
		other := sameRecordBatch(t, "batch")
		BeginUploadProcessing("batch")
		done := make(chan struct{})
		// Lets the request finish if the assertion below fails.
		t.Cleanup(func() {
			EndUploadProcessing("batch")
			<-done
		})
		go func() {
			BeginUploadRequest(other)
			EndUploadRequest(other)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("a request must not wait for processing of a batch that only shares its record")
		}
	})
	t.Run("QueuedProcessing", func(t *testing.T) {
		const queued = 20
		other := sameRecordBatch(t, "batch")
		BeginUploadRequest("batch")
		var once sync.Once
		endRequest := func() { once.Do(func() { EndUploadRequest("batch") }) }
		var wg sync.WaitGroup
		// Lets the queued requests finish if an assertion below fails.
		t.Cleanup(func() {
			endRequest()
			wg.Wait()
		})
		for range queued {
			wg.Go(func() {
				BeginUploadProcessing("batch")
				EndUploadProcessing("batch")
			})
		}
		require.Eventually(t, func() bool {
			uploadBatchLocks.Lock()
			defer uploadBatchLocks.Unlock()
			lock := uploadBatchLocks.locks["batch"]
			return lock != nil && lock.refs == queued+1
		}, 10*time.Second, time.Millisecond, "processing requests must wait for the running request")
		for _, name := range []string{other, otherUploadBatch(t, "batch")} {
			done := make(chan struct{})
			go func() {
				BeginUploadRequest(name)
				EndUploadRequest(name)
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("a request of %s must not wait for queued processing of another batch", name)
			}
		}
		endRequest()
		wg.Wait()
		assert.Zero(t, uploadBatchLockCount(), "locks must be removed after use")
	})
	t.Run("RequestWaitsForQueuedProcessing", func(t *testing.T) {
		BeginUploadRequest("batch")
		processing := make(chan struct{})
		processed := make(chan struct{})
		go func() {
			BeginUploadProcessing("batch")
			close(processing)
			<-processed
			EndUploadProcessing("batch")
		}()
		require.Eventually(t, func() bool { exclusive, shared := uploadBatchLockState("batch"); return !exclusive && !shared }, 10*time.Second, time.Millisecond, "processing must wait for the running request")
		EndUploadRequest("batch")
		<-processing
		requested := make(chan struct{})
		go func() {
			BeginUploadRequest("batch")
			close(requested)
			EndUploadRequest("batch")
		}()
		select {
		case <-requested:
			t.Error("a new request must wait for processing of its batch")
		case <-time.After(50 * time.Millisecond):
		}
		close(processed)
		select {
		case <-requested:
		case <-time.After(10 * time.Second):
			t.Fatal("the request must start once processing ended")
		}
		require.Eventually(t, func() bool { return uploadBatchLockCount() == 0 }, 10*time.Second, time.Millisecond, "the lock must be removed after use")
	})
	t.Run("ProcessingTwice", func(t *testing.T) {
		BeginUploadProcessing("batch")
		started := make(chan struct{})
		go func() {
			BeginUploadProcessing("batch")
			close(started)
			EndUploadProcessing("batch")
		}()
		require.Eventually(t, func() bool {
			uploadBatchLocks.Lock()
			defer uploadBatchLocks.Unlock()
			lock := uploadBatchLocks.locks["batch"]
			return lock != nil && lock.refs == 2
		}, 10*time.Second, time.Millisecond)
		EndUploadProcessing("batch")
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("the second processing request must start once the first ended")
		}
		require.Eventually(t, func() bool { return uploadBatchLockCount() == 0 }, 10*time.Second, time.Millisecond, "the lock must be removed after use")
	})
	t.Run("Removed", func(t *testing.T) {
		before := uploadBatchLockCount()
		for i := range 100 {
			name := fmt.Sprintf("removed%d", i)
			BeginUploadRequest(name)
			BeginUploadRequest(strings.ToUpper(name))
			EndUploadRequest(name)
			EndUploadRequest(strings.ToUpper(name))
			BeginUploadProcessing(name)
			EndUploadProcessing(name)
		}
		assert.Equal(t, before, uploadBatchLockCount())
	})
}

// TestAcquireUploadBatchLock verifies that requests of a batch name share one counted lock, ignoring case.
func TestAcquireUploadBatchLock(t *testing.T) {
	first := acquireUploadBatchLock("Shared")
	second := acquireUploadBatchLock("SHARED")
	assert.Same(t, first, second)
	assert.Equal(t, 2, first.refs)
	assert.NotSame(t, first, acquireUploadBatchLock("other"))
	releaseUploadBatchLock("other")
	releaseUploadBatchLock("shared")
	releaseUploadBatchLock("shared")
	assert.Zero(t, uploadBatchLockCount())
}

// TestReleaseUploadBatchLock verifies that a lock is removed only after its last request.
func TestReleaseUploadBatchLock(t *testing.T) {
	lock := acquireUploadBatchLock("batch")
	acquireUploadBatchLock("batch")
	assert.Same(t, lock, releaseUploadBatchLock("batch"))
	assert.Equal(t, 1, uploadBatchLockCount())
	assert.Same(t, lock, releaseUploadBatchLock("batch"))
	assert.Zero(t, uploadBatchLockCount())
	assert.NotSame(t, lock, acquireUploadBatchLock("batch"), "a lock is created again after removal")
	releaseUploadBatchLock("batch")
}

// TestUploadBatchLockCount verifies that the locks in use are counted.
func TestUploadBatchLockCount(t *testing.T) {
	assert.Zero(t, uploadBatchLockCount())
	BeginUploadRequest("counted")
	assert.Equal(t, 1, uploadBatchLockCount())
	EndUploadRequest("counted")
	assert.Zero(t, uploadBatchLockCount())
}

// TestUploadRecord verifies that a request changes the record of its own batch only.
func TestUploadRecord(t *testing.T) {
	t.Run("SameBatch", func(t *testing.T) {
		before := UploadRecord("batch")
		BeginUploadRequest("batch")
		EndUploadRequest("batch")
		assert.Equal(t, before+2, UploadRecord("batch"))
	})
	t.Run("OtherBatch", func(t *testing.T) {
		other := otherUploadBatch(t, "batch")
		before := UploadRecord("batch")
		BeginUploadRequest(other)
		EndUploadRequest(other)
		assert.Equal(t, before, UploadRecord("batch"))
	})
	t.Run("CaseVariant", func(t *testing.T) {
		before := UploadRecord("Batch")
		BeginUploadRequest("BATCH")
		EndUploadRequest("BATCH")
		assert.Equal(t, before+2, UploadRecord("batch"))
	})
}

// TestUploadRecordSlot verifies that batch names map to a valid record that ignores case.
func TestUploadRecordSlot(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		slots := make(map[uint64]bool)
		for i := range 100 {
			slot := uploadRecordSlot(fmt.Sprintf("batch%d", i))
			assert.Less(t, slot, uint64(UploadRecordSlots))
			slots[slot] = true
		}
		assert.Greater(t, len(slots), 1, "names must be spread across records")
	})
	t.Run("CaseVariant", func(t *testing.T) {
		assert.Equal(t, uploadRecordSlot("abc123XYZ"), uploadRecordSlot("ABC123xyz"))
	})
}

// TestUploadRecords_Get verifies that a snapshot returns the record of a batch name.
func TestUploadRecords_Get(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		var records UploadRecords
		records[uploadRecordSlot("batch")] = 42
		assert.Equal(t, uint64(42), records.Get("batch"))
		assert.Equal(t, uint64(42), records.Get("BATCH"))
	})
	t.Run("OtherBatch", func(t *testing.T) {
		var records UploadRecords
		records[uploadRecordSlot("batch")] = 42
		assert.Zero(t, records.Get(otherUploadBatch(t, "batch")))
	})
}

// TestLoadUploadRecords verifies that a snapshot keeps the records from the time it was taken.
func TestLoadUploadRecords(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		other := otherUploadBatch(t, "batch")
		records := LoadUploadRecords()
		assert.Equal(t, UploadRecord("batch"), records.Get("batch"))
		BeginUploadRequest("batch")
		EndUploadRequest("batch")
		assert.Equal(t, records.Get("batch")+2, UploadRecord("batch"))
		assert.Equal(t, records.Get(other), UploadRecord(other))
	})
	t.Run("AllSlots", func(t *testing.T) {
		BeginUploadRequest("batch")
		EndUploadRequest("batch")
		records := LoadUploadRecords()
		assert.NotZero(t, records.Get("batch"))
		for i := range uploadRecords {
			assert.Equal(t, uploadRecords[i].Load(), records[i])
		}
	})
}
