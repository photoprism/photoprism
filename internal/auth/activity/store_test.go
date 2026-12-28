package activity

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form/changes"
)

func TestCommitBatch(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		resetLog(t)

		n, err := commitBatch(newRecorder(Options{}), nil)

		require.NoError(t, err)
		assert.Zero(t, n)
		assert.Empty(t, findEvents(t))
	})
	t.Run("ManyTargets", func(t *testing.T) {
		resetLog(t)

		e := testEntry("batch")
		e.Targets = nil

		// More than one statement by number, and by size.
		for i := range 2*targetRows + 1 {
			target := Target{UID: fmt.Sprintf("p%015d", i)}

			if i < 80 {
				target.Changes = changes.Changes{"Caption": {Old: strings.Repeat("a", 16000), New: strings.Repeat("b", 16000)}}
			}

			e.Targets = append(e.Targets, target)
		}

		it := newItem(e)
		n, err := commitBatch(newRecorder(Options{}), []*item{it})

		require.NoError(t, err)
		assert.Equal(t, 1, n)

		found := findTargets(t, 1)

		require.Len(t, found, len(it.targets))
		assert.Equal(t, string(it.targets[79].Changes), string(found[79].Changes))
	})
	t.Run("RollsBack", func(t *testing.T) {
		resetLog(t)

		r := newRecorder(Options{})
		r.addGap(gap{}.add(newItem(testEntry("lost"))))

		// The second target is refused, as its UID is taken.
		it := newItem(testEntry("refused"))
		it.targets = append(it.targets, it.targets[0])

		_, err := commitBatch(r, []*item{newItem(testEntry("a")), it})

		require.Error(t, err)
		assert.Empty(t, findEvents(t))
		assert.Empty(t, findTargets(t, 1))
		assert.True(t, r.hasGap(), "the gap is still to be recorded")

		n, err := commitBatch(r, []*item{newItem(testEntry("a"))})

		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.False(t, r.hasGap())
	})
	t.Run("Panic", func(t *testing.T) {
		resetLog(t)

		_, err := commitBatch(newRecorder(Options{}), []*item{nil})

		require.ErrorContains(t, err, "panic")

		n, err := commitBatch(newRecorder(Options{}), []*item{newItem(testEntry("a"))})

		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})
	t.Run("NoIdLeft", func(t *testing.T) {
		resetLog(t)
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEventHead{}).Where("id = 1").UpdateColumn("event_id", uint(4294967295)).Error)

		_, err := commitBatch(newRecorder(Options{}), []*item{newItem(testEntry("a"))})

		require.Error(t, err)
		assert.True(t, unavailable(err))
	})
}

// TestCommitBatch_MissingHead checks that recording goes on if the head row was removed.
func TestCommitBatch_MissingHead(t *testing.T) {
	resetLog(t)

	r := newRecorder(Options{})

	for _, name := range []string{"a", "b"} {
		_, err := commitBatch(r, []*item{newItem(testEntry(name))})
		require.NoError(t, err)
	}

	require.NoError(t, entity.UnscopedDb().Where("1 = 1").Delete(&entity.AuditEventHead{}).Error)

	_, err := commitBatch(r, []*item{newItem(testEntry("c"))})

	require.NoError(t, err)

	found := findEvents(t)

	require.Len(t, found, 3)
	assert.Equal(t, "c", found[2].Path)
}

func TestLockHead(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		resetLog(t)

		for i := range 2 {
			require.NoError(t, entity.UnscopedDb().Transaction(func(tx *gorm.DB) error {
				head, err := lockHead(tx)

				require.NoError(t, err)
				assert.EqualValues(t, i+1, head.Writes)

				return updateHead(tx, head)
			}))
		}
	})
	t.Run("Missing", func(t *testing.T) {
		resetLog(t)
		require.NoError(t, entity.UnscopedDb().Where("1 = 1").Delete(&entity.AuditEventHead{}).Error)
		require.NoError(t, entity.UnscopedDb().Transaction(func(tx *gorm.DB) error {
			head, err := lockHead(tx)

			require.NoError(t, err)
			assert.EqualValues(t, 1, head.Writes)

			return nil
		}))
	})
}
