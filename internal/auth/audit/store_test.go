package audit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
)

func TestCommitBatch(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		resetLog(t)

		n, err := commitBatch(newRecorder(testOptions(t)), nil)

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
			target := activity.Target{UID: fmt.Sprintf("p%015d", i)}

			if i < 80 {
				target.Changes = changes.Changes{"Caption": {Old: strings.Repeat("a", 16000), New: strings.Repeat("b", 16000)}}
			}

			e.Targets = append(e.Targets, target)
		}

		it := newItem(e)
		n, err := commitBatch(newRecorder(testOptions(t)), []*item{it})

		require.NoError(t, err)
		assert.Equal(t, 1, n)

		found := findTargets(t, 1)

		require.Len(t, found, len(it.targets))
		assert.Equal(t, string(it.targets[79].Changes), string(found[79].Changes))
	})
	t.Run("RollsBack", func(t *testing.T) {
		resetLog(t)

		r := newRecorder(testOptions(t))
		r.addLost(newItem(testEntry("lost")))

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

		_, err := commitBatch(newRecorder(testOptions(t)), []*item{nil})

		require.ErrorContains(t, err, "panic")

		n, err := commitBatch(newRecorder(testOptions(t)), []*item{newItem(testEntry("a"))})

		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})
	t.Run("NoIdLeft", func(t *testing.T) {
		resetLog(t)

		opt := testOptions(t)
		require.NoError(t, writeHead(opt.KeysPath, testSigner("test"), headFile{ID: 4294967294}))

		_, err := commitBatch(newRecorder(opt), []*item{newItem(testEntry("a"))})

		require.Error(t, err)
		assert.True(t, unavailable(err))
	})
}

// TestCommitBatch_MissingHead checks that recording goes on if the head row was removed.
func TestCommitBatch_MissingHead(t *testing.T) {
	resetLog(t)

	r := newRecorder(testOptions(t))

	for _, name := range []string{"a", "b"} {
		_, err := commitBatch(r, []*item{newItem(testEntry(name))})
		require.NoError(t, err)
	}

	require.NoError(t, entity.UnscopedDb().Where("1 = 1").Delete(&entity.AuditEventHead{}).Error)

	_, err := commitBatch(r, []*item{newItem(testEntry("c"))})

	require.NoError(t, err)

	found := findEvents(t)

	require.Len(t, found, 4)
	assert.Equal(t, "break", found[2].Action)
	assert.JSONEq(t, `{"reason":"head","hash":"`+found[1].RowHash+`"}`, string(found[2].Data))
	assert.Equal(t, "c", found[3].Path)
}

func TestLockHead(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		resetLog(t)

		for i := range 2 {
			require.NoError(t, entity.UnscopedDb().Transaction(func(tx *gorm.DB) error {
				head, err := lockHead(tx)

				require.NoError(t, err)
				assert.EqualValues(t, i+1, head.Writes)

				return updateHead(tx, headFile{})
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
